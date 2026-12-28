package icon

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
)

const maxSide = 4096 // the widest picture that is read

// tgaHeader is what the 18 first bytes of a TGA file say.
type tgaHeader struct {
	idLen, mapType, kind byte
	mapStart, mapLen     int
	mapBits              int
	w, h, bits           int
	topDown              bool
}

func readTGAHeader(b []byte) (tgaHeader, error) {
	if len(b) < 18 {
		return tgaHeader{}, errors.New("tga: too short")
	}
	h := tgaHeader{idLen: b[0], mapType: b[1], kind: b[2],
		mapStart: int(binary.LittleEndian.Uint16(b[3:])), mapLen: int(binary.LittleEndian.Uint16(b[5:])), mapBits: int(b[7]),
		w: int(binary.LittleEndian.Uint16(b[12:])), h: int(binary.LittleEndian.Uint16(b[14:])), bits: int(b[16]),
		topDown: b[17]&0x20 != 0}
	if h.w == 0 || h.h == 0 || h.w > maxSide || h.h > maxSide {
		return h, fmt.Errorf("tga: bad size %dx%d", h.w, h.h)
	}
	switch h.kind {
	case 1, 9:
		if h.bits != 8 || h.mapType != 1 || (h.mapBits != 24 && h.mapBits != 32) {
			return h, errors.New("tga: unsupported colour map")
		}
	case 2, 10:
		if h.bits != 24 && h.bits != 32 {
			return h, fmt.Errorf("tga: unsupported depth %d", h.bits)
		}
	case 3, 11:
		if h.bits != 8 {
			return h, fmt.Errorf("tga: unsupported depth %d", h.bits)
		}
	default:
		return h, fmt.Errorf("tga: unsupported kind %d", h.kind)
	}
	return h, nil
}

// DecodeTGA reads a Targa picture: true colour, grey or colour mapped, plain or run length coded.
func DecodeTGA(b []byte) (image.Image, error) {
	h, err := readTGAHeader(b)
	if err != nil {
		return nil, err
	}
	pos := 18 + int(h.idLen)
	if pos > len(b) {
		return nil, errors.New("tga: truncated")
	}
	var palette []color.NRGBA
	if h.mapType == 1 {
		size := (h.mapBits + 7) / 8
		end := pos + h.mapLen*size
		if end > len(b) {
			return nil, errors.New("tga: truncated colour map")
		}
		for i := 0; i < h.mapLen && (h.kind == 1 || h.kind == 9); i++ { // a map in another kind of file is skipped
			palette = append(palette, bgra(b[pos+i*size:pos+(i+1)*size]))
		}
		pos = end
	}
	step := h.bits / 8
	raw, err := tgaPixels(b[pos:], h.w*h.h, step, h.kind >= 9)
	if err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, h.w, h.h))
	for i := 0; i < h.w*h.h; i++ {
		c, err := tgaColor(h, raw[i*step:(i+1)*step], palette)
		if err != nil {
			return nil, err
		}
		x, y := i%h.w, i/h.w
		if !h.topDown {
			y = h.h - 1 - y
		}
		img.SetNRGBA(x, y, c)
	}
	return img, nil
}

func bgra(p []byte) color.NRGBA {
	c := color.NRGBA{B: p[0], G: p[1], R: p[2], A: 255}
	if len(p) >= 4 {
		c.A = p[3]
	}
	return c
}

func tgaColor(h tgaHeader, p []byte, palette []color.NRGBA) (color.NRGBA, error) {
	switch h.kind {
	case 1, 9:
		i := int(p[0]) - h.mapStart
		if i < 0 || i >= len(palette) {
			return color.NRGBA{}, errors.New("tga: colour outside the map")
		}
		return palette[i], nil
	case 3, 11:
		return color.NRGBA{R: p[0], G: p[0], B: p[0], A: 255}, nil
	}
	return bgra(p), nil
}

// tgaPixels returns n pixels of step bytes each, undoing the run length coding if there is one.
func tgaPixels(b []byte, n, step int, rle bool) ([]byte, error) {
	if !rle {
		if len(b) < n*step {
			return nil, errTruncated
		}
		return b[:n*step], nil
	}
	out := make([]byte, 0, n*step)
	for len(out) < n*step {
		var err error
		if out, b, err = tgaPacket(out, b, step); err != nil {
			return nil, err
		}
	}
	return out[:n*step], nil
}

var errTruncated = errors.New("tga: truncated")

// tgaPacket decodes one run length packet at the start of b: a head byte (the top bit says the
// packet is one pixel repeated, the rest is the count less one), then the pixel or pixels.
func tgaPacket(out, b []byte, step int) ([]byte, []byte, error) {
	if len(b) < 1 {
		return nil, nil, errTruncated
	}
	head := int(b[0])
	count := head&0x7f + 1
	b = b[1:]
	if head&0x80 == 0 { // raw pixels
		if len(b) < count*step {
			return nil, nil, errTruncated
		}
		return append(out, b[:count*step]...), b[count*step:], nil
	}
	if len(b) < step {
		return nil, nil, errTruncated
	}
	for i := 0; i < count; i++ {
		out = append(out, b[:step]...)
	}
	return out, b[step:], nil
}
