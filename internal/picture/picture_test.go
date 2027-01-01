package picture

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var red, blue = color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}

// sample is red on the left and blue on the right.
func sample(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, map[bool]color.Color{true: red, false: blue}[x < w/2])
		}
	}
	return m
}

func encoded(t testing.TB, format string, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&b, m)
	case "jpg":
		err = jpeg.Encode(&b, m, &jpeg.Options{Quality: 95})
	case "gif":
		err = gif.Encode(&b, m, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func source(t testing.TB, files map[string][]byte) *Source {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Source{Store: NewStore(), Dir: dir, Width: 100, Height: 100, CellWidth: 10, CellHeight: 20, Rows: 5}
}

func near(a, b color.Color) bool {
	r, g, bl, _ := a.RGBA()
	x, y, z, _ := b.RGBA()
	d := func(p, q uint32) bool { return max(p, q)-min(p, q) < 0x3000 }
	return d(r, x) && d(g, y) && d(bl, z)
}

func TestFormats(t *testing.T) {
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	s := source(t, map[string][]byte{
		"a.png": encoded(t, "png", sample(400, 200)), "b.jpg": encoded(t, "jpg", sample(400, 200)),
		"sub/c d.GIF": encoded(t, "gif", sample(400, 200)), "w.webp": webp,
		"wrong name.jpeg": encoded(t, "png", sample(400, 200)),
	})
	for _, target := range []string{"a.png", "./b.jpg?raw=true", "sub/c%20d.GIF", `sub\c d.GIF`, "wrong%20name.jpeg"} {
		if s.Get(target) != nil || !s.Need(target, false, 0) {
			t.Fatal("known before it was loaded")
		}
		s.Load(target, 0)
		p := s.Get(target)
		if p.Problem != "" || p.Width != 400 || p.Height != 200 || p.Image.Rect != image.Rect(0, 0, 100, 50) {
			t.Fatalf("%s: %+v", target, p)
		}
		if !near(p.Image.At(10, 25), red) || !near(p.Image.At(90, 25), blue) {
			t.Errorf("%s: wrong colors", target)
		}
		if s.Need(target, true, 0) {
			t.Errorf("%s is still needed", target)
		}
		if c, r := s.Cells(p, 80); c != 20 || r != 5 {
			t.Errorf("%s takes %d×%d cells", target, c, r)
		}
		if c, r := s.Cells(p, 10); c != 10 || r != 3 {
			t.Errorf("%s takes %d×%d cells", target, c, r)
		}
	}
	s.Load("w.webp", 0)
	if p := s.Get("w.webp"); p.Problem != "" || p.Width != 1 || p.Height != 1 {
		t.Fatalf("webp: %+v", p)
	}
}

// bigPNG has a header that claims w×h pixels.
func bigPNG(w, h uint32, depth, interlace byte) []byte {
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	b = binary.BigEndian.AppendUint32(b, w)
	b = binary.BigEndian.AppendUint32(b, h)
	b = append(b, depth, 6, 0, 0, interlace)
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[12:]))
	return append(b, "\x00\x00\x00\x00IDAT\x35\xaf\x06\x1e"...)
}

func TestRefused(t *testing.T) {
	good := encoded(t, "png", sample(8, 8))
	cut := encoded(t, "png", sample(300, 300))
	s := source(t, map[string][]byte{
		"bomb.png": bigPNG(60000, 60000, 8, 0), "wide.png": bigPNG(40000, 1, 8, 0), "deep.png": bigPNG(5500, 5000, 16, 0), "interlaced.png": bigPNG(4800, 5000, 16, 1),
		"cut.png": cut[:len(cut)-60], "text.png": []byte("hello"), "empty.jpg": {}, "a.svg": []byte("<svg"), "b.svg": good, "c.png": []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"big.png": append(bytes.Clone(good), make([]byte, maxFile)...), "good.png": good, "notes.md": good,
	})
	os.Mkdir(filepath.Join(s.Dir, "dir.png"), 0o755)
	abs := filepath.Join(s.Dir, "good.png")
	for target, want := range map[string]string{
		"bomb.png": errPixels.Error(), "wide.png": errPixels.Error(), "deep.png": errPixels.Error(), "interlaced.png": errCostly.Error(),
		"cut.png": errBroken.Error(), "text.png": errKind.Error(), "empty.jpg": errKind.Error(),
		"a.svg": errBroken.Error(), "b.svg": errBroken.Error(), "c.png": errKind.Error(), "notes.md": errKind.Error(), "big.png": errFile.Error(), "missing.png": "not found",
		"dir.png": "relative path", abs: "relative path", "/good.png": "relative path", "file:good.png": "relative path",
		`C:\x.png`: "relative path", "good.png:x.png": "relative path",
		// Nothing is said about these, and nothing is opened.
		"https://a.b/x.png": "", `\\server\share\x.png`: "", "//server/share/x.png": "", `\\.\pipe\x.png`: "",
		"file://server/x.png": "", "data:image/png;base64,AAAA": "", "": "",
	} {
		s.Load(target, 0)
		p := s.Get(target)
		if p.Image != nil || p.Width != 0 || !strings.Contains(p.Problem, want) || (want == "") != (p.Problem == "") {
			t.Errorf("%s: %+v, want %q", target, p, want)
		}
		if s.Need(target, true, 0) {
			t.Errorf("%s would be loaded again and again", target)
		}
	}
	s.Dir = ""
	s.Load("good.png", 0)
	if p := s.Get("good.png"); !strings.Contains(p.Problem, "save this file") {
		t.Errorf("untitled: %+v", p)
	}
}

