//go:build ignore

// Run with "go build -o /tmp/agentterm-study /path/to/agentterm.go" from
// an AgentTerm checkout. It exercises that checkout without a module change.
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"io"
	"log"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/pridkett/agentterm/kitty"
	"github.com/pridkett/agentterm/vt"
)

func main() {
	if len(os.Args) != 5 {
		log.Fatal("expected columns, rows, cell width, cell height")
	}
	var geom [4]int
	for i := range geom {
		var err error
		geom[i], err = strconv.Atoi(os.Args[i+1])
		if err != nil || geom[i] <= 0 {
			log.Fatal("invalid terminal geometry")
		}
	}
	cell := image.Pt(geom[2], geom[3])
	store := kitty.NewStore(kitty.Limits{Bytes: 64 * 1024 * 1024})
	var replies bytes.Buffer
	var term *vt.Terminal
	term = vt.New(geom[0], geom[1], vt.Options{
		CellSize: cell, Reply: &replies,
		Hooks: vt.Hooks{APC: func(p []byte) { store.APC(term, p) },
			Scroll: store.Scroll, Clear: store.Clear},
	})
	in, out := bufio.NewReader(os.Stdin), bufio.NewWriter(os.Stdout)
	for {
		head, err := in.ReadString('\n')
		if err == io.EOF {
			return
		}
		if err != nil {
			log.Fatal(err)
		}
		var count, dump int
		if _, err := fmt.Sscanf(head, "%d %d", &count, &dump); err != nil || count < 0 || count > 16*1024*1024 {
			log.Fatal("invalid terminal payload length")
		}
		wire := make([]byte, count)
		if _, err := io.ReadFull(in, wire); err != nil {
			log.Fatal(err)
		}
		replies.Reset()
		start := time.Now()
		term.Write(wire)
		layers := store.Layers(term.Snapshot().Alt, cell)
		elapsed := float64(time.Since(start).Nanoseconds()) / 1e6
		var usage syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
			log.Fatal(err)
		}
		rss := usage.Maxrss
		if runtime.GOOS != "darwin" {
			rss *= 1024
		}
		ids := make(map[image.Image]uint32)
		for _, item := range store.Images() {
			ids[item.Img] = item.ID
		}
		items := make([][]any, 0, len(layers))
		var rasters [][]byte
		for _, layer := range layers {
			bounds := layer.Img.Bounds()
			n := 0
			if dump != 0 {
				raster := image.NewNRGBA(image.Rectangle{Max: bounds.Size()})
				draw.Draw(raster, raster.Bounds(), layer.Img, bounds.Min, draw.Src)
				n = len(raster.Pix)
				rasters = append(rasters, raster.Pix)
			}
			at := image.Pt(layer.Cell.X*cell.X, layer.Cell.Y*cell.Y).Add(layer.Offset)
			src := layer.Src.Sub(bounds.Min)
			items = append(items, []any{ids[layer.Img], bounds.Dx(), bounds.Dy(), "RGBA",
				at.X, at.Y, layer.Size.X, layer.Size.Y, src.Min.X, src.Min.Y, src.Dx(), src.Dy(), layer.Z, n})
		}
		if err := json.NewEncoder(out).Encode(map[string]any{
			"layers": items, "ms": elapsed, "rss": rss, "stored": store.Bytes(),
			"reply_hex": hex.EncodeToString(replies.Bytes()),
		}); err != nil {
			log.Fatal(err)
		}
		for _, raster := range rasters {
			if _, err := out.Write(raster); err != nil {
				log.Fatal(err)
			}
		}
		if err := out.Flush(); err != nil {
			log.Fatal(err)
		}
	}
}
