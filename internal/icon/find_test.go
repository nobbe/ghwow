package icon

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	files := []string{"README.md", "Gargul/Assets/Buttons/minimap.tga", "Gargul/Gargul.toc", "OneForAll/Assets/Icon.PNG",
		"src/Deep/Core/art/logo.blp", "src/Deep/art/notes.txt", "root.png"}
	cases := []struct{ tex, folder, want string }{
		{`Interface\AddOns\Gargul\Assets\Buttons\minimap`, "Gargul", "Gargul/Assets/Buttons/minimap.tga"},
		{`interface/addons/gargul/assets/buttons/MINIMAP`, "Gargul", "Gargul/Assets/Buttons/minimap.tga"},
		{`Interface\AddOns\OneForAll\Assets\Icon.png`, "OneForAll", "OneForAll/Assets/Icon.PNG"},
		{`Interface\AddOns\OneForAll\Assets\Icon`, "elsewhere", "OneForAll/Assets/Icon.PNG"}, // by the folder at the top
		{`Interface\AddOns\Core\art\logo`, "src/Deep/Core", "src/Deep/Core/art/logo.blp"},    // folder deeper down
		{`Interface\AddOns\Whatever\art\logo`, "somewhere", ""},                              // another addon's name: no guess
		{`Interface\AddOns\X\root`, "", "root.png"},                                          // addon in the root
		{`Interface\Icons\Trade_Fishing`, "Gargul", ""},                                      // the game's own
		{`Interface\AddOns\Gargul\Assets\nothing`, "Gargul", ""},                             // not there
		{`Interface\AddOns\Gargul`, "Gargul", ""},                                            // no file named
		{`Interface\AddOns\Gargul\notes`, "src/Deep", ""},                                    // not a picture
		{``, "", ""},
	}
	for _, c := range cases {
		if got := Resolve(c.tex, c.folder, files); got != c.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", c.tex, c.folder, got, c.want)
		}
	}
}

func TestDecodeByName(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range src.Pix {
		src.Pix[i] = 200
	}
	asPNG := PNG(src)
	for _, name := range []string{"a.png", "A.PNG"} {
		if img, err := Decode(name, asPNG); err != nil || img.Bounds().Dx() != 8 {
			t.Fatal(name, err)
		}
	}
	var jb = new(bytesBuffer)
	if err := jpeg.Encode(jb, src, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode("a.jpg", jb.b); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode("a.tga", tgaFile(3, 1, 1, 8, 0, []byte{1})); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode("a.blp", blpFile(3, 8, 8, 1, 1, nil, []byte{1, 2, 3, 4})); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		name string
		data []byte
	}{{"a.gif", asPNG}, {"a.png", []byte("nope")}, {"a.txt", nil}} {
		if _, err := Decode(bad.name, bad.data); err == nil {
			t.Errorf("%s: no error", bad.name)
		}
	}
	// a picture with a huge claimed size is refused before it is read
	big := image.NewGray(image.Rect(0, 0, maxSide+1, 1))
	if _, err := Decode("a.png", PNG(big)); err == nil {
		t.Error("too large was read")
	}
}

type bytesBuffer struct{ b []byte }

func (w *bytesBuffer) Write(p []byte) (int, error) { w.b = append(w.b, p...); return len(p), nil }

func TestSmallAveragesAndKeepsSmall(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for x := 0; x < 4; x++ {
		for y := 0; y < 2; y++ {
			c := color.NRGBA{255, 0, 0, 255}
			if x >= 2 {
				c = color.NRGBA{0, 0, 255, 255}
			}
			src.SetNRGBA(x, y, c)
		}
	}
	small := Small(src, 2)
	if b := small.Bounds(); b.Dx() != 2 || b.Dy() != 1 {
		t.Fatal(b)
	}
	if got := color.NRGBAModel.Convert(small.At(0, 0)); got != (color.NRGBA{255, 0, 0, 255}) {
		t.Fatal(got)
	}
	if got := color.NRGBAModel.Convert(small.At(1, 0)); got != (color.NRGBA{0, 0, 255, 255}) {
		t.Fatal(got)
	}
	if Small(src, 10) != image.Image(src) {
		t.Fatal("a picture that fits is kept")
	}
	// a very thin one still gets a size
	thin := Small(image.NewNRGBA(image.Rect(0, 0, 1000, 1)), 10)
	if thin.Bounds().Dy() != 1 || thin.Bounds().Dx() != 10 {
		t.Fatal(thin.Bounds())
	}
}

func TestFindLocalAndReadLocal(t *testing.T) {
	dir := t.TempDir()
	add := func(p string, data []byte) {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), data, 0o644)
	}
	add("Gargul/Assets/Buttons/minimap.tga", []byte("x"))
	add("Gargul/Assets/notes.txt", []byte("x"))
	add("Gargul/Assets/Same.PNG", []byte("x"))
	os.Symlink(dir, filepath.Join(dir, "Gargul", "link"))
	os.Symlink(filepath.Join(dir, "Gargul", "Assets", "Same.PNG"), filepath.Join(dir, "Gargul", "Assets", "Alias.png"))
	want := func(tex, rel string) {
		t.Helper()
		got := FindLocal(dir, tex)
		if rel == "" && got != "" || rel != "" && got != filepath.Join(dir, rel) {
			t.Errorf("FindLocal(%q) = %q, want %q", tex, got, rel)
		}
	}
	want(`Interface\AddOns\Gargul\Assets\Buttons\minimap`, "Gargul/Assets/Buttons/minimap.tga")
	want(`interface\addons\GARGUL\assets\buttons\MiniMap`, "Gargul/Assets/Buttons/minimap.tga")
	want(`Interface\AddOns\Gargul\Assets\Same.png`, "Gargul/Assets/Same.PNG")
	want(`Interface\AddOns\Gargul\Assets\Alias`, "")            // a link is not followed
	want(`Interface\AddOns\Gargul\link\Gargul\Assets\Same`, "") // neither is a folder link
	want(`Interface\AddOns\Gargul\Assets\notes`, "")            // not a picture
	want(`Interface\AddOns\Nope\x\y`, "")
	want(`Interface\Icons\Trade_Fishing`, "")
	want(`Interface\AddOns\Gargul`, "")
	if b, err := ReadLocal(filepath.Join(dir, "Gargul/Assets/Same.PNG")); err != nil || string(b) != "x" {
		t.Fatal(b, err)
	}
	add("big.tga", make([]byte, 1<<20+1))
	if _, err := ReadLocal(filepath.Join(dir, "big.tga")); err == nil {
		t.Fatal("too large")
	}
	if _, err := ReadLocal(filepath.Join(dir, "none")); err == nil {
		t.Fatal("missing")
	}
	if Thumb("a.tga", []byte("junk"), 8) != nil {
		t.Fatal("junk gives no thumbnail")
	}
}
