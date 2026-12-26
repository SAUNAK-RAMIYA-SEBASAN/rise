// Command rise is a Markdown editor and preview for the terminal.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"syscall"

	tea "charm.land/bubbletea/v2"
	xterm "github.com/charmbracelet/x/term"

	"rise/internal/app"
	"rise/internal/config"
	"rise/internal/fileio"
	"rise/internal/platform"
	"rise/internal/preview"
	"rise/internal/recovery"
	"rise/internal/term"
)

func main() {
	os.Exit(run())
}

func run() int {
	print := flag.Bool("print", false, "print the preview as plain text and exit")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: rise [--print] [file.md ...]")
		flag.PrintDefaults()
	}
	flag.Parse()
	var files []*fileio.File
	for _, name := range flag.Args() {
		f, err := fileio.Load(name)
		if err != nil {
			return fail(name + ": " + err.Error())
		}
		if !slices.ContainsFunc(files, func(o *fileio.File) bool { return platform.SameFile(o.Path, f.Path) }) {
			files = append(files, f)
		}
	}
	if *print {
		if len(files) != 1 || !files[0].Exists {
			return fail("--print needs one existing file")
		}
		width := 80
		if w, _, err := xterm.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
			width = w
		}
		if _, err := fmt.Println(preview.Plain(files[0].Text, width)); err != nil {
			return fail(err.Error())
		}
		return 0
	}
	model := app.New(config.UserStore(), files...)
	model.Protect(recovery.UserDir())
	program := tea.NewProgram(model, tea.WithOutput(platform.Output()))
	// A closed terminal window sends this on macOS and Linux. Windows sends what
	// Bubble Tea already handles.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	go func() {
		<-hangup
		program.Quit()
	}()
	_, err := program.Run()
	// Whatever ended the program, also a crash, unsaved text gets a last copy.
	if model.Finish() > 0 {
		fmt.Fprintln(os.Stderr, "rise: unsaved text was kept and will be offered the next time")
	}
	if err != nil {
		return fail(err.Error())
	}
	return 0
}

func fail(problem string) int {
	fmt.Fprintln(os.Stderr, "rise:", term.Safe(problem))
	return 1
}
