package kitty

import (
	"image"
	"strconv"
)

// The commands below work on stored frames of an uploaded image: the root
// frame (1) is the image itself, and further frames hold sprite sheets or
// animation. Use them only when Probe.DetectFrames reports support; every
// command is quiet.

// EditFrame replaces the rectangle of frame (1 is the image itself) that
// starts at at with PNG data, without blending, and repaints the image's
// placements. Only the changed pixels cross the wire.
func EditFrame(id uint32, frame int, at image.Point, size image.Point, png []byte) string {
	return UploadPNG(png, "a=f", "f=100", "i="+u32(id), "r="+strconv.Itoa(frame),
		"x="+strconv.Itoa(at.X), "y="+strconv.Itoa(at.Y),
		"s="+strconv.Itoa(size.X), "v="+strconv.Itoa(size.Y), "X=1", "q=2")
}

// AddFrame appends a frame of PNG data covering the whole image. gap is the
// frame's playback delay in milliseconds; a negative gap stores it as a
// gapless frame that playback skips, such as a sprite sheet kept beside the
// image for CopyFrame.
func AddFrame(id uint32, gap int, png []byte) string {
	options := []string{"a=f", "f=100", "i=" + u32(id), "q=2"}
	if gap != 0 {
		options = append(options, "z="+strconv.Itoa(gap))
	}
	return UploadPNG(png, options...)
}

// CopyFrame copies from, a rectangle of frame src, to the point to in frame
// dst of the same image. Copying a sprite from a stored sheet into the root
// frame redraws it on screen for a few dozen bytes. blend alpha-blends the
// copy instead of replacing pixels.
func CopyFrame(id uint32, src, dst int, from image.Rectangle, to image.Point, blend bool) string {
	fields := "a=c,i=" + u32(id) + ",r=" + strconv.Itoa(src) + ",c=" + strconv.Itoa(dst) +
		",X=" + strconv.Itoa(from.Min.X) + ",Y=" + strconv.Itoa(from.Min.Y) +
		",w=" + strconv.Itoa(from.Dx()) + ",h=" + strconv.Itoa(from.Dy()) +
		",x=" + strconv.Itoa(to.X) + ",y=" + strconv.Itoa(to.Y)
	if !blend {
		fields += ",C=1"
	}
	return "\x1b_G" + fields + ",q=2\x1b\\"
}

// AnimationState is how the terminal plays an image's frames.
type AnimationState int

const (
	AnimationStop    AnimationState = 1 // hold the current frame
	AnimationLoading AnimationState = 2 // play, then wait at the last frame for more
	AnimationLoop    AnimationState = 3 // play and loop
)

// Animate starts or stops terminal-side playback of an image's frames.
// loops limits playback to loops plays when above 0; 0 loops forever.
// Playback costs no bandwidth once the frames are stored.
func Animate(id uint32, state AnimationState, loops int) string {
	fields := "a=a,i=" + u32(id) + ",s=" + strconv.Itoa(int(state))
	if loops > 0 {
		// The protocol counts the first play: v=1 is infinite, v=n plays n-1 more times.
		fields += ",v=" + strconv.Itoa(loops+1)
	} else {
		fields += ",v=1"
	}
	return "\x1b_G" + fields + ",q=2\x1b\\"
}

// ShowFrame makes frame (from 1) the image's current frame.
func ShowFrame(id uint32, frame int) string {
	return "\x1b_Ga=a,i=" + u32(id) + ",c=" + strconv.Itoa(frame) + ",q=2\x1b\\"
}

// SetFrameGap changes how long frame (from 1) shows during playback.
func SetFrameGap(id uint32, frame, gap int) string {
	return "\x1b_Ga=a,i=" + u32(id) + ",r=" + strconv.Itoa(frame) + ",z=" + strconv.Itoa(gap) + ",q=2\x1b\\"
}

func u32(n uint32) string { return strconv.FormatUint(uint64(n), 10) }
