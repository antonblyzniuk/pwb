package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// App is what every handler needs.
type App struct {
	Cfg *Config
	DB  *pgxpool.Pool
	// SignIn finds out who is asking and sets r.User; nobody is fine, wrong credentials are not.
	SignIn func(r *Request) error
	routes []*Route
	Limiter
}

// User is somebody with an account.
type User struct {
	ID          int64
	Email       string
	FirstName   string
	LastName    string
	Plan        string
	Password    string // the hash
	Picture     *string
	IsStaff     bool
	IsSuperuser bool
	Active      bool // an inactive user can only use an API key
	LastLogin   *time.Time
	DateJoined  time.Time
}

// Request is one API call.
type Request struct {
	*http.Request
	App     *App
	User    *User // nil: nobody signed in
	ByKey   bool  // signed in with an API key, not with a token
	w       http.ResponseWriter
	params  []string
	uploads []*Upload
	parts   int // how many a form may have, when not maxParts
}

func (r *Request) Ctx() context.Context { return r.Context() }

// Param is the n-th variable part of the address.
func (r *Request) Param(n int) string { return r.params[n] }

// ID is a number in the address; one that no row can have is 0.
func (r *Request) ID(n int) int64 {
	id, err := strconv.ParseInt(r.params[n], 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// Handler answers a request, or returns an error that becomes the answer.
type Handler func(r *Request) error

// Route is one address of the API.
type Route struct {
	Path                          string // {name}: anything but "/" and "."; {name:slug}; {name:int}
	Get, Post, Put, Patch, Delete Handler
	Open                          bool   // for everybody
	OpenReads                     bool   // GET is for everybody
	StaffWrites                   bool   // anything but reading is for staff
	Limit                         *Limit // instead of the general limits
	NoCredentials                 bool   // doesn't look who is asking
	NoHead                        bool
	parts                         []string
	allow                         string
}

const apiPrefix = "/api/v1/"

// Handle adds an address below /api/v1/.
func (a *App) Handle(route Route) {
	route.parts = strings.Split(route.Path, "/")
	var allow []string
	for _, m := range []struct {
		name string
		h    Handler
	}{{"GET", route.Get}, {"POST", route.Post}, {"PUT", route.Put}, {"PATCH", route.Patch}, {"DELETE", route.Delete}} {
		if m.h != nil {
			allow = append(allow, m.name)
		}
	}
	if route.Get != nil && !route.NoHead {
		allow = append(allow, "HEAD")
	}
	route.allow = strings.Join(append(allow, "OPTIONS"), ", ")
	a.routes = append(a.routes, &route)
}

func (route *Route) match(parts []string) ([]string, bool) {
	if len(parts) != len(route.parts) {
		return nil, false
	}
	for i, want := range route.parts {
		if want != parts[i] && (want == "" || want[0] != '{') {
			return nil, false
		}
	}
	var params []string
	for i, want := range route.parts {
		if want == "" || want[0] != '{' {
			continue
		}
		value := parts[i]
		switch {
		case value == "":
			return nil, false
		case strings.HasSuffix(want, ":slug}"):
			if !IsSlug(value) {
				return nil, false
			}
		case strings.HasSuffix(want, ":int}"):
			if strings.Trim(value, "0123456789") != "" {
				return nil, false
			}
		case strings.Contains(value, "."):
			return nil, false
		}
		params = append(params, value)
	}
	return params, true
}

func (a *App) find(path string) (*Route, []string) {
	rest, ok := strings.CutPrefix(path, apiPrefix)
	if !ok {
		return nil, nil
	}
	parts := strings.Split(rest, "/")
	for _, route := range a.routes {
		if params, ok := route.match(parts); ok {
			return route, params
		}
	}
	return nil, nil
}

// ServeAPI answers everything below /api/.
func (a *App) ServeAPI(w http.ResponseWriter, req *http.Request) {
	route, params := a.find(req.URL.Path)
	if route == nil {
		if route, _ = a.find(req.URL.Path + "/"); route != nil {
			AddSlash(w, req)
			return
		}
		NotFoundPage(w)
		return
	}
	h := w.Header()
	h["Vary"] = append([]string{"Accept"}, h["Vary"]...)
	h.Set("Allow", route.allow)
	h.Set("X-Frame-Options", "DENY")
	r := &Request{Request: req, App: a, w: w, params: params}
	defer func() {
		for _, u := range r.uploads {
			u.discard()
		}
		if p := recover(); p != nil {
			if p == http.ErrAbortHandler {
				panic(p)
			}
			slog.Error("panic", "path", req.URL.Path, "error", p, "stack", string(debug.Stack()))
			serverErrorPage(w)
		}
	}()
	if err := a.serve(r, route); err != nil {
		r.fail(err)
	}
}

func (a *App) serve(r *Request, route *Route) error {
	if !acceptsJSON(r.Header.Get("Accept")) {
		return &Error{Status: http.StatusNotAcceptable, Body: Detail("Could not satisfy the request Accept header.")}
	}
	if !route.NoCredentials {
		if err := a.SignIn(r); err != nil {
			return err
		}
	}
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
	switch {
	case route.Open || reads && (route.OpenReads || route.StaffWrites):
	case r.User == nil:
		return ErrNotSignedIn
	case route.StaffWrites && !r.User.IsStaff:
		return ErrForbidden
	}
	if err := a.limit(r, route.Limit); err != nil {
		return err
	}
	var handler Handler
	switch r.Method {
	case http.MethodGet:
		handler = route.Get
	case http.MethodHead:
		if !route.NoHead {
			handler = route.Get
		}
	case http.MethodPost:
		handler = route.Post
	case http.MethodPut:
		handler = route.Put
	case http.MethodPatch:
		handler = route.Patch
	case http.MethodDelete:
		handler = route.Delete
	case http.MethodOptions:
		return r.JSON(http.StatusOK, Object{})
	}
	if handler == nil {
		return &Error{Status: http.StatusMethodNotAllowed, Body: Detail(`Method "` + r.Method + `" not allowed.`)}
	}
	return handler(r)
}

// acceptsJSON: browsers ask for HTML and get JSON too.
func acceptsJSON(accept string) bool {
	if accept == "" {
		return true
	}
	for part := range strings.SplitSeq(accept, ",") {
		kind, _, _ := strings.Cut(part, ";")
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "*/*", "application/*", "application/json", "text/html", "text/*":
			return true
		}
	}
	return false
}

// --- errors --------------------------------------------------------------------------------------------

// Error is an expected failure and its answer.
type Error struct {
	Status int
	Body   any
	Header map[string]string
}

func (e *Error) Error() string { return http.StatusText(e.Status) }

// Detail is the usual body of an error: {"detail": "…"}.
func Detail(text string) Object { return Object{{"detail", text}} }

func badRequest(text string) *Error { return &Error{Status: http.StatusBadRequest, Body: Detail(text)} }

// Invalid is a 400 with a body like {"field": ["message"]}.
func Invalid(body any) *Error { return &Error{Status: http.StatusBadRequest, Body: body} }

// NotFound is the 404 for a row: "No Photo matches the given query.".
func NotFound(what string) *Error {
	return &Error{Status: http.StatusNotFound, Body: Detail("No " + what + " matches the given query.")}
}

// Unauthorized is a 401 that says how to sign in.
func Unauthorized(body any) *Error {
	return &Error{Status: http.StatusUnauthorized, Body: body, Header: map[string]string{"WWW-Authenticate": `Bearer realm="api"`}}
}

var (
	ErrNotSignedIn = Unauthorized(Detail("Authentication credentials were not provided."))
	ErrForbidden   = &Error{Status: http.StatusForbidden, Body: Detail("You do not have permission to perform this action.")}
)

func (r *Request) fail(err error) {
	var e *Error
	if errors.As(err, &e) {
		for name, value := range e.Header {
			r.w.Header().Set(name, value)
		}
		_ = r.JSON(e.Status, e.Body)
		return
	}
	if r.Context().Err() != nil {
		return // the client went away
	}
	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err.Error())
	r.w.Header().Del("Allow")
	serverErrorPage(r.w)
}

