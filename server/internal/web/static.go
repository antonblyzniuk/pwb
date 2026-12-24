package web

import (
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pwb/internal/core"
)

// The built website (web/dist) lives inside the program. The build compresses every text file as far
// as it goes and drops the plain copy, so nothing is compressed while someone waits.
//
//go:embed all:dist
var dist embed.FS

type file struct {
	kind      string // content type
	plain     string // path in dist; "" when only compressed copies exist
	br, gz    string
	etag      string
	immutable bool
}

var hashed = regexp.MustCompile(`^/assets/.+-[\w-]{8,}\.\w+$`)

var kinds = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".woff2": "font/woff2",
}

// site is every file of the website by its address.
func site() map[string]*file {
	files := map[string]*file{}
	err := fs.WalkDir(dist, "dist", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || strings.HasPrefix(name, "dist/cv/") {
			return nil
		}
		address := strings.TrimPrefix(name, "dist")
		encoding := path.Ext(name)
		if encoding == ".br" || encoding == ".gz" {
			address = strings.TrimSuffix(address, encoding)
		}
		f := files[address]
		if f == nil {
			f = &file{kind: kinds[path.Ext(address)], immutable: hashed.MatchString(address)}
			if f.kind == "" {
				f.kind = "application/octet-stream"
			}
			files[address] = f
		}
		switch encoding {
		case ".br":
			f.br = name
		case ".gz":
			f.gz = name
		default:
			f.plain = name
		}
		if f.etag == "" {
			data, err := dist.ReadFile(name)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			f.etag = base64.RawURLEncoding.EncodeToString(sum[:12])
		}
		return nil
	})
	if err != nil {
		slog.Error("website not readable", "error", err.Error())
	}
	return files
}

func (f *file) serve(w http.ResponseWriter, req *http.Request) {
	h := siteHeaders(w)
	h.Set("Content-Type", f.kind)
	if f.immutable {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache") // always pick up a new deploy
	}
	name, encoding := f.plain, ""
	if f.br != "" || f.gz != "" {
		h.Set("Vary", "Accept-Encoding")
		switch {
		case f.br != "" && core.AcceptsEncoding(req, "br"):
			name, encoding = f.br, "br"
		case f.gz != "" && core.AcceptsEncoding(req, "gzip"):
			name, encoding = f.gz, "gzip"
		}
	}
	h.Set("ETag", `"`+f.etag+encoding+`"`)
	if name == "" { // an old client that takes no compression at all
		f.unpack(w, req)
		return
	}
	opened, err := dist.Open(name)
	if err != nil {
		http.Error(w, "not readable", http.StatusInternalServerError)
		return
	}
	defer opened.Close()
	if encoding != "" {
		h.Set("Content-Encoding", encoding)
		if info, err := opened.Stat(); err == nil {
			h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		}
		req.Header.Del("Range")
	}
	http.ServeContent(w, req, "", time.Time{}, opened.(io.ReadSeeker))
}

func (f *file) unpack(w http.ResponseWriter, req *http.Request) {
	packed, err := dist.Open(f.gz)
	if err == nil {
		defer packed.Close()
		var plain *gzip.Reader
		if plain, err = gzip.NewReader(packed); err == nil {
			if req.Method != http.MethodHead {
				_, _ = io.Copy(w, plain)
			}
			return
		}
	}
	http.Error(w, "not readable", http.StatusInternalServerError)
}
