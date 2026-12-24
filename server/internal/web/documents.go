package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"strings"

	"pwb/internal/core"
)

// The API's description and its pages are the files that the first version produced.

//go:embed files/schema.yaml.gz
var schemaYAML string

//go:embed files/schema.json.gz
var schemaJSON string

//go:embed files/swagger.html.gz
var swagger string

//go:embed files/redoc.html.gz
var redoc string

// The script that other websites embed.
//
//go:embed files/pwb-tracker.js.gz
var tracker string

// document answers the addresses of these files. False: it is another address.
func (s *server) document(w http.ResponseWriter, req *http.Request) bool {
	h := w.Header()
	switch strings.TrimSuffix(req.URL.Path, "/") {
	case "/api/v1/schema", "/api/v1/swagger", "/api/v1/redoc":
		if !strings.HasSuffix(req.URL.Path, "/") {
			core.AddSlash(w, req)
			return true
		}
	case "/static/pwb-tracker.js":
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cache-Control", "max-age=60, public")
		h.Set("Content-Type", `text/javascript; charset="utf-8"`)
		packed(w, req, tracker)
		return true
	default:
		return false
	}
	h.Set("Allow", "GET, HEAD, OPTIONS")
	h.Set("X-Frame-Options", "DENY")
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		h.Set("Content-Type", "application/json")
		core.Write(w, req, http.StatusMethodNotAllowed, []byte(`{"detail":"Method \"`+req.Method+`\" not allowed."}`))
		return true
	}
	switch req.URL.Path {
	case "/api/v1/swagger/":
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cross-Origin-Opener-Policy", "unsafe-none")
		packed(w, req, swagger)
	case "/api/v1/redoc/":
		h.Set("Content-Type", "text/html; charset=utf-8")
		packed(w, req, redoc)
	default:
		h.Add("Vary", "Accept")
		schema(w, req)
	}
	return true
}

// schema comes as YAML, or as JSON for whoever asks for that.
func schema(w http.ResponseWriter, req *http.Request) {
	h := w.Header()
	const name = `inline; filename="PWB(Personal Website Builder) API.`
	accept := req.Header.Get("Accept")
	for _, kind := range []string{"application/vnd.oai.openapi+json", "application/json"} {
		if strings.Contains(accept, kind) {
			h.Set("Content-Type", kind)
			h.Set("Content-Disposition", name+`json"`)
			packed(w, req, schemaJSON)
			return
		}
	}
	kind := "application/vnd.oai.openapi"
	if strings.Contains(accept, "application/yaml") {
		kind = "application/yaml"
	}
	h.Set("Content-Type", kind+"; charset=utf-8")
	h.Set("Content-Disposition", name+`yaml"`)
	packed(w, req, schemaYAML)
}

// packed sends a file that is compressed already.
func packed(w http.ResponseWriter, req *http.Request, data string) {
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	sum := sha256.Sum256([]byte(data))
	zipped := core.AcceptsEncoding(req, "gzip")
	etag := `"` + hex.EncodeToString(sum[:8]) + map[bool]string{true: `-gz"`, false: `"`}[zipped]
	h.Set("ETag", etag)
	if strings.Contains(req.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if zipped {
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = io.WriteString(w, data)
		return
	}
	var plain bytes.Buffer
	z, err := gzip.NewReader(strings.NewReader(data))
	if err == nil {
		_, err = io.Copy(&plain, z)
	}
	if err != nil {
		http.Error(w, "not readable", http.StatusInternalServerError)
		return
	}
	h.Set("Content-Length", strconv.Itoa(plain.Len()))
	_, _ = plain.WriteTo(w)
}
