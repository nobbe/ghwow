package icon

import (
	"encoding/binary"
	"image/color"
	"testing"
)

func tgaFile(kind byte, w, h, bits int, flags byte, body []byte) []byte {
	b := make([]byte, 18)
	b[2], b[16], b[17] = kind, byte(bits), flags
	binary.LittleEndian.PutUint16(b[12:], uint16(w))
	binary.LittleEndian.PutUint16(b[14:], uint16(h))
	return append(b, body...)
}

func at(t *testing.T, img interface{ At(x, y int) color.Color }, x, y int, want color.NRGBA) {
	t.Helper()
	if got := color.NRGBAModel.Convert(img.At(x, y)); got != want {
		t.Fatalf("(%d,%d) = %v, want %v", x, y, got, want)
	}
}

func TestTGAKinds(t *testing.T) {
	red, blue := []byte{0, 0, 255, 255}, []byte{255, 0, 0, 128}
	// bottom-up 32 bit: the first row in the file is the bottom one
	img, err := DecodeTGA(tgaFile(2, 1, 2, 32, 8, append(append([]byte{}, red...), blue...)))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 0, 1, color.NRGBA{255, 0, 0, 255})
	at(t, img, 0, 0, color.NRGBA{0, 0, 255, 128})
	// top-down 24 bit
	img, err = DecodeTGA(tgaFile(2, 1, 2, 24, 0x20, []byte{0, 0, 255, 255, 0, 0}))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 0, 0, color.NRGBA{255, 0, 0, 255})
	at(t, img, 0, 1, color.NRGBA{0, 0, 255, 255})
	// run length coded: a run of 3 red, then 1 raw blue
	rle := append([]byte{0x82}, red...)
	rle = append(rle, 0x00)
	rle = append(rle, blue...)
	img, err = DecodeTGA(tgaFile(10, 2, 2, 32, 0x20, rle))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 1, 0, color.NRGBA{255, 0, 0, 255})
	at(t, img, 1, 1, color.NRGBA{0, 0, 255, 128})
	// grey
	img, err = DecodeTGA(tgaFile(3, 1, 1, 8, 0, []byte{77}))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 0, 0, color.NRGBA{77, 77, 77, 255})
	// colour mapped (two colours)
	f := tgaFile(1, 1, 1, 8, 0, nil)
	f[1], f[5], f[7] = 1, 2, 24
	f = append(f, 0, 0, 255, 0, 255, 0, 1) // palette: red, green; pixel 1
	img, err = DecodeTGA(f)
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 0, 0, color.NRGBA{0, 255, 0, 255})
}

