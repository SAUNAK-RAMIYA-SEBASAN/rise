// Command rise is a Markdown editor and preview for the terminal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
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

// version is set when a release is built.
var version = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	// The package prints an unknown option as it is, and a file name can be one.
	var said strings.Builder
	flag.CommandLine.Init("rise", flag.ContinueOnError)
	flag.CommandLine.SetOutput(&said)
	print := flag.Bool("print", false, "print the preview as plain text and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	register := flag.Bool("register", false, "add rise to \"Open with\" in Windows Explorer and exit")
	unregister := flag.Bool("unregister", false, "undo --register and exit")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), `Usage: rise [options] [file.md ...]
       another-program | rise

Without a file, the tabs of the last time are opened again.`)
		fmt.Fprintln(flag.CommandLine.Output())
		flag.PrintDefaults()
	}
	if err := flag.CommandLine.Parse(os.Args[1:]); err != nil {
		fmt.Fprint(os.Stderr, term.Safe(said.String()))
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if (*register || *unregister) && len(os.Args) != 2 {
		return fail("--register and --unregister must stand alone")
	}
	switch {
	case *showVersion:
		fmt.Println("rise", version)
		return 0
	case *register:
		if err := platform.Register(); err != nil {
			return fail(err.Error())
		}
		fmt.Println("rise is now in the \"Open with\" menu for Markdown and text files. Run --register again if you move it.")
		return 0
	case *unregister:
		if err := platform.Unregister(); err != nil {
			return fail(err.Error())
		}
		fmt.Println("rise is no longer in the \"Open with\" menu.")
		return 0
	}
	var piped *fileio.File
	if flag.NArg() == 0 && hasPipe() || flag.NArg() == 1 && flag.Arg(0) == "-" {
		f, err := fileio.Read(os.Stdin)
		if err != nil {
			return fail("input: " + err.Error())
		}
		piped = f
	}
	var files []*fileio.File
	for _, name := range flag.Args() {
		if piped != nil {
			break
		}
		f, err := fileio.Load(name)
		if err != nil {
			return fail(name + ": " + err.Error())
		}
		if !slices.ContainsFunc(files, func(o *fileio.File) bool { return platform.SameFile(o.Path, f.Path) }) {
			files = append(files, f)
		}
	}
	if *print {
		if piped != nil {
			files = append(files, piped)
		} else if len(files) != 1 || !files[0].Exists {
			return fail("--print needs one existing file, or text from another program")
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
	var model *app.Model
	switch store := config.UserStore(); {
	case piped != nil && piped.Text != "":
		model = app.Piped(store, piped)
	case len(files) > 0:
		model = app.New(store, files...)
	default:
		model = app.Resume(store)
	}
	model.Protect(recovery.UserDir())
	platform.UseConsole()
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

// hasPipe reports whether another program, or a file, is the input.
func hasPipe() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice == 0 && !xterm.IsTerminal(os.Stdin.Fd()) && !platform.FakeTerminal(os.Stdin)
}

func fail(problem string) int {
	fmt.Fprintln(os.Stderr, "rise:", term.Safe(problem))
	return 1
}
