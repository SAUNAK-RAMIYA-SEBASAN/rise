package app

import (
	"image"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/picture"
)

// pictureMsg says that a picture was loaded, or turned out not to be one.
type pictureMsg struct{}

// pictureSource says where the pictures of the current file come from and how
// large they may be. It is empty if images are shown as text.
func (m *Model) pictureSource() picture.Source {
	// Without colors, half blocks show nothing but a solid area.
	coarse := m.screenCaps.Protocol == tea.ImageProtocolAuto || m.screenCaps.Protocol == tea.ImageProtocolHalfBlocks
	if !m.config.Images || m.noColor && coarse {
		return picture.Source{}
	}
	s := picture.Source{
		Store: m.pictures, CellWidth: m.screenCaps.CellWidth, CellHeight: m.screenCaps.CellHeight,
		Rows: max(4, m.height-4),
	}
	s.Width, s.Height = max(1, m.pv.ContentWidth())*s.CellWidth, s.Rows*s.CellHeight
	if m.file.Path != "" {
		s.Dir = filepath.Dir(m.file.Path)
	}
	return s
}

// loadPicture loads the next picture that Preview needs. One at a time, so that
// the memory for decoding is only needed once.
func (m *Model) loadPicture() tea.Cmd {
	if m.picturing || m.quitting || m.mode != modePreview || !m.rendered {
		return nil
	}
	load := m.pv.Wanted()
	if load == nil {
		return nil
	}
	m.picturing = true
	return func() tea.Msg {
		load()
		return pictureMsg{}
	}
}

// around cuts a box out of images, since they are drawn over any text.
func around(images []tea.Image, box image.Rectangle) []tea.Image {
	var out []tea.Image
	for _, im := range images {
		c := *im.Clip
		for _, part := range []image.Rectangle{
			{Min: c.Min, Max: image.Pt(c.Max.X, box.Min.Y)},
			{Min: image.Pt(c.Min.X, box.Max.Y), Max: c.Max},
			{Min: image.Pt(c.Min.X, box.Min.Y), Max: image.Pt(box.Min.X, box.Max.Y)},
			{Min: image.Pt(box.Max.X, box.Min.Y), Max: image.Pt(c.Max.X, box.Max.Y)},
		} {
			if part = part.Intersect(c); !part.Empty() {
				im.Clip = &part
				out = append(out, im)
			}
		}
	}
	return out
}
