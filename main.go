// Command rise is a Markdown editor and preview for the terminal.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	xterm "github.com/charmbracelet/x/term"

	"rise/internal/app"
	"rise/internal/fileio"
	"rise/internal/preview"
	"rise/internal/term"
)

func main() {
	os.Exit(run())
}

func run() int {
	print := flag.Bool("print", false, "print the preview as plain text and exit")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: rise [--print] [file.md]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 1 {
		return fail("open one file at a time; tabs are not built yet")
	}
	file := &fileio.File{}
	if name := flag.Arg(0); name != "" {
		var err error
		if file, err = fileio.Load(name); err != nil {
			return fail(err.Error())
		}
	}
	if *print {
		if !file.Exists {
			return fail("--print needs an existing file")
		}
		width := 80
		if w, _, err := xterm.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
			width = w
		}
		if _, err := fmt.Println(preview.Plain(file.Text, width)); err != nil {
			return fail(err.Error())
		}
		return 0
	}
	if _, err := tea.NewProgram(app.New(file)).Run(); err != nil {
		return fail(err.Error())
	}
	return 0
}

func fail(problem string) int {
	fmt.Fprintln(os.Stderr, "rise:", term.Safe(problem))
	return 1
}
