package server

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
)

// jpegOrientation reads the EXIF orientation of a JPEG: 1 (as stored) to 8.
// Phones store a portrait photo sideways and say so only here. Anything it
// cannot read is 1: a wrong guess would turn a picture that was right.
func jpegOrientation(data []byte) int {
	if !bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
		return 1
	}
	for p := data[2:]; len(p) >= 4 && p[0] == 0xFF && p[1] != 0xDA; {
		n := int(binary.BigEndian.Uint16(p[2:])) // counts itself, not the marker
		if n < 2 || len(p) < 2+n {
			return 1
		}
		if body := p[4 : 2+n]; p[1] == 0xE1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) {
			return tiffOrientation(body[6:])
		}
		p = p[2+n:]
	}
	return 1
}

// tiffOrientation finds tag 0x0112 in the first directory of an EXIF block.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if t[0] == 'I' {
		order = binary.LittleEndian
	}
	off := uint64(order.Uint32(t[4:]))
	if off+2 > uint64(len(t)) {
		return 1
	}
	dir := t[off:]
	count := int(order.Uint16(dir))
	for e := dir[2:]; count > 0 && len(e) >= 12; count, e = count-1, e[12:] {
		if order.Uint16(e) == 0x0112 {
			if o := int(order.Uint16(e[8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

// orientedImage shows an image the way its orientation says, without a second
// pixel buffer: a rotated copy of a 25-megapixel photo would not fit in
// maxDecodedBytes beside the original.
type orientedImage struct {
	image.Image
	orientation int
}

func (o orientedImage) Bounds() image.Rectangle {
	b := o.Image.Bounds()
	if o.orientation >= 5 { // 5 to 8 swap the sides
		return image.Rect(0, 0, b.Dy(), b.Dx())
	}
	return image.Rect(0, 0, b.Dx(), b.Dy())
}

func (o orientedImage) At(x, y int) color.Color {
	b := o.Image.Bounds()
	right, bottom := b.Dx()-1, b.Dy()-1
	switch o.orientation {
	case 2:
		x = right - x
	case 3:
		x, y = right-x, bottom-y
	case 4:
		y = bottom - y
	case 5:
		x, y = y, x
	case 6:
		x, y = y, bottom-x
	case 7:
		x, y = right-y, bottom-x
	case 8:
		x, y = right-y, x
	}
	return o.Image.At(b.Min.X+x, b.Min.Y+y)
}

// Opaque forwards the answer compressImage and the PNG encoder ask for.
func (o orientedImage) Opaque() bool {
	i, ok := o.Image.(interface{ Opaque() bool })
	return ok && i.Opaque()
}
