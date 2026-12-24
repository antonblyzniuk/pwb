// Package admin is the staff's view of the data at /admin/: lists with search and filters, forms,
// and a history of who changed what.
//
// models.go says what there is; the other files are the same for every model. Accounts, permissions
// and the history are Django's tables, so the first version of the program can still use them.
package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"pwb/internal/accounts"
	"pwb/internal/core"
)

const (
	cookieName  = "admin_session"
	sessionLife = 14 * 24 * time.Hour
	mostParts   = 20000 // of a form: a long CV has thousands of fields
)

type site struct {
	app    *core.App
	origin *http.CrossOriginProtection
}

// request is one page view by a signed-in member of the staff (or the login page: no user).
type request struct {
	*http.Request
	w     http.ResponseWriter
	site  *site
	app   *core.App
	form  *core.Form // of a POST
	texts map[string][]string
	user  *core.User
	may   map[string]bool // "pwb.change_skill"; a superuser may do everything
	key   string          // of the session
}

// New is the handler of /admin/.
func New(app *core.App) http.Handler {
	// Forms are only taken from our own pages: browsers say where a request comes from.
	return &site{app: app, origin: http.NewCrossOriginProtection()}
}

var (
	errNotFound  = errors.New("not found")
	errForbidden = errors.New("forbidden")
)

func (s *site) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r := &request{Request: req, w: w, site: s, app: s.app}
	h := w.Header()
	h.Del("Access-Control-Allow-Origin")
	h.Set("Cache-Control", "no-store")
	h.Set("Vary", "Cookie")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src https://res.cloudinary.com; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	defer func() {
		if p := recover(); p != nil {
			slog.Error("panic", "path", req.URL.Path, "error", p, "stack", string(debug.Stack()))
			r.message(http.StatusInternalServerError, "Server error", "Something went wrong.")
		}
	}()
	err := error(errForbidden)
	if s.origin.Check(req) == nil {
		err = r.route()
	}
	var known *core.Error
	switch {
	case err == nil:
	case err == errNotFound:
		r.message(http.StatusNotFound, "Page not found", "There is nothing at this address, or it was deleted.")
	case err == errForbidden:
		r.message(http.StatusForbidden, "Not allowed", "You don’t have permission to do this.")
	case errors.As(err, &known):
		r.message(known.Status, "This didn’t work", "The form was too large or didn’t arrive completely.")
	default:
		slog.Error("request failed", "method", r.Method, "path", req.URL.Path, "error", err.Error())
		r.message(http.StatusInternalServerError, "Server error", "Something went wrong.")
	}
}

//go:embed style.css
var style string

//go:embed admin.js
var script string

func (r *request) route() error {
	path := strings.TrimPrefix(r.URL.Path, "/admin/")
	switch path {
	case "style.css":
		return r.file(style, "text/css; charset=utf-8")
	case "admin.js":
		return r.file(script, "text/javascript; charset=utf-8")
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		return errNotFound
	}
	if err := r.identify(); err != nil {
		return err
	}
	if r.user == nil && path != "login/" {
		return r.redirect("/admin/login/?next=" + url.QueryEscape(r.URL.RequestURI()))
	}
	if r.Method == http.MethodPost {
		parts := mostParts
		if r.user == nil { // nobody knows yet who this is
			r.Body, parts = http.MaxBytesReader(r.w, r.Body, 64<<10), 10
		}
		form, done, err := core.ReadForm(r.Request, parts)
		defer done()
		if err != nil {
			return err
		}
		r.form, r.texts = form, form.Strings()
	}
	switch path {
	case "login/":
		return r.login()
	case "":
		return r.index()
	case "logout/":
		return r.logout()
	case "password_change/":
		return r.passwordPage(r.user.ID, true)
	}

	// /admin/<app>/<model>/, .../add/, .../<id>/change/ and so on.
	if !strings.HasSuffix(path, "/") {
		return r.redirect("/admin/" + strings.TrimLeft(path, "/") + "/")
	}
	parts := strings.Split(strings.TrimSuffix(path, "/"), "/")
	if len(parts) < 2 {
		return errNotFound
	}
	m := find(parts[0] + "." + parts[1])
	if m == nil {
		return errNotFound
	}
	if !r.can("view", m) && !(len(parts) == 3 && parts[2] == "add" && r.can("add", m)) {
		return errForbidden
	}
	switch rest := parts[2:]; {
	case len(rest) == 0 && r.Method == http.MethodPost:
		return r.deleteSelected(m)
	case len(rest) == 0:
		return r.list(m)
	case len(rest) == 1 && rest[0] == "add":
		return r.change(m, 0)
	case len(rest) <= 2:
		id, err := strconv.ParseInt(rest[0], 10, 64)
		if err != nil || id < 1 {
			return errNotFound
		}
		if len(rest) == 1 {
			return r.redirect(m.page(id))
		}
		switch rest[1] {
		case "change":
			return r.change(m, id)
		case "delete":
			return r.delete(m, []int64{id}, m.url()+rest[0]+"/delete/")
		case "history":
			return r.history(m, id)
		case "password":
			if m == users && r.can("change", m) {
				return r.passwordPage(id, false)
			}
		}
	}
	return errNotFound
}

func (m *model) page(id int64) string {
	return m.url() + strconv.FormatInt(id, 10) + "/change/"
}

func (r *request) file(text, kind string) error {
	sum := sha256.Sum256([]byte(text))
	h := r.w.Header()
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
	http.ServeContent(r.w, r.Request, "", time.Time{}, strings.NewReader(text))
	return nil
}

