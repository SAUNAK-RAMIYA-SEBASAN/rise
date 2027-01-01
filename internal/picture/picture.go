// Package picture loads local images for Preview. Image files are untrusted: a
// small one can ask for gigabytes, so size and dimensions are checked before
// anything is decoded, and only a copy that fits the screen is kept.
package picture

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // the formats that can be shown
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	_ "golang.org/x/image/webp"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/picture/svg"
)

const (
	maxFile   = 20 << 20
	maxPixels = 24_000_000
	maxSide   = 30_000
	maxMemory = 200 << 20 // while decoding
	maxScans  = 100
)

var (
	errFile   = fmt.Errorf("larger than %d MB", maxFile>>20)
	errPixels = fmt.Errorf("more than %d million pixels", maxPixels/1_000_000)
	errCostly = svg.ErrCostly
	errKind   = errors.New("not a PNG, JPG, WebP, GIF or SVG image")
	errBroken = svg.ErrBroken
)

// decode reads the image at path, scaled down to fit w×h pixels. It also
// returns the size the image has by itself.
func decode(path string, w, h int) (img *image.RGBA, width, height int, err error) {
	defer func() {
		if recover() != nil { // a bug in a decoder must not end the program
			img, err = nil, errBroken
		}
	}()
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, plain(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, 0, plain(err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, 0, errKind
	}
	if info.Size() > maxFile {
		return nil, 0, 0, errFile
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, 0, 0, plain(err)
	}
	if len(data) > maxFile {
		return nil, 0, 0, errFile
	}
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		if len(data) > 100<<10 {
			defer debug.FreeOSMemory()
		}
		img, width, height, err = svg.Draw(data, w, h)
		return img, width, height, err
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) {
		return nil, 0, 0, errKind
	}
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return nil, 0, 0, errBroken
	}
	turn, perPixel := 1, 4
	switch {
	case format == "jpeg":
		var progressive bool
		var scans int
		progressive, scans, turn = jpegInfo(data)
		if scans > maxScans || scans > 4 && !progressive { // one for each color is enough
			return nil, 0, 0, errCostly
		}
		cmyk := c.ColorModel == color.CMYKModel
		switch { // when progressive, the decoder keeps every coefficient
		case progressive && cmyk:
			perPixel = 24
		case progressive:
			perPixel = 15
		case cmyk:
			perPixel = 8
		}
	case format == "png" && len(data) > 28 && data[28] != 0: // interlaced, so decoded in parts
		perPixel = 16
	case c.ColorModel == color.RGBA64Model || c.ColorModel == color.NRGBA64Model:
		perPixel = 8
	}
	if c.Width > maxSide || c.Height > maxSide || c.Width*c.Height > maxPixels {
		return nil, 0, 0, errPixels
	}
	if c.Width*c.Height*perPixel > maxMemory {
		return nil, 0, 0, errCostly
	}
	if c.Width*c.Height*perPixel > 16<<20 {
		defer debug.FreeOSMemory() // or a photo would keep the program large for minutes
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, errBroken
	}
	b := src.Bounds()
	// Check again: the first frame of a GIF, for one, has a size of its own.
	if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx()*b.Dy() > maxPixels {
		return nil, 0, 0, errBroken
	}
	if turn >= 5 {
		w, h = h, w
	}
	img = turned(shrink(src, w, h), turn)
	width, height = b.Dx(), b.Dy()
	if turn >= 5 {
		width, height = height, width
	}
	return img, width, height, nil
}

// plain leaves the path out of an error, since the reader sees it anyway.
func plain(err error) error {
	var p *os.PathError
	if errors.As(err, &p) {
		return p.Err
	}
	return err
}

// shrink returns src, no larger than w×h and with its proportions kept. Each
// pixel is the average of those it stands for. It never enlarges.
func shrink(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	w, h = min(max(w, 1), sw), min(max(h, 1), sh)
	if sw*h > sh*w {
		h = max(sh*w/sw, 1)
	} else {
		w = max(sw*h/sh, 1)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	at := reader(src)
	sums, counts := make([]uint64, 4*w), make([]uint64, w)
	column := make([]int32, sw)
	for x := range sw {
		column[x] = int32(x * w / sw)
	}
	y := 0
	for sy := range sh {
		row := at(b.Min.Y + sy)
		for x := range sw {
			c, p := column[x], row[4*x:4*x+4:4*x+4]
			s := sums[4*c : 4*c+4 : 4*c+4]
			s[0] += uint64(p[0])
			s[1] += uint64(p[1])
			s[2] += uint64(p[2])
			s[3] += uint64(p[3])
			counts[c]++
		}
		if (sy+1)*h/sh == y && sy+1 < sh {
			continue
		}
		for x, n := range counts {
			for i := range 4 {
				out.Pix[y*out.Stride+4*x+i] = uint8((sums[4*x+i] + n/2) / n)
			}
		}
		clear(sums)
		clear(counts)
		y++
	}
	return out
}

// turned applies the orientation that cameras store next to a photo.
func turned(src *image.RGBA, turn int) *image.RGBA {
	if turn <= 1 || turn > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if turn >= 5 {
		dw, dh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			sx, sy := x, y
			switch turn {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(out.Pix[y*out.Stride+4*x:][:4], src.Pix[sy*src.Stride+4*sx:][:4])
		}
	}
	return out
}