func TestTGAErrors(t *testing.T) {
	cmap := tgaFile(1, 1, 1, 8, 0, []byte{9})
	cmap[1], cmap[5], cmap[7] = 1, 1, 24
	cases := map[string][]byte{
		"short":       {1, 2, 3},
		"no size":     tgaFile(2, 0, 1, 24, 0, nil),
		"huge":        tgaFile(2, 60000, 60000, 24, 0, nil),
		"truncated":   tgaFile(2, 4, 4, 24, 0, []byte{1, 2, 3}),
		"odd depth":   tgaFile(2, 1, 1, 16, 0, []byte{1, 2}),
		"odd grey":    tgaFile(3, 1, 1, 16, 0, []byte{1, 2}),
		"odd kind":    tgaFile(7, 1, 1, 24, 0, []byte{1, 2, 3}),
		"no map":      tgaFile(1, 1, 1, 8, 0, []byte{0}),
		"map cut off": cmap,
		"rle cut off": tgaFile(10, 4, 4, 24, 0, []byte{0x83, 1, 2}),
		"rle raw cut": tgaFile(10, 4, 4, 24, 0, []byte{0x03, 1, 2}),
		"rle empty":   tgaFile(10, 4, 4, 24, 0, nil),
	}
	badIndex := tgaFile(1, 1, 1, 8, 0, []byte{0, 0, 0, 200})
	badIndex[1], badIndex[5], badIndex[7] = 1, 1, 24
	cases["colour outside map"] = badIndex
	for name, in := range cases {
		if _, err := DecodeTGA(in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// blpFile builds a BLP2 file of one picture.
func blpFile(encoding, alphaDepth, alphaEnc byte, w, h int, pal, data []byte) []byte {
	b := make([]byte, 148+1024)
	copy(b, "BLP2")
	binary.LittleEndian.PutUint32(b[4:], 1)
	b[8], b[9], b[10] = encoding, alphaDepth, alphaEnc
	binary.LittleEndian.PutUint32(b[12:], uint32(w))
	binary.LittleEndian.PutUint32(b[16:], uint32(h))
	binary.LittleEndian.PutUint32(b[20:], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[84:], uint32(len(data)))
	copy(b[148:], pal)
	return append(b, data...)
}

func TestBLPKinds(t *testing.T) {
	// palette, 8 bit alpha: colour 1 is red (BGRA order in the file)
	pal := make([]byte, 8)
	copy(pal[4:], []byte{0, 0, 255, 0})
	img, err := DecodeBLP(blpFile(1, 8, 0, 2, 1, pal, []byte{1, 0, 200, 40}))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 0, 0, color.NRGBA{255, 0, 0, 200})
	at(t, img, 1, 0, color.NRGBA{0, 0, 0, 40})
	for _, d := range []byte{0, 1, 4} { // no alpha, 1 bit, 4 bit
		data := []byte{1, 1, 0xFF}
		if _, err := DecodeBLP(blpFile(1, d, 0, 2, 1, pal, data)); err != nil {
			t.Fatal(d, err)
		}
	}
	// uncompressed BGRA
	img, err = DecodeBLP(blpFile(3, 8, 8, 1, 1, nil, []byte{255, 0, 0, 99}))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 0, 0, color.NRGBA{0, 0, 255, 99})
	// DXT1: two equal colours 0xF800 (red) and index 0 everywhere
	dxt1 := []byte{0x00, 0xF8, 0x00, 0xF8, 0, 0, 0, 0}
	img, err = DecodeBLP(blpFile(2, 0, 0, 4, 4, nil, dxt1))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 3, 3, color.NRGBA{255, 0, 0, 255})
	// DXT1 with the clear fourth colour: c0 <= c1, every index 3
	dxt1 = []byte{0x00, 0x00, 0x00, 0xF8, 0xFF, 0xFF, 0xFF, 0xFF}
	img, err = DecodeBLP(blpFile(2, 1, 0, 4, 4, nil, dxt1))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 0, 0, color.NRGBA{})
	// DXT3: alpha nibbles all 0xF, then the colour block
	dxt3 := append([]byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}, 0x00, 0xF8, 0x00, 0xF8, 0, 0, 0, 0)
	img, err = DecodeBLP(blpFile(2, 8, 1, 4, 4, nil, dxt3))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 1, 1, color.NRGBA{255, 0, 0, 255})
	// DXT5: alpha end values 255 and 0, index 0 everywhere (= 255); the picture is 5x5, so 4 blocks
	blk := []byte{255, 0, 0, 0, 0, 0, 0, 0, 0x00, 0xF8, 0x00, 0xF8, 0, 0, 0, 0}
	img, err = DecodeBLP(blpFile(2, 8, 7, 5, 5, nil, append(append(append(append([]byte{}, blk...), blk...), blk...), blk...)))
	if err != nil {
		t.Fatal(err)
	}
	at(t, img, 4, 4, color.NRGBA{255, 0, 0, 255})
}

func TestDXT5AlphaTables(t *testing.T) {
	// a0 > a1: eight steps (index 2 is 185, index 7 is 114); a0 <= a1: six steps, then 0 and 255
	a := dxt5Alpha([]byte{200, 100, 0xFA, 0xAC, 0, 0, 0, 0}) // indices 2,7,... in the first bytes
	if a[0] != 185 || a[1] != 114 {
		t.Fatalf("%v", a[:3])
	}
	b := dxt5Alpha([]byte{10, 200, 0b11_110_111, 0xFF, 0, 0, 0, 0}) // indices 7 then 6
	if b[0] != 255 || b[1] != 0 {
		t.Fatalf("%v", b[:3])
	}
}

func TestBLPErrors(t *testing.T) {
	ok := blpFile(3, 8, 8, 1, 1, nil, []byte{1, 2, 3, 4})
	cases := map[string][]byte{
		"short":         []byte("BLP2"),
		"not blp":       append([]byte("BLP1"), make([]byte, 200)...),
		"no size":       blpFile(3, 8, 8, 0, 1, nil, nil),
		"huge":          blpFile(3, 8, 8, 70000, 1, nil, nil),
		"unknown":       blpFile(9, 8, 8, 1, 1, nil, []byte{1, 2, 3, 4}),
		"raw cut":       blpFile(3, 8, 8, 4, 4, nil, []byte{1, 2, 3, 4}),
		"dxt cut":       blpFile(2, 0, 0, 8, 8, nil, []byte{1, 2, 3, 4}),
		"dxt alpha":     blpFile(2, 8, 3, 4, 4, nil, make([]byte, 16)),
		"palette cut":   blpFile(1, 8, 0, 4, 4, nil, []byte{1}),
		"palette alpha": blpFile(1, 3, 0, 1, 1, nil, []byte{1, 1, 1}),
	}
	out := append([]byte{}, ok...)
	binary.LittleEndian.PutUint32(out[84:], 9999)
	cases["outside file"] = out
	noPal := append([]byte{}, ok[:148]...)
	noPal[8] = 1
	cases["no palette"] = noPal
	for name, in := range cases {
		if _, err := DecodeBLP(in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(tgaFile(10, 2, 2, 32, 0, []byte{0x83, 1, 2, 3, 4}))
	f.Add(blpFile(2, 8, 7, 4, 4, nil, make([]byte, 16)))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<16 {
			return
		}
		DecodeTGA(b)
		DecodeBLP(b)
	})
}