func page(w http.ResponseWriter, status int, html string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Length", strconv.Itoa(len(html)))
	w.WriteHeader(status)
	_, _ = io.WriteString(w, html)
}

func errorPage(title, text string) string {
	return "\n<!doctype html>\n<html lang=\"en\">\n<head>\n  <title>" + title + "</title>\n</head>\n<body>\n  <h1>" + title + "</h1><p>" + text + "</p>\n</body>\n</html>\n"
}

// NotFoundPage is the answer for an address that doesn't exist.
func NotFoundPage(w http.ResponseWriter) {
	page(w, http.StatusNotFound, errorPage("Not Found", "The requested resource was not found on this server."))
}

func serverErrorPage(w http.ResponseWriter) {
	page(w, http.StatusInternalServerError, errorPage("Server Error (500)", ""))
}

// AddSlash sends the client to the same address with "/" at the end.
func AddSlash(w http.ResponseWriter, req *http.Request) {
	to := req.URL.EscapedPath() + "/"
	if req.URL.RawQuery != "" {
		to += "?" + req.URL.RawQuery
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Location", to)
	h.Set("Content-Length", "0")
	w.WriteHeader(http.StatusMovedPermanently)
}

// --- around every request ---------------------------------------------------------------------------------

// Common adds what every answer has, and answers browsers that ask before calling from another website.
func (a *App) Common(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h := w.Header()
		h["Vary"] = []string{"origin"}
		if req.Header.Get("Origin") != "" {
			h.Set("Access-Control-Allow-Origin", "*")
		}
		if req.Method == http.MethodOptions && req.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Headers", "accept, authorization, content-type, user-agent, x-csrftoken, x-requested-with")
			h.Set("Access-Control-Allow-Methods", "DELETE, GET, OPTIONS, PATCH, POST, PUT")
			h.Set("Access-Control-Max-Age", "86400")
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Content-Length", "0")
			w.WriteHeader(http.StatusOK)
			return
		}
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if !a.Cfg.hostAllowed(req.Host) {
			page(w, http.StatusBadRequest, errorPage("Bad Request (400)", ""))
			return
		}
		next.ServeHTTP(w, req)
	})
}

