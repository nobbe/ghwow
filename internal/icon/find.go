package icon

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path"
	"strings"

	_ "image/jpeg" // registered for image.Decode
)

// exts are the picture files an addon's IconTexture can name (the game leaves the extension out).
var exts = []string{".tga", ".blp", ".png", ".jpg", ".jpeg"}

func known(p string) bool {
	e := strings.ToLower(path.Ext(p))
	for _, x := range exts {
		if e == x {
			return true
		}
	}
	return false
}

// Resolve finds the picture a ".toc" file's IconTexture names among the files of a repository. The
// texture is a game path, "Interface\AddOns\<Addon>\<path>", so only a picture inside an addon can
// be found: the game's own icons (Interface\Icons\...) are not in a repository. folder is where the
// toc file is, "" for the top of the repository. The result is a path of files, or "".
func Resolve(texture, folder string, files []string) string {
	t := strings.ReplaceAll(strings.TrimSpace(texture), "\\", "/")
	const prefix = "interface/addons/"
	if len(t) <= len(prefix) || !strings.EqualFold(t[:len(prefix)], prefix) {
		return ""
	}
	name, rest, ok := strings.Cut(t[len(prefix):], "/")
	if !ok || rest == "" {
		return ""
	}
	index := make(map[string]string, len(files))
	for _, f := range files {
		index[strings.ToLower(f)] = f
	}
	tries := []string{path.Join(name, rest)} // the addon's folder at the top
	if folder == "" || strings.EqualFold(path.Base(folder), name) {
		tries = append([]string{path.Join(folder, rest)}, tries...)
	}
	for _, base := range tries {
		if p := lookup(index, base); p != "" {
			return p
		}
	}
	return deeper(files, path.Join(name, rest))
}

// deeper finds the picture in a folder of that name anywhere in the repository.
func deeper(files []string, tail string) string {
	suffix := "/" + strings.ToLower(tail)
	for _, f := range files {
		low := strings.ToLower(f)
		if !known(f) {
			continue
		}
		if strings.HasSuffix(low, suffix) || strings.HasSuffix(strings.TrimSuffix(low, path.Ext(low)), suffix) {
			return f
		}
	}
	return ""
}

func lookup(index map[string]string, base string) string {
	base = strings.ToLower(base)
	for _, e := range append([]string{""}, exts...) {
		if p, ok := index[base+e]; ok && known(p) {
			return p
		}
	}
	return ""
}

// Decode reads a picture by what its file name ends in.
func Decode(name string, data []byte) (image.Image, error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".tga":
		return DecodeTGA(data)
	case ".blp":
		return DecodeBLP(data)
	case ".png", ".jpg", ".jpeg":
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if cfg.Width > maxSide || cfg.Height > maxSide {
			return nil, errors.New("picture too large")
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		return img, err
	}
	return nil, errors.New("not a known picture type")
}

// Small makes a picture fit in a square of side pixels, by averaging; a smaller one is kept.
func Small(img image.Image, side int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= side && h <= side {
		return img
	}
	nw, nh := max(1, w*side/max(w, h)), max(1, h*side/max(w, h))
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+x*w/nw, b.Min.X+max(x*w/nw+1, (x+1)*w/nw)
			y0, y1 := b.Min.Y+y*h/nh, b.Min.Y+max(y*h/nh+1, (y+1)*h/nh)
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := img.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			out.Set(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: uint16(a / n)})
		}
	}
	return out
}

// PNG is the picture as a PNG file.
func PNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}