func TestOrientation(t *testing.T) {
	plain := encoded(t, "jpg", sample(400, 200))
	// Red has to end up: right after 2 and 3, at the top after 5 and 6, at the
	// bottom after 7 and 8.
	for turn, at := range map[byte]image.Point{1: {10, 25}, 2: {90, 25}, 3: {90, 25}, 4: {10, 25}, 5: {25, 10}, 6: {25, 10}, 7: {25, 90}, 8: {25, 90}} {
		for _, order := range []string{"II", "MM"} {
			exif := "Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00" + string([]byte{turn, 0, 0, 0}) + "\x00\x00\x00\x00"
			if order == "MM" {
				exif = "Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01" + string([]byte{0, turn, 0, 0}) + "\x00\x00\x00\x00"
			}
			data := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
			s := source(t, map[string][]byte{"a.jpg": append(data, plain[2:]...)})
			s.Load("a.jpg", 0)
			p := s.Get("a.jpg")
			if p.Image == nil || (turn >= 5) != (p.Height > p.Width) || (turn >= 5) != (p.Image.Rect.Dy() > p.Image.Rect.Dx()) {
				t.Fatalf("%d %s: %+v", turn, order, p)
			}
			if !near(p.Image.At(at.X, at.Y), red) {
				t.Errorf("%d %s: red is not at %v", turn, order, at)
			}
		}
	}
}

// A drawing is drawn again, not enlarged, when there is more room for it.
func TestSVG(t *testing.T) {
	s := source(t, map[string][]byte{"a.SVG": []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200"><path fill="red" d="M0 0h200v200H0z"/><path fill="#00f" d="M200 0h200v200H200z"/></svg>`)})
	for _, w := range []int{100, 300} {
		s.Width, s.Height = w, w
		if !s.Need("a.SVG", true, 0) {
			t.Fatal("not needed")
		}
		s.Load("a.SVG", 0)
		p := s.Get("a.SVG")
		if p.Problem != "" || p.Width != 400 || p.Height != 200 || p.Image.Rect != image.Rect(0, 0, w, w/2) {
			t.Fatalf("%+v", p)
		}
		if !near(p.Image.At(w/2-2, 9), red) || !near(p.Image.At(w/2+2, 9), blue) {
			t.Error("wrong colors")
		}
	}
}

func FuzzJPEGInfo(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x20Exif\x00\x00II*\x00\xff\xff\xff\xff"))
	f.Add([]byte("\xff\xd8\xff\xff\xff\xc2\x00\x02"))
	f.Fuzz(func(t *testing.T, b []byte) { jpegInfo(b) })
}

func TestShrink(t *testing.T) {
	for _, c := range [][6]int{{1, 1, 50, 50, 1, 1}, {1000, 1, 10, 10, 10, 1}, {1, 1000, 10, 10, 1, 10}, {7, 5, 3, 3, 3, 2}, {30, 20, 1, 1, 1, 1}, {101, 99, 100, 100, 100, 98}} {
		m := sample(c[0], c[1])
		out := shrink(m.SubImage(m.Rect), c[2], c[3])
		if out.Rect != image.Rect(0, 0, c[4], c[5]) {
			t.Errorf("%v: got %v", c, out.Rect)
		}
		for i := 3; i < len(out.Pix); i += 4 {
			if out.Pix[i] != 255 {
				t.Fatalf("%v: a pixel was left out", c)
			}
		}
	}
	part := sample(100, 100).SubImage(image.Rect(60, 40, 100, 80))
	if out := shrink(part, 10, 10); !near(out.At(0, 0), blue) {
		t.Error("the origin of the image was ignored")
	}
}

func TestBudgetAndChanges(t *testing.T) {
	files := map[string][]byte{}
	names := strings.Fields("a.png b.png c.png d.png e.png f.png")
	for _, n := range names {
		files[n] = encoded(t, "png", image.NewRGBA(image.Rect(0, 0, 1600, 1600)))
	}
	s := source(t, files)
	s.Width, s.Height = 1600, 1600 // 10 MB each
	for i, n := range names {
		s.NextFrame()
		s.NextFrame()
		s.Load(n, 0)
		if p := s.Show(n); p.Image == nil || s.Store.bytes > budget {
			t.Fatalf("%d: %d MB kept", i, s.Store.bytes>>20)
		}
	}
	p := s.Get("a.png")
	if p.Image != nil || p.Width != 1600 || !s.Need("a.png", true, 0) || s.Need("a.png", false, 0) {
		t.Fatalf("the oldest was not dropped properly: %+v", p)
	}
	s.NextFrame()
	for _, n := range names { // all on one screen
		s.Load(n, 0)
		s.Show(n)
	}
	for _, n := range names {
		if s.Need(n, true, 0) {
			t.Fatal("pictures on one screen replace each other")
		}
	}

	s = source(t, map[string][]byte{"a.png": encoded(t, "png", sample(20, 20))})
	s.Load("a.png", 0)
	before := s.Get("a.png")
	s.Store.Recheck()
	if !s.Need("a.png", true, 0) {
		t.Fatal("not checked again")
	}
	s.Load("a.png", 0)
	if s.Get("a.png") != before || s.Need("a.png", true, 0) {
		t.Fatal("loaded again without a change")
	}
	path := filepath.Join(s.Dir, "a.png")
	os.WriteFile(path, encoded(t, "png", sample(30, 20)), 0o644)
	os.Chtimes(path, time.Now(), time.Now().Add(time.Hour))
	s.Store.Recheck()
	s.Load("a.png", 0)
	if s.Get("a.png").Width != 30 {
		t.Fatal("the change was missed")
	}
	os.Remove(path)
	s.Store.Recheck()
	s.Load("a.png", 0)
	if s.Get("a.png").Problem != "not found" {
		t.Fatal("the removal was missed")
	}
}

func BenchmarkPhoto(b *testing.B) {
	s := source(b, map[string][]byte{"a.jpg": encoded(b, "jpg", image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420))})
	for b.Loop() {
		if _, _, _, err := decode(filepath.Join(s.Dir, "a.jpg"), 1000, 800); err != nil {
			b.Fatal(err)
		}
	}
}

func seg(kind byte, b ...byte) []byte {
	n := len(b) + 2
	return append([]byte{0xff, kind, byte(n >> 8), byte(n)}, b...)
}

func progressive(w, h, comps int) []byte {
	b := []byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), byte(comps)}
	for i := range comps {
		b = append(b, byte(i+1), 0x11, 0)
	}
	return seg(0xc2, b...)
}

