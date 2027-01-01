// Command rise is a Markdown editor and preview for the terminal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	xterm "github.com/charmbracelet/x/term"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/app"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/recovery"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// version is set when a release is built.
var version = ""

// known returns the version. Go itself notes it when it downloads and builds
// the program with "go install".
func known() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

const help = `rise - read and edit Markdown in the terminal

Usage:
  rise [options] [file ...]
  another-program | rise

Examples:
  rise                     list the Markdown files in this folder
  rise notes.md            open a file, or start a new one with this name
  rise a.md b.md           open several files, each in its own tab
  rise --print notes.md    print the preview here and exit

Options:
  --print         print the preview and exit, with colors only in a terminal
  --register      add rise to "Open with" in Windows Explorer and exit
  --unregister    undo --register and exit
  --version       print the version and exit
  -h, --help      show this help and exit

Keys inside rise:
  Ctrl+E          switch between Edit and Preview
  Ctrl+G          show all keys
  Ctrl+P          find any command by its name
  Ctrl+S          save
  Ctrl+Q          quit

To open a file whose name starts with "-", write ./ in front of it.
`

func main() {
	os.Exit(run())
}

// plainIfAsked makes any value of NO_COLOR count, as no-color.org says. The
// libraries only know a few.
func plainIfAsked() {
	if os.Getenv("NO_COLOR") != "" {
		os.Setenv("NO_COLOR", "1")
	}
}

func run() int {
	plainIfAsked()
	flag.CommandLine.Init("rise", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	flag.Usage = func() {}
	print := flag.Bool("print", false, "")
	showVersion := flag.Bool("version", false, "")
	register := flag.Bool("register", false, "")
	unregister := flag.Bool("unregister", false, "")
	if err := flag.CommandLine.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Print(help)
			return 0
		}
		// An unknown option can be a file name, with anything in it.
		fmt.Fprintln(os.Stderr, "rise:", term.Safe(err.Error()))
		fmt.Fprintln(os.Stderr, "Run rise --help to see the options.")
		return 2
	}
	if (*register || *unregister) && len(os.Args) != 2 {
		return fail("--register and --unregister must stand alone")
	}
	switch {
	case *showVersion:
		fmt.Println("rise", known())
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
		// Colors only go to a person: text for a file or a program stays plain.
		profile, out := colorprofile.NoTTY, ""
		if xterm.IsTerminal(os.Stdout.Fd()) {
			profile = colorprofile.Detect(os.Stdout, os.Environ())
		}
		if undo, ok := platform.EscapeCodes(os.Stdout); ok && profile > colorprofile.Ascii {
			defer undo()
			conf, _ := config.UserStore().Load()
			out = preview.Colored(files[0].Text, width, term.NewTheme(), conf.Colors)
		} else {
			out = preview.Plain(files[0].Text, width)
		}
		if _, err := fmt.Println(out); err != nil {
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
		model = app.Home(store, ".")
	}
	model.Protect(recovery.UserDir())
	model.Keyboard(platform.KeyRepeat())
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
