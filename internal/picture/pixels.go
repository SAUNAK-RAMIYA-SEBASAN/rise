package picture

import (
	"encoding/binary"
	"image"
	"image/draw"
)

// reader returns a function that reads one row as RGBA. The slice it returns
// is only valid until the next call.
func reader(src image.Image) func(y int) []byte {
	b := src.Bounds()
	row := image.NewRGBA(image.Rect(0, 0, b.Dx(), 1))
	return func(y int) []byte {
		draw.Draw(row, row.Rect, src, image.Pt(b.Min.X, y), draw.Src)
		return row.Pix
	}
}

// jpegInfo walks through the segments of a JPEG the way the decoder does, which
// skips anything between them. It returns whether the picture is progressive,
// how many scans it has, each of which can cost a walk over the whole picture,
// and how it has to be turned, from 1 (not at all) to 8.
func jpegInfo(data []byte) (progressive bool, scans, turn int) {
	turn = 1
	for i := 2; i+1 < len(data); {
		kind := data[i+1]
		if data[i] != 0xff || kind == 0xff {
			i++
			continue
		}
		if kind == 0 || kind >= 0xd0 && kind <= 0xd8 { // no segment
			i += 2
			continue
		}
		if kind == 0xd9 || i+4 > len(data) { // the end
			break
		}
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if size < 2 || i+2+size > len(data) {
			break
		}
		switch kind {
		case 0xc2:
			progressive = true
		case 0xda:
			scans++
		case 0xe1:
			if t := exifTurn(data[i+4 : i+2+size]); t > 0 {
				turn = t
			}
		}
		i += 2 + size
	}
	return progressive, scans, turn
}

// exifTurn returns the orientation in an EXIF block, or 0.
func exifTurn(b []byte) int {
	if len(b) < 14 || string(b[:6]) != "Exif\x00\x00" {
		return 0
	}
	b = b[6:]
	var order binary.ByteOrder = binary.LittleEndian
	switch string(b[:2]) {
	case "II":
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	at := int64(order.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 0
	}
	n := int64(order.Uint16(b[at:]))
	for i := range n {
		e := at + 2 + 12*i
		if e+12 > int64(len(b)) {
			return 0
		}
		if order.Uint16(b[e:]) == 0x0112 {
			if v := int(order.Uint16(b[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}