// --- answers -----------------------------------------------------------------------------------------------

func (r *Request) OK(v any) error { return r.JSON(http.StatusOK, v) }

func (r *Request) NoContent() error {
	r.w.WriteHeader(http.StatusNoContent)
	return nil
}

func (r *Request) Out() http.ResponseWriter { return r.w }

var (
	buffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}
	zippers = sync.Pool{New: func() any {
		z, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return z
	}}
)

const zipFrom = 1024 // a smaller answer fits in one packet anyway

func encode(b *bytes.Buffer, v any) error {
	encoder := json.NewEncoder(b)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return err
	}
	b.Truncate(b.Len() - 1) // Encode ends with a new line
	return nil
}

func (r *Request) JSON(status int, v any) error {
	b := buffers.Get().(*bytes.Buffer)
	b.Reset()
	defer func() {
		if b.Cap() < 256<<10 {
			buffers.Put(b)
		}
	}()
	if err := encode(b, v); err != nil {
		return err
	}
	r.w.Header().Set("Content-Type", "application/json")
	Write(r.w, r.Request, status, b.Bytes())
	return nil
}

// Write sends a body, compressed when that is worth it.
func Write(w http.ResponseWriter, req *http.Request, status int, body []byte) {
	h := w.Header()
	if len(body) >= zipFrom {
		h.Add("Vary", "Accept-Encoding")
	}
	if len(body) < zipFrom || !AcceptsEncoding(req, "gzip") {
		h.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(status)
		_, _ = w.Write(body)
		return
	}
	h.Set("Content-Encoding", "gzip")
	w.WriteHeader(status)
	z := zippers.Get().(*gzip.Writer)
	z.Reset(w)
	_, _ = z.Write(body)
	_ = z.Close()
	z.Reset(io.Discard)
	zippers.Put(z)
}

// AcceptsEncoding: does the client take answers in this encoding?
func AcceptsEncoding(req *http.Request, encoding string) bool {
	for part := range strings.SplitSeq(req.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if name == encoding {
			q, isQ := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
			return !isQ || strings.Trim(q, "0.") != ""
		}
	}
	return false
}

