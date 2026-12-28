package syncer

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Limits on what is read from the sync target. Nothing in it is trusted.
const (
	MaxBundle = 50_000_000
	MaxFile   = 20_000_000
)

// A settings path is "account/NAME.lua" or "char/SERVER/CHARACTER/NAME.lua".
var (
	svName     = `[A-Za-z0-9_][A-Za-z0-9_.\- ]*\.lua`
	accountRe  = regexp.MustCompile(`^account/(` + svName + `)$`)
	characterR = regexp.MustCompile(`^char/([^/\\\x00]+)/([^/\\\x00]+)/(` + svName + `)$`)
)

// accountID is what stands for an account folder in the path of a settings file: a hash of its
// name, so that the name (a Battle.net account number) is not written in the sync target. A number
// can be guessed, so this keeps nothing from someone who is set on finding out; it only keeps the
// name from being read off the paths. It is the same on all the computers, which is the point.
func accountID(name string) string {
	h := sha256.Sum256([]byte("ghwow-account:" + name))
	return hex.EncodeToString(h[:8])
}

// accountPrefix begins the path of a settings file of one account folder.
func accountPrefix(name string) string { return "acct/" + accountID(name) + "/" }

var acctRe = regexp.MustCompile(`^acct/([0-9a-f]{16})/(.+)$`)

// splitAccount takes the account's id off a settings path ("acct/ID/account/X.lua").
func splitAccount(p string) (id, rest string, ok bool) {
	m := acctRe.FindStringSubmatch(p)
	if m == nil || !validPlain(m[2]) {
		return "", "", false
	}
	return m[1], m[2], true
}

// ValidPath says whether a settings path is one that ghwow itself makes: the path of an account
// folder's file, or (as older versions wrote them) the same without the account's name.
func ValidPath(p string) bool {
	if _, _, ok := splitAccount(p); ok {
		return true
	}
	return validPlain(p)
}

// validPlain says whether a path is "account/NAME.lua" or "char/SERVER/CHARACTER/NAME.lua".
func validPlain(p string) bool {
	if accountRe.MatchString(p) {
		return true
	}
	m := characterR.FindStringSubmatch(p)
	if m == nil {
		return false
	}
	for _, part := range m[1:3] {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

// file is one settings file as it sits in a bundle.
type file struct {
	MTime int64
	Data  []byte
}

func (f file) hash() string { return hashOf(f.Data) }

func hashOf(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// wireFile is a file as written in the bundle: its lines (easy to read in a diff), or base64 if it
// is not UTF-8 text.
type wireFile struct {
	MTime int64    `json:"mtime"`
	Lines []string `json:"lines,omitempty"`
	B64   string   `json:"b64,omitempty"`
}

func toWire(f file) wireFile {
	if utf8.Valid(f.Data) {
		return wireFile{MTime: f.MTime, Lines: strings.Split(string(f.Data), "\n")}
	}
	return wireFile{MTime: f.MTime, B64: base64.StdEncoding.EncodeToString(f.Data)}
}

func fromWire(w wireFile) (file, error) {
	if w.B64 != "" {
		data, err := base64.StdEncoding.Strict().DecodeString(w.B64)
		if err != nil {
			return file{}, errors.New("bad base64")
		}
		return file{w.MTime, data}, nil
	}
	data := []byte(strings.Join(w.Lines, "\n"))
	if len(data) > MaxFile {
		return file{}, errors.New("file is too large")
	}
	return file{w.MTime, data}, nil
}

// EncodeBundle writes the files of one prefix and flavor as the file kept in the sync target.
func encodeBundle(flavor string, files map[string]file) ([]byte, error) {
	wire := map[string]wireFile{}
	for p, f := range files {
		wire[p] = toWire(f)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		Format int                 `json:"format"`
		Flavor string              `json:"flavor"`
		Files  map[string]wireFile `json:"files"`
	}{1, flavor, wire})
	if err != nil || b.Len() <= gzipOver {
		return b.Bytes(), err
	}
	return gzipped(b.Bytes())
}

// gzipOver is the size from which a bundle is compressed: GitHub refuses big files in its contents
// API (HTTP 422, "too large to be processed"), and the text of SavedVariables shrinks a lot. Small
// bundles stay plain JSON, which can be read by eye.
const gzipOver = 1 << 20

func gzipped(data []byte) ([]byte, error) {
	var out bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// gunzipped undoes gzipped, and refuses what would be more than MaxBundle.
func gunzipped(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("the settings file in the sync target is not readable")
	}
	plain, err := io.ReadAll(io.LimitReader(zr, MaxBundle+1))
	if err != nil {
		return nil, errors.New("the settings file in the sync target is not readable")
	}
	return plain, nil
}

// decodeBundle reads a bundle, checking every name and size.
func decodeBundle(data []byte) (map[string]file, error) {
	if len(data) > MaxBundle {
		return nil, errors.New("the settings file in the sync target is too large")
	}
	if len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b {
		plain, err := gunzipped(data)
		if err != nil {
			return nil, err
		}
		if len(plain) > MaxBundle {
			return nil, errors.New("the settings file in the sync target is too large")
		}
		data = plain
	}
	var doc struct {
		Format int                 `json:"format"`
		Files  map[string]wireFile `json:"files"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, errors.New("the settings file in the sync target is not JSON")
	}
	if doc.Format != 1 || doc.Files == nil {
		return nil, errors.New("the settings file in the sync target is not a ghwow settings bundle")
	}
	out := make(map[string]file, len(doc.Files))
	for p, w := range doc.Files {
		if !ValidPath(p) {
			return nil, fmt.Errorf("the settings file in the sync target has a bad file name %q", p)
		}
		f, err := fromWire(w)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out[p] = f
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
