package server

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/stretchr/testify/require"
)

// exifSegment is an APP1 segment holding only an orientation tag.
func exifSegment(order binary.AppendByteOrder, orientation uint16) []byte {
	mark := "MM"
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		mark = "II"
	}
	t := []byte("Exif\x00\x00" + mark)
	t = order.AppendUint16(t, 42)
	t = order.AppendUint32(t, 8) // the directory follows the header
	t = order.AppendUint16(t, 1)
	t = order.AppendUint16(t, 0x0112)
	t = order.AppendUint16(t, 3) // SHORT
	t = order.AppendUint32(t, 1)
	t = order.AppendUint16(t, orientation)
	t = append(t, 0, 0, 0, 0, 0, 0)
	return append(binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(t)+2)), t...)
}

// storedFor draws an upright 40x24 scene (red, green, blue, white from the top
// left, clockwise) the way a camera with this orientation stores it.
func storedFor(orientation int) image.Image {
	const w, h = 40, 24
	corner := func(x, y int) color.RGBA {
		switch {
		case x < w/2 && y < h/2:
			return color.RGBA{255, 0, 0, 255}
		case y < h/2:
			return color.RGBA{0, 255, 0, 255}
		case x >= w/2:
			return color.RGBA{0, 0, 255, 255}
		}
		return color.RGBA{255, 255, 255, 255}
	}
	// For each upright pixel, where the EXIF table says it is stored.
	sw, sh := w, h
	if orientation >= 5 {
		sw, sh = h, w
	}
	img := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for y := range h {
		for x := range w {
			p := map[int]image.Point{
				1: {X: x, Y: y}, 2: {X: w - 1 - x, Y: y}, 3: {X: w - 1 - x, Y: h - 1 - y}, 4: {X: x, Y: h - 1 - y},
				5: {X: y, Y: x}, 6: {X: y, Y: w - 1 - x}, 7: {X: h - 1 - y, Y: w - 1 - x}, 8: {X: h - 1 - y, Y: x},
			}[orientation]
			img.Set(p.X, p.Y, corner(x, y))
		}
	}
	return img
}

func TestCompressImage_TurnsAPhotoUpright(t *testing.T) {
	for o := 1; o <= 8; o++ {
		for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			var buf bytes.Buffer
			require.NoError(t, jpeg.Encode(&buf, storedFor(o), &jpeg.Options{Quality: 95}))
			in := append([]byte{0xFF, 0xD8}, exifSegment(order, uint16(o))...)
			in = append(in, buf.Bytes()[2:]...)

			out, _, err := compressImage(in, ".jpg")
			require.NoError(t, err)
			require.NotContains(t, string(out), "Exif", "no metadata survives")
			got, _, err := image.Decode(bytes.NewReader(out))
			require.NoError(t, err)
			require.Equal(t, image.Pt(40, 24), got.Bounds().Size(), "orientation %d", o)
			for _, c := range []struct {
				x, y int
				want [3]bool // red, green, blue present
			}{{5, 5, [3]bool{true, false, false}}, {34, 5, [3]bool{false, true, false}},
				{34, 18, [3]bool{false, false, true}}, {5, 18, [3]bool{true, true, true}}} {
				r, g, b, _ := got.At(c.x, c.y).RGBA()
				require.Equal(t, c.want, [3]bool{r > 0x8000, g > 0x8000, b > 0x8000},
					"orientation %d at %d,%d", o, c.x, c.y)
			}
		}
	}
}

// An EXIF block is the uploader's bytes. None may panic, and one that cannot
// be read leaves the picture as stored.
func TestJPEGOrientation_DamagedIsAsStored(t *testing.T) {
	good := append([]byte{0xFF, 0xD8}, exifSegment(binary.BigEndian, 6)...)
	require.Equal(t, 6, jpegOrientation(good))
	for i := range good {
		require.Equal(t, 1, jpegOrientation(good[:i]), "cut at %d", i)
	}
	require.Equal(t, 1, jpegOrientation(append([]byte{0xFF, 0xD8}, exifSegment(binary.BigEndian, 9)...)))
	farAway := bytes.Clone(good)
	copy(farAway[2+4+6+4:], []byte{0xFF, 0xFF, 0xFF, 0xFF}) // the directory offset
	require.Equal(t, 1, jpegOrientation(farAway))
}

func FuzzJPEGOrientation(f *testing.F) {
	f.Add(append([]byte{0xFF, 0xD8}, exifSegment(binary.LittleEndian, 6)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		if o := jpegOrientation(b); o < 1 || o > 8 {
			t.Fatalf("orientation %d", o)
		}
	})
}