func (o Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := encode(&b, p.Key); err != nil {
			return nil, err
		}
		b.WriteByte(':')
		if err := encode(&b, p.Value); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (d *Dict) MarshalJSON() ([]byte, error) {
	o := make(Object, len(d.Keys))
	for i, k := range d.Keys {
		o[i] = Pair{k, d.Values[k]}
	}
	return o.MarshalJSON()
}

// Time is a moment as the API writes it: 2026-12-24T12:07:51.434802Z.
type Time time.Time

func (t Time) MarshalJSON() ([]byte, error) {
	layout := `"2006-01-02T15:04:05.000000Z"`
	u := time.Time(t).UTC()
	if u.Nanosecond()/1000 == 0 {
		layout = `"2006-01-02T15:04:05Z"`
	}
	return []byte(u.Format(layout)), nil
}

// --- who is asking, and how often ------------------------------------------------------------------------------

// Limit is how many calls an hour are allowed without signing in.
type Limit struct {
	Name    string
	PerHour int
}

// The general limits. The first version counted in each of its 3 processes separately, so its 300
// and 1000 an hour were up to three times as many; nobody who works today is to be stopped.
const (
	perHourNobody = 900
	perHourUser   = 3000
)

func (a *App) limit(r *Request, only *Limit) error {
	if only == nil {
		only = &Limit{"anon", perHourNobody}
		if r.User != nil {
			return a.Count("user", strconv.FormatInt(r.User.ID, 10), perHourUser)
		}
	}
	if r.User != nil || only.PerHour == 0 {
		return nil
	}
	return a.Count(only.Name, a.Caller(r.Request), only.PerHour)
}

// Count notes one call and answers 429 when it is one too many in an hour.
func (a *App) Count(name, who string, perHour int) error {
	wait, ok := a.Allow(name+" "+who, perHour)
	if ok {
		return nil
	}
	seconds := int(math.Ceil(wait.Seconds()))
	text := "Request was throttled. Expected available in " + strconv.Itoa(seconds) + " second"
	if seconds != 1 {
		text += "s"
	}
	return &Error{Status: http.StatusTooManyRequests, Body: Detail(text + "."), Header: map[string]string{"Retry-After": strconv.Itoa(seconds)}}
}

// Limiter counts calls of the last hour in memory: one process serves everything.
type Limiter struct {
	mu    sync.Mutex
	calls map[string][]int64 // milliseconds
	swept int64
}

const hour = int64(time.Hour / time.Millisecond)

func (l *Limiter) Allow(key string, limit int) (wait time.Duration, ok bool) {
	now := time.Now().UnixMilli()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.calls == nil {
		l.calls = map[string][]int64{}
	}
	if now-l.swept > hour/6 {
		for k, times := range l.calls {
			if now-times[len(times)-1] >= hour {
				delete(l.calls, k)
			}
		}
		l.swept = now
	}
	times := l.calls[key]
	old := 0
	for old < len(times) && now-times[old] >= hour {
		old++
	}
	if old > 0 {
		times = append(times[:0], times[old:]...)
	}
	if len(times) >= limit {
		l.calls[key] = times
		return time.Duration(hour-(now-times[0])) * time.Millisecond, false
	}
	l.calls[key] = append(times, now)
	return 0, true
}

// cloudflare are the networks that Cloudflare's servers call from (https://www.cloudflare.com/ips/).
var cloudflare = networks("173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18 " +
	"190.93.240.0/20 188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13 104.24.0.0/14 172.64.0.0/13 131.0.72.0/22 " +
	"2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32")

func networks(list string) (out []netip.Prefix) {
	for text := range strings.FieldsSeq(list) {
		out = append(out, netip.MustParsePrefix(text))
	}
	return out
}

func within(ip netip.Addr, list []netip.Prefix) bool {
	for _, n := range list {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func remoteIP(req *http.Request) string {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		return req.RemoteAddr
	}
	return host
}

// behindCloudflare is the visitor's address when the call came through Cloudflare, else "".
// Railway's own proxy sets X-Real-IP to whoever called it, so nobody can pretend to be Cloudflare.
func behindCloudflare(req *http.Request) string {
	proxy, err := netip.ParseAddr(strings.TrimSpace(req.Header.Get("X-Real-IP")))
	if err != nil || !within(proxy.Unmap(), cloudflare) {
		return ""
	}
	return strings.TrimSpace(req.Header.Get("CF-Connecting-IP"))
}

var carrierGrade = netip.MustParsePrefix("100.64.0.0/10") // Railway's internal network

// Caller is whom the limits count: an address that the caller can't choose.
func (a *App) Caller(req *http.Request) string {
	remote := remoteIP(req)
	who := remote
	from, err := netip.ParseAddr(remote)
	if a.Cfg.TrustProxy || err == nil && (from.IsPrivate() || from.IsLoopback() || from.IsLinkLocalUnicast() || carrierGrade.Contains(from.Unmap())) {
		if ip := behindCloudflare(req); ip != "" {
			who = ip
		} else if ip := strings.TrimSpace(req.Header.Get("X-Real-IP")); ip != "" {
			who = ip
		}
	}
	if ip, err := netip.ParseAddr(who); err == nil && ip.Is6() && !ip.Is4In6() {
		if home, err := ip.Prefix(64); err == nil { // one household or server has all of these
			return home.String()
		}
	}
	return who
}

// VisitorIP is the address that statistics tell visitors apart by.
func (a *App) VisitorIP(req *http.Request) string {
	if a.Cfg.TrustProxy {
		if ip := behindCloudflare(req); ip != "" {
			return ip
		}
		if forwarded := req.Header.Get("X-Forwarded-For"); forwarded != "" {
			first, _, _ := strings.Cut(forwarded, ",")
			return strings.TrimSpace(first)
		}
	}
	return remoteIP(req)
}

// IsNotFound: the error says that something doesn't exist.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}