func (r *request) redirect(to string) error {
	http.Redirect(r.w, r.Request, to, http.StatusFound)
	return nil
}

// post is a value of the form that was sent.
func (r *request) post(name string) string {
	if r.form == nil {
		return ""
	}
	return r.form.Get(name)
}

// --- Who is it ------------------------------------------------------------------------------------------

func (r *request) can(action string, m *model) bool {
	return r.user.IsSuperuser || r.may[m.app+"."+action+"_"+m.name] || action == "view" && r.may[m.app+".change_"+m.name]
}

type session struct {
	User     int64  `json:"user"`
	Password string `json:"password"`
}

// fingerprint ties a session to the password: a new password ends every other session.
func (r *request) fingerprint(user *core.User) string {
	mac := hmac.New(sha256.New, []byte(r.app.Cfg.SecretKey))
	mac.Write([]byte("admin.session:" + user.Password))
	return hex.EncodeToString(mac.Sum(nil))
}

func sessionKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:20])
}

func (r *request) identify() error {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	var data string
	r.key = sessionKey(cookie.Value)
	err = r.app.DB.QueryRow(r.Context(), `SELECT session_data FROM django_session WHERE session_key = $1 AND expire_date > now()`, r.key).Scan(&data)
	var known session
	if core.NoRows(err) || err == nil && json.Unmarshal([]byte(data), &known) != nil {
		return nil
	}
	if err != nil {
		return err
	}
	user, err := accounts.ByID(r.Context(), r.app.DB, known.User)
	if err != nil || user == nil || !user.Active || !user.IsStaff || !hmac.Equal([]byte(known.Password), []byte(r.fingerprint(user))) {
		return err
	}
	r.user = user
	if user.IsSuperuser {
		return nil
	}
	rows, err := r.app.DB.Query(r.Context(), `
		SELECT c.app_label || '.' || p.codename FROM auth_permission p JOIN django_content_type c ON c.id = p.content_type_id
		WHERE p.id IN (SELECT permission_id FROM user_user_user_permissions WHERE user_id = $1)
			OR p.id IN (SELECT g.permission_id FROM auth_group_permissions g JOIN user_user_groups u ON u.group_id = g.group_id WHERE u.user_id = $1)`, user.ID)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	r.may = map[string]bool{}
	for _, name := range names {
		r.may[name] = true
	}
	return err
}

// start signs the user in: a random token in a cookie, its hash in the database.
func (r *request) start(user *core.User) error {
	token := rand.Text()
	data, _ := json.Marshal(session{User: user.ID, Password: r.fingerprint(user)})
	b := &pgx.Batch{}
	b.Queue(`DELETE FROM django_session WHERE expire_date < now() OR session_key = $1`, r.key)
	b.Queue(`INSERT INTO django_session (session_key, session_data, expire_date) VALUES ($1, $2, $3)`, sessionKey(token), string(data), time.Now().Add(sessionLife))
	r.cookie(cookieName, token, int(sessionLife.Seconds()))
	return r.app.DB.SendBatch(r.Context(), b).Close()
}

func (r *request) cookie(name, value string, age int) {
	http.SetCookie(r.w, &http.Cookie{Name: name, Value: value, Path: "/admin/", MaxAge: age, HttpOnly: true,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
}

// inside keeps a redirect on our own pages.
func inside(next string) string {
	if u, err := url.Parse(next); err != nil || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(next, "/admin/") || strings.Contains(next, "\\") {
		return "/admin/"
	}
	return next
}

func (r *request) login() error {
	next := r.URL.Query().Get("next")
	if r.form != nil {
		next = r.post("next")
	}
	next = inside(next)
	if r.user != nil {
		return r.redirect(next)
	}
	problem, email := "", ""
	if r.form != nil {
		email = strings.TrimSpace(r.post("username"))
		if r.app.Count("admin", r.app.Caller(r.Request), 20) != nil {
			problem = "Too many attempts. Please try again later."
		} else {
			user, err := accounts.Find(r.Context(), r.app.DB, core.Printable(email), r.post("password"))
			if err != nil {
				return err
			}
			if user != nil && user.IsStaff {
				if _, err := r.app.DB.Exec(r.Context(), `UPDATE user_user SET last_login = now() WHERE id = $1`, user.ID); err != nil {
					return err
				}
				if err := r.start(user); err != nil {
					return err
				}
				return r.redirect(next)
			}
			problem = "Please enter the correct email and password for a staff account. Note that both fields may be case-sensitive."
		}
	}
	r.page(http.StatusOK, "Log in", h(`<form class="card login" method="post"><h1>PWB administration</h1>%s<input type="hidden" name="next" value="%s">
<label>Email<input name="username" type="email" autocomplete="username" autocapitalize="none" maxlength="254" required autofocus value="%s"></label>
<label>Password<input name="password" type="password" autocomplete="current-password" required></label>
<button class="primary">Log in</button></form>`, errorBox(problem), next, email))
	return nil
}

func (r *request) logout() error {
	if r.form == nil {
		return r.redirect("/admin/")
	}
	if _, err := r.app.DB.Exec(r.Context(), `DELETE FROM django_session WHERE session_key = $1`, r.key); err != nil {
		return err
	}
	r.cookie(cookieName, "", -1)
	r.user = nil
	r.page(http.StatusOK, "Logged out", h(`<div class="card login"><h1>Logged out</h1><a class="button primary" href="/admin/">Log in again</a></div>`))
	return nil
}
