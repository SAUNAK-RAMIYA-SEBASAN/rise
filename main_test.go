package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
)

// TestHelp checks that the help names every option, and that it fits.
func TestHelp(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	options := regexp.MustCompile(`flag\.Bool\("(\w+)"`).FindAllStringSubmatch(string(source), -1)
	if len(options) < 4 {
		t.Fatal("found no options")
	}
	for _, o := range options {
		if !strings.Contains(help, "\n  --"+o[1]+" ") {
			t.Errorf("the help does not explain --%s", o[1])
		}
	}
	for line := range strings.Lines(help) {
		if len(line) > 80 {
			t.Errorf("too long: %s", line)
		}
	}
}

func TestNoColor(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	for value, plain := range map[string]bool{"1": true, "yes": true, "0": true, "": false} {
		t.Setenv("NO_COLOR", value)
		plainIfAsked()
		if got := colorprofile.Env(os.Environ()) <= colorprofile.Ascii; got != plain {
			t.Errorf("NO_COLOR=%q: no colors: %v", value, got)
		}
	}
}
