// Package web decides what an address shows: the API, its documentation, the script for other
// websites, a public CV or the website.
package web

import (
	"net/http"
	"path"
	"strings"

	"pwb/internal/admin"
	"pwb/internal/core"
)

type server struct {
	app   *core.App
	admin http.Handler
	files map[string]*file
	pages map[string]string // the website's HTML by its address, compressed

	cvHead, cvScript string
	cvStyle          map[string]string
}

func New(a *core.App) http.Handler {
	s := &server{app: a, admin: admin.New(a), files: site(), pages: pages(a.Cfg.APIBaseURL)}
	s.prepareCV()
	return s
}

func (s *server) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	switch address := req.URL.Path; {
	case s.document(w, req):
	case strings.HasPrefix(address, "/api/"):
		s.app.ServeAPI(w, req)
	case (address == "/admin" || strings.HasPrefix(address, "/admin/")) && s.app.Cfg.ServesAPI(req.Host):
		if address == "/admin" {
			core.AddSlash(w, req)
			return
		}
		s.admin.ServeHTTP(w, req)
	case s.app.Cfg.APIOnly(req.Host) || strings.HasPrefix(address, "/static/"):
		core.NotFoundPage(w)
	case req.Method != http.MethodGet && req.Method != http.MethodHead:
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	case s.cv(w, req):
	default:
		s.website(w, req)
	}
}

// website sends a file, or the page that shows what belongs to the address.
func (s *server) website(w http.ResponseWriter, req *http.Request) {
	if f := s.files[req.URL.Path]; f != nil {
		f.serve(w, req)
		return
	}
	if kinds[path.Ext(req.URL.Path)] != "" { // a file that isn't there
		core.NotFoundPage(w)
		return
	}
	html, finished := s.pages[req.URL.Path]
	if !finished {
		html = s.pages["shell"]
	}
	h := siteHeaders(w)
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache") // always pick up a new deploy
	packed(w, req, html)
}
