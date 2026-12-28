package icon

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
)

// DecodeBLP reads the first (largest) picture of a BLP2 file, the format of WoW's textures:
// uncompressed, with a palette, or DXT1, DXT3 or DXT5 compressed.
func DecodeBLP(b []byte) (image.Image, error) {
	if len(b) < 148 || string(b[:4]) != "BLP2" {
		return nil, errors.New("blp: not a BLP2 file")
	}
	le := binary.LittleEndian
	encoding, alphaDepth, alphaEnc := b[8], b[9], b[10]
	w, h := int(le.Uint32(b[12:])), int(le.Uint32(b[16:]))
	off, size := int(le.Uint32(b[20:])), int(le.Uint32(b[84:]))
	if w == 0 || h == 0 || w > maxSide || h > maxSide {
		return nil, fmt.Errorf("blp: bad size %dx%d", w, h)
	}
	if off < 0 || size < 0 || off+size > len(b) || off == 0 {
		return nil, errors.New("blp: the picture is outside the file")
	}
	data := b[off : off+size]
	switch encoding {
	case 1:
		if len(b) < 148+1024 {
			return nil, errors.New("blp: no palette")
		}
		return blpPalette(data, b[148:148+1024], w, h, int(alphaDepth))
	case 2:
		return blpDXT(data, w, h, alphaEnc)
	case 3:
		return blpRaw(data, w, h)
	}
	return nil, fmt.Errorf("blp: unsupported encoding %d", encoding)
}

func blpRaw(data []byte, w, h int) (image.Image, error) {
	if len(data) < w*h*4 {
		return nil, errors.New("blp: truncated")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		img.SetNRGBA(i%w, i/w, bgra(data[i*4:i*4+4]))
	}
	return img, nil
}

// blpPalette: one byte per pixel naming a colour of the palette, then the alpha values (8, 4 or 1
// bit a pixel, or none).
func blpPalette(data, pal []byte, w, h, alphaDepth int) (image.Image, error) {
	n := w * h
	alphaBytes := map[int]int{0: 0, 1: (n + 7) / 8, 4: (n + 1) / 2, 8: n}[alphaDepth]
	if len(data) < n+alphaBytes || (alphaDepth != 0 && alphaBytes == 0) {
		return nil, errors.New("blp: truncated or odd alpha")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < n; i++ {
		c := bgra(pal[int(data[i])*4 : int(data[i])*4+3])
		c.A = 255
		a := data[n:]
		switch alphaDepth {
		case 1:
			c.A = 255 * (a[i/8] >> (i % 8) & 1)
		case 4:
			c.A = 17 * (a[i/2] >> (4 * (i % 2)) & 15)
		case 8:
			c.A = a[i]
		}
		img.SetNRGBA(i%w, i/w, c)
	}
	return img, nil
}

func blpDXT(data []byte, w, h int, alphaEnc byte) (image.Image, error) {
	block := 16
	if alphaEnc == 0 {
		block = 8
	} else if alphaEnc != 1 && alphaEnc != 7 {
		return nil, fmt.Errorf("blp: unsupported alpha encoding %d", alphaEnc)
	}
	bw, bh := (w+3)/4, (h+3)/4
	if len(data) < bw*bh*block {
		return nil, errors.New("blp: truncated")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for by := 0; by < bh; by++ {
		for bx := 0; bx < bw; bx++ {
			var px [16]color.NRGBA
			decodeBlock(data[(by*bw+bx)*block:], alphaEnc, &px)
			for i, c := range px {
				if x, y := bx*4+i%4, by*4+i/4; x < w && y < h {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}
	return img, nil
}

func rgb565(v uint16) color.NRGBA {
	r, g, b := int(v>>11&31), int(v>>5&63), int(v&31)
	return color.NRGBA{R: uint8(r<<3 | r>>2), G: uint8(g<<2 | g>>4), B: uint8(b<<3 | b>>2), A: 255}
}

func mix(a, b color.NRGBA, wa, wb, div int) color.NRGBA {
	f := func(x, y uint8) uint8 { return uint8((int(x)*wa + int(y)*wb) / div) }
	return color.NRGBA{R: f(a.R, b.R), G: f(a.G, b.G), B: f(a.B, b.B), A: 255}
}

// decodeBlock decodes one 4x4 block: for DXT3 and DXT5 the alpha part comes first.
func decodeBlock(b []byte, alphaEnc byte, out *[16]color.NRGBA) {
	var alpha [16]uint8
	for i := range alpha {
		alpha[i] = 255
	}
	cb := b
	switch alphaEnc {
	case 1:
		for i := 0; i < 16; i++ {
			alpha[i] = 17 * (b[i/2] >> (4 * (i % 2)) & 15)
		}
		cb = b[8:]
	case 7:
		alpha = dxt5Alpha(b)
		cb = b[8:]
	}
	c0, c1 := binary.LittleEndian.Uint16(cb), binary.LittleEndian.Uint16(cb[2:])
	p0, p1 := rgb565(c0), rgb565(c1)
	pal := [4]color.NRGBA{p0, p1}
	if c0 > c1 || alphaEnc != 0 {
		pal[2], pal[3] = mix(p0, p1, 2, 1, 3), mix(p0, p1, 1, 2, 3)
	} else { // DXT1 with one bit of alpha: the fourth colour is clear
		pal[2], pal[3] = mix(p0, p1, 1, 1, 2), color.NRGBA{}
	}
	idx := binary.LittleEndian.Uint32(cb[4:])
	for i := 0; i < 16; i++ {
		c := pal[idx>>(2*i)&3]
		if alphaEnc != 0 {
			c.A = alpha[i]
		}
		out[i] = c
	}
}

// dxt5Alpha unpacks the 16 alpha values of a DXT5 block: two end values and 3 bit steps between.
func dxt5Alpha(b []byte) [16]uint8 {
	a0, a1 := int(b[0]), int(b[1])
	var table [8]int
	table[0], table[1] = a0, a1
	for i := 1; i <= 6; i++ {
		if a0 > a1 {
			table[i+1] = ((7-i)*a0 + i*a1) / 7
		} else if i <= 4 {
			table[i+1] = ((5-i)*a0 + i*a1) / 5
		}
	}
	if a0 <= a1 {
		table[6], table[7] = 0, 255
	}
	var bits uint64
	for i := 0; i < 6; i++ {
		bits |= uint64(b[2+i]) << (8 * i)
	}
	var out [16]uint8
	for i := range out {
		out[i] = uint8(table[bits>>(3*i)&7])
	}
	return out
}