// Small files that would cost a lot of memory or time are refused before any
// of it is spent.
func TestCostlyJPEGs(t *testing.T) {
	start := []byte{0xff, 0xd8}
	scan := append(seg(0xda, 1, 1, 0, 1, 1, 0), 0x12, 0x34)
	for name, data := range map[string][]byte{
		"progressive": slices.Concat(start, progressive(4800, 5000, 3), scan),
		"behind junk": slices.Concat(start, []byte{0, 1, 0xff, 0}, progressive(4800, 5000, 3), scan),
		"four colors": slices.Concat(start, progressive(3400, 3000, 4), scan),
		"many scans":  slices.Concat(start, progressive(640, 480, 1), bytes.Repeat(scan, maxScans+1)),
	} {
		p := filepath.Join(t.TempDir(), "a.jpg")
		os.WriteFile(p, data, 0o644)
		if _, _, _, err := decode(p, 100, 100); err != errCostly {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A simple JPEG needs no more scans than it has colors.
	plain := encoded(t, "jpg", sample(40, 20))
	at := bytes.Index(plain, []byte{0xff, 0xda})
	many := slices.Concat(plain[:at], bytes.Repeat(plain[at:len(plain)-2], 6), []byte{0xff, 0xd9})
	q := filepath.Join(t.TempDir(), "a.jpg")
	os.WriteFile(q, many, 0o644)
	if _, _, _, err := decode(q, 100, 100); err != errCostly {
		t.Errorf("simple with six scans: %v", err)
	}
	// What follows the end of the picture, such as a video, does not count.
	good := slices.Concat(encoded(t, "jpg", sample(40, 20)), bytes.Repeat(scan, 200))
	p := filepath.Join(t.TempDir(), "a.jpg")
	os.WriteFile(p, good, 0o644)
	if _, w, _, err := decode(p, 100, 100); err != nil || w != 40 {
		t.Errorf("a photo with data behind it: %v", err)
	}
}

func TestDamagedPictureIsReadOnce(t *testing.T) {
	data := encoded(t, "png", sample(300, 300))
	s := source(t, map[string][]byte{"a.png": data[:len(data)-60]})
	s.Load("a.png", 0)
	before := s.Get("a.png")
	s.Store.Recheck()
	s.Load("a.png", 0)
	if before.Problem == "" || s.Get("a.png") != before {
		t.Fatal("decoded again without a change")
	}
}
