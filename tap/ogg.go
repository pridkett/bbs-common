package tap

import (
	"bytes"
	"encoding/binary"
	"errors"
	"time"
)

// OpusInfo reads the channel count and length of a complete, single-stream
// Ogg Opus file. It checks the page structure, not the audio.
func OpusInfo(data []byte) (channels int, length time.Duration, err error) {
	var serial uint32
	var preSkip, granule uint64
	ended := false
	for offset, page := 0, 0; offset < len(data); page++ {
		h := data[offset:]
		if ended || len(h) < 27 || !bytes.Equal(h[:4], []byte("OggS")) || h[4] != 0 {
			return 0, 0, errors.New("not a single Ogg stream")
		}
		segments := int(h[26])
		body := 27 + segments
		if len(h) < body {
			return 0, 0, errors.New("truncated Ogg page")
		}
		size := 0
		for _, n := range h[27:body] {
			size += int(n)
		}
		if len(h) < body+size {
			return 0, 0, errors.New("truncated Ogg page")
		}
		pageSerial := binary.LittleEndian.Uint32(h[14:])
		if page == 0 {
			head := h[body : body+size]
			if h[5]&2 == 0 || size < 19 || !bytes.Equal(head[:8], []byte("OpusHead")) || head[8] != 1 {
				return 0, 0, errors.New("not an Ogg Opus file")
			}
			channels = int(head[9])
			preSkip = uint64(binary.LittleEndian.Uint16(head[10:]))
			serial = pageSerial
		} else if pageSerial != serial {
			return 0, 0, errors.New("more than one Ogg stream")
		}
		if position := binary.LittleEndian.Uint64(h[6:]); position != ^uint64(0) {
			granule = position
		}
		ended = h[5]&4 != 0
		offset += body + size
	}
	if !ended || granule <= preSkip {
		return 0, 0, errors.New("incomplete Ogg Opus file")
	}
	return channels, time.Duration(granule-preSkip) * time.Second / 48000, nil
}
