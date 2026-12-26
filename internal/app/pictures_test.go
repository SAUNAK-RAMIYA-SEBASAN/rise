package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
}

func TestPicturesInApp(t *testing.T) {
	m, p := open(t, "# T\n\n![alt](pic.png)\n\nend\n")
	pic := filepath.Join(filepath.Dir(p), "pic.png")
	writePNG(t, pic, 400, 200)
	if len(m.View().Images) != 0 {
		t.Fatal("pictures in Edit")
	}
	press(t, m, "ctrl+e")
	images := m.View().Images
	if len(images) != 1 || images[0].Width != 40 || images[0].Height != 10 || images[0].Y != 4 {
		t.Fatalf("%+v\n%s", images, screen(m))
	}
	first := images[0].Image
	if m.View().Images[0].Image != first {
		t.Fatal("the picture is a new one for every screen")
	}

	// Nothing may be drawn over a dialog or the bars.
	press(t, m, "?")
	box, _, _ := m.dialogBox()
	x, y := m.dialogAt(box)
	rows := strings.Split(box, "\n")
	covered := image.Rect(x, y, x+40, y+len(rows))
	area := 0
	for _, im := range m.View().Images {
		if im.Clip.Overlaps(covered) || im.Clip.Min.Y < 1 || im.Clip.Max.Y > m.height-1 {
			t.Fatalf("drawn at %v, over the dialog at %v or a bar", im.Clip, covered)
		}
		area += im.Clip.Dx() * im.Clip.Dy()
	}
	if area == 0 {
		t.Fatal("no part next to the dialog is left")
	}
	press(t, m, "esc")

	// Another cell size changes the layout, a changed file the picture.
	run(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolSixel, CellWidth: 20, CellHeight: 40})
	if im := m.View().Images; len(im) != 1 || im[0].Width != 20 || im[0].Height != 5 {
		t.Fatalf("%+v", im)
	}
	writePNG(t, pic, 200, 200)
	outsideCount.Add(1)
	run(t, m, tea.FocusMsg{})
	if im := m.View().Images; len(im) != 1 || im[0].Width != 10 {
		t.Fatalf("the changed file is not shown: %+v", im)
	}

	run(t, m, tea.ColorProfileMsg{Profile: colorprofile.Ascii})
	if len(m.View().Images) != 1 {
		t.Fatal("NO_COLOR hides pictures that do not need text colors")
	}
	run(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20})
	if len(m.View().Images) != 0 || !strings.Contains(screen(m), "[image: alt] (pic.png)") {
		t.Fatal("half blocks without colors")
	}
	run(t, m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if len(m.View().Images) != 1 {
		t.Fatal("pictures do not come back")
	}
	for _, c := range commands {
		if c.key.Help().Desc == "Turn images on or off" {
			run(t, m, c.run(m))
		}
	}
	if m.config.Images || len(m.View().Images) != 0 || !strings.Contains(screen(m), "[image: alt]") {
		t.Fatal("cannot be turned off")
	}
}

// An untitled file has no folder to look in, until it is saved.
func TestPicturesAfterSaveAs(t *testing.T) {
	m := newModel()
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.ed.Insert("![alt](pic.png)")
	dir := t.TempDir()
	writePNG(t, filepath.Join(dir, "pic.png"), 100, 100)
	press(t, m, "ctrl+e")
	if s := screen(m); !strings.Contains(s, "save this file first") {
		t.Fatal(s)
	}
	press(t, m, "ctrl+s")
	m.input.SetValue(filepath.Join(dir, "a.md"))
	press(t, m, "enter")
	if len(m.View().Images) != 1 {
		t.Fatalf("not shown after saving:\n%s", screen(m))
	}
}
