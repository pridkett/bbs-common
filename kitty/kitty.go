// Package kitty speaks the Kitty terminal graphics protocol for BBS-style
// programs: probing a caller's terminal for support without losing their
// keystrokes, and encoding images for direct transmission.
package kitty

import (
	"encoding/base64"
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// Query asks the terminal to validate a one-pixel direct RGB image without
// storing it. A supporting terminal answers "ESC _ G i=<id> ; OK ESC \".
func Query(id uint32) string {
	return fmt.Sprintf("\x1b_Gi=%d,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\", id)
}

// ParseReply reads the payload of a graphics reply, the text between "ESC _ G"
// and the string terminator, such as "i=31;OK" or kitty's "i=31,r=1;OK" for
// a frame command. ok reports whether the terminal accepted the request with
// that ID.
func ParseReply(payload string) (id uint32, ok, valid bool) {
	header, status, found := strings.Cut(payload, ";")
	header, _, _ = strings.Cut(header, ",")
	raw, isID := strings.CutPrefix(header, "i=")
	if !found || !isID {
		return 0, false, false
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0, false, false
	}
	return uint32(n), status == "OK", true
}

// UploadPNG returns the APC sequences that transmit already encoded PNG data
// with the given control options, split into protocol-sized chunks. The PNG
// is sent as is, so its palette and compression reach the terminal. Include
// "f=100" and an image ID among options.
func UploadPNG(data []byte, options ...string) string {
	payload := base64.StdEncoding.EncodeToString(data)
	var out strings.Builder
	for len(payload) > 0 {
		n := min(kitty.MaxChunkSize, len(payload))
		more := "m=0"
		if n < len(payload) {
			more = "m=1"
		}
		out.WriteString(ansi.KittyGraphics([]byte(payload[:n]), append(options, more)...))
		payload = payload[n:]
		// Later chunks carry only m, but frame data must repeat its action.
		if slices.Contains(options, "a=f") {
			options = []string{"a=f"}
		} else {
			options = nil
		}
	}
	return out.String()
}

// Delete removes images quietly. Mode "I" frees image id and its data;
// mode "i" with a nonzero placement removes only that placement.
func Delete(id uint32, mode string, placement uint32) string {
	fields := []string{"a=d", "d=" + mode, "i=" + strconv.FormatUint(uint64(id), 10), "q=2"}
	if placement != 0 {
		fields = append(fields, "p="+strconv.FormatUint(uint64(placement), 10))
	}
	return ansi.KittyGraphics(nil, fields...)
}

// Image is an image encoded once for direct transmission and placed at a
// default cell footprint.
type Image struct {
	cols, rows int
	show, hide string
}

// NewImage encodes img as a PNG with the given image ID and default size in
// cells.
func NewImage(img image.Image, id, cols, rows int) (*Image, error) {
	var out strings.Builder
	err := kitty.EncodeGraphics(&out, img, &kitty.Options{
		ID: id, Format: kitty.PNG, Transmission: kitty.Direct, Action: kitty.TransmitAndPut,
		Quiet: 2, Chunk: true, DoNotMoveCursor: true,
	})
	if err != nil {
		return nil, err
	}
	return &Image{cols: cols, rows: rows, show: strings.TrimPrefix(out.String(), "\x1b_G"),
		hide: Delete(uint32(id), "I", 0)}, nil
}

// At places the image at a one-based cell without moving the cursor past it.
func (i *Image) At(row, col int) string { return i.AtSize(row, col, i.cols, i.rows) }

// AtSize places the image at a one-based cell and the requested cell size.
func (i *Image) AtSize(row, col, cols, rows int) string {
	return fmt.Sprintf("\x1b[%d;%dH\x1b_Gc=%d,r=%d,", row, col, cols, rows) + i.show
}

// Delete removes this image from the terminal and frees its data.
func (i *Image) Delete() string { return i.hide }

// Size is the image's default footprint in cells.
func (i *Image) Size() (cols, rows int) { return i.cols, i.rows }
