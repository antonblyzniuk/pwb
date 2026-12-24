// Package tests is black box: it talks HTTP to a server and looks at its database.
//
// Most tests are recordings: a scenario sends requests and writes down every answer, every upload
// that reached the (fake) Cloudinary and what the database holds afterwards. The files in
// testdata/golden were recorded from the Django version, so "same transcript" means "same API".
//
//	go test ./tests                                        against this program, in this process
//	PWB_TEST_URL=http://… PWB_TEST_DB=postgres://… go test ./tests           against another server
//	… go test ./tests -record                              write the golden files anew
package tests

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	secretKey = "test-secret-key-not-real-0123456789-abcdefghijklmnop"
	adminCode = "test-admin-code"
	password  = "StrongPass1!"
)

var record = flag.Bool("record", false, "write the golden files instead of comparing with them")

// tables of the application, children first.
var tables = []string{
	"pwb_award", "pwb_certification", "pwb_customsectionitem", "pwb_customsection", "pwb_educationunit", "pwb_experienceunit",
	"pwb_language", "pwb_link", "pwb_photo", "pwb_portfolioitemlink", "pwb_portfolioitem", "pwb_pwbunitengagement",
	"pwb_pwbunitview", "pwb_skill", "pwb_pwbunit", "team_link", "team_teammate_project_roles", "team_teammate", "team_projectrole",
	"user_apicredential", "user_passwordresetcode", "user_user_groups", "user_user_user_permissions", "user_user",
}

// person is who sends a request.
type person struct {
	ID          int
	Email       string
	Token       string
	Key, Secret string
}

type S struct {
	t      testing.TB
	base   string
	db     *pgxpool.Pool
	cloud  *cloud
	out    strings.Builder
	ip     string // "" = another address for every request, so rate limits stay out of the way
	agent  string
	fix    func(body string) string // for answers whose order means nothing
	client *http.Client

	owner, other, admin, inactive, nobody person
}

var (
	poolOnce sync.Once
	pool     *pgxpool.Pool
	poolErr  error
	clouds   sync.Once
	theCloud *cloud
)

func database(t testing.TB) *pgxpool.Pool {
	poolOnce.Do(func() {
		address := os.Getenv("PWB_TEST_DB")
		if address == "" {
			address, poolErr = ownDatabase()
			if poolErr == nil {
				poolErr = migrateOwn()
			}
			if poolErr != nil {
				return
			}
		}
		pool, poolErr = pgxpool.New(context.Background(), address)
	})
	if poolErr != nil {
		t.Fatal(poolErr)
	}
	return pool
}

// start empties the database and puts the standard people in it.
func start(t testing.TB) *S {
	t.Helper()
	clouds.Do(func() { theCloud = newCloud() })
	theCloud.reset()
	s := &S{t: t, db: database(t), cloud: theCloud, agent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/120.0 Safari/537.36"}
	s.client = &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	s.sql(`TRUNCATE ` + strings.Join(tables, ", ") + ` RESTART IDENTITY CASCADE`)
	s.base = os.Getenv("PWB_TEST_URL")
	if s.base == "" {
		s.base = ownServer(t)
	}
	hash := djangoHash(password, "saltsaltsaltsaltsaltsa", 1200000)
	add := func(email, first, last, plan string, staff, active bool) person {
		var id int
		s.scan(&id, `INSERT INTO user_user (password, is_superuser, email, first_name, last_name, is_active, is_staff, date_joined, plan)
			VALUES ($1, $2, $3, $4, $5, $6, $2, '2026-01-02 03:04:05.678901+00', $7) RETURNING id`, hash, staff, email, first, last, active, plan)
		return person{ID: id, Email: email, Token: jwt("access", id, time.Hour)}
	}
	s.owner = add("owner@example.com", "Olivia", "Owner", "pro_plus", false, true)
	s.other = add("other@example.com", "Bob", "Other", "free", false, true)
	s.admin = add("admin@example.com", "Ada", "Admin", "owner", true, true)
	s.inactive = add("inactive@example.com", "Ina", "Active", "free", false, false)
	return s
}

func djangoHash(plain, salt string, rounds int) string {
	key, err := pbkdf2.Key(sha256.New, plain, []byte(salt), rounds, 32)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s", rounds, salt, base64.StdEncoding.EncodeToString(key))
}

func jwt(kind string, user any, life time.Duration) string {
	now := time.Now().Unix()
	return sign(map[string]any{"token_type": kind, "exp": now + int64(life.Seconds()), "iat": now, "jti": "00000000000000000000000000000001", "user_id": fmt.Sprint(user)}, secretKey, "HS256")
}

func sign(claims map[string]any, key, alg string) string {
	encode := base64.RawURLEncoding.EncodeToString
	body, _ := json.Marshal(claims)
	unsigned := encode([]byte(`{"alg":"`+alg+`","typ":"JWT"}`)) + "." + encode(body)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(unsigned))
	return unsigned + "." + encode(mac.Sum(nil))
}

func (s *S) sql(query string, args ...any) {
	s.t.Helper()
	if _, err := s.db.Exec(context.Background(), query, args...); err != nil {
		s.t.Fatalf("%s: %v", query, err)
	}
}

func (s *S) scan(into any, query string, args ...any) {
	s.t.Helper()
	if err := s.db.QueryRow(context.Background(), query, args...).Scan(into); err != nil {
		s.t.Fatalf("%s: %v", query, err)
	}
}

func (s *S) count(query string, args ...any) (n int) {
	s.t.Helper()
	s.scan(&n, query, args...)
	return
}

// --- requests ------------------------------------------------------------------------------------

type answer struct {
	Status int
	Header http.Header
	Body   string
}

func (a answer) get(path string) any {
	var v any
	_ = json.Unmarshal([]byte(a.Body), &v)
	for _, key := range strings.Split(path, ".") {
		switch in := v.(type) {
		case map[string]any:
			v = in[key]
		case []any:
			var i int
			_, _ = fmt.Sscan(key, &i)
			if i >= len(in) {
				return nil
			}
			v = in[i]
		default:
			return nil
		}
	}
	return v
}

type header [2]string

// form is a multipart body; file is one of its parts.
type form []any
type field struct{ name, value string }
type file struct{ name, filename, kind, data string }

type raw struct{ kind, data string }

func (s *S) send(who person, method, path string, body any, headers ...header) answer {
	s.t.Helper()
	var reader io.Reader
	kind := ""
	switch b := body.(type) {
	case nil:
	case string:
		reader, kind = strings.NewReader(b), "application/json"
	case raw:
		reader, kind = strings.NewReader(b.data), b.kind
	case form:
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.SetBoundary("boundaryboundaryboundary")
		for _, part := range b {
			switch p := part.(type) {
			case field:
				_ = w.WriteField(p.name, p.value)
			case file:
				h := textproto.MIMEHeader{"Content-Disposition": {fmt.Sprintf(`form-data; name="%s"; filename="%s"`, p.name, p.filename)}}
				if p.kind != "" {
					h.Set("Content-Type", p.kind)
				}
				out, _ := w.CreatePart(h)
				_, _ = io.WriteString(out, p.data)
			}
		}
		_ = w.Close()
		reader, kind = &buf, w.FormDataContentType()
	default:
		data, err := json.Marshal(b)
		if err != nil {
			s.t.Fatal(err)
		}
		reader, kind = bytes.NewReader(data), "application/json"
	}
	req, err := http.NewRequest(method, s.base+path, reader)
	if err != nil {
		s.t.Fatal(err)
	}
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	ip := s.ip
	if ip == "" {
		ip = fmt.Sprintf("%d.%d.%d.%d", 11+rand.IntN(80), rand.IntN(256), rand.IntN(256), 1+rand.IntN(250))
	}
	req.Header.Set("X-Forwarded-For", ip)
	req.Header.Set("X-Real-IP", ip)
	req.Header.Set("User-Agent", s.agent)
	if who.Token != "" {
		req.Header.Set("Authorization", "Bearer "+who.Token)
	}
	if who.Key != "" {
		req.Header.Set("X-Api-Key", who.Key)
	}
	if who.Secret != "" {
		req.Header.Set("X-Api-Secret", who.Secret)
	}
	for _, h := range headers {
		if h[1] == "" {
			req.Header.Del(h[0])
		} else {
			req.Header.Set(h[0], h[1])
		}
	}
	res, err := s.client.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	return answer{res.StatusCode, res.Header, string(data)}
}

// shown are the response headers that a recording keeps.
var shown = []string{"Content-Type", "Allow", "Location", "WWW-Authenticate", "Vary", "Access-Control-Allow-Origin", "Access-Control-Allow-Headers",
	"Access-Control-Allow-Methods", "Access-Control-Max-Age", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy", "Cross-Origin-Opener-Policy", "Cache-Control"}

// do sends a request and writes the answer into the recording.
func (s *S) do(who person, method, path string, body any, headers ...header) answer {
	s.t.Helper()
	a := s.send(who, method, path, body, headers...)
	name := map[string]string{"": "nobody", s.owner.Token: "owner", s.other.Token: "other", s.admin.Token: "admin", s.inactive.Token: "inactive"}[who.Token]
	if name == "" {
		name = "a token"
	}
	if who.Key != "" || who.Secret != "" {
		name += " with a key"
	}
	fmt.Fprintf(&s.out, ">>> %s %s as %s\n", method, path, name)
	for _, h := range headers {
		fmt.Fprintf(&s.out, "    %s: %s\n", h[0], h[1])
	}
	switch b := body.(type) {
	case nil:
	case string:
		fmt.Fprintf(&s.out, "    %s\n", clip(b))
	case raw:
		fmt.Fprintf(&s.out, "    (%s) %s\n", b.kind, clip(fmt.Sprintf("%q", b.data)))
	case form:
		for _, part := range b {
			switch p := part.(type) {
			case field:
				fmt.Fprintf(&s.out, "    %s=%s\n", p.name, p.value)
			case file:
				fmt.Fprintf(&s.out, "    %s=@%s (%s, %d bytes)\n", p.name, p.filename, p.kind, len(p.data))
			}
		}
	default:
		data, _ := json.Marshal(b)
		fmt.Fprintf(&s.out, "    %s\n", clip(string(data)))
	}
	fmt.Fprintf(&s.out, "<<< %d\n", a.Status)
	for _, h := range shown {
		values := a.Header.Values(h)
		if h == "Vary" { // the Django version didn't compress
			values = strings.Split(strings.Join(values, ", "), ", ")
			values = slices.DeleteFunc(values, func(v string) bool { return v == "Accept-Encoding" || v == "" })
		}
		if h == "Allow" && len(values) > 0 { // Django's order changes with every start of a process
			values = strings.Split(values[0], ", ")
			sort.Strings(values)
		}
		if len(values) > 0 {
			fmt.Fprintf(&s.out, "    %s: %s\n", h, strings.Join(values, ", "))
		}
	}
	text := a.Body
	if s.fix != nil {
		text = s.fix(text)
	}
	if strings.HasPrefix(a.Header.Get("Content-Type"), "application/json") && len(text) > 200 {
		text = pretty(text)
	}
	if text != "" {
		fmt.Fprintf(&s.out, "%s\n", text)
	}
	s.out.WriteString("\n")
	for _, u := range s.cloud.take() {
		fmt.Fprintf(&s.out, "    cloudinary got %s\n\n", u)
	}
	return a
}

func (s *S) note(format string, args ...any) { fmt.Fprintf(&s.out, "=== "+format+"\n\n", args...) }

func clip(text string) string {
	if len(text) > 400 {
		return fmt.Sprintf("%s… (%d bytes)", text[:400], len(text))
	}
	return text
}

// pretty puts every value on its own line without changing order, escapes or numbers.
func pretty(text string) string {
	var out bytes.Buffer
	if json.Indent(&out, []byte(text), "", " ") != nil {
		return text
	}
	return out.String()
}

// dump writes what the tables hold.
func (s *S) dump(names ...string) {
	s.t.Helper()
	for _, name := range names {
		rows, err := s.db.Query(context.Background(), `SELECT to_jsonb(t)::text FROM `+name+` t ORDER BY id`)
		list, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			s.t.Fatal(err)
		}
		fmt.Fprintf(&s.out, "+++ %s\n", name)
		for _, row := range list {
			fmt.Fprintf(&s.out, "    %s\n", row)
		}
		s.out.WriteString("\n")
	}
}

// --- what differs from run to run ------------------------------------------------------------------

type rule struct {
	what *regexp.Regexp
	with string
}

var rules = []rule{
	{regexp.MustCompile(`eyJ[\w-]+\.[\w-]+\.[\w-]+`), "<jwt>"},
	{regexp.MustCompile(`pbkdf2_sha256\$(\d+)\$[A-Za-z0-9]{22}\$[A-Za-z0-9+/=]{44}`), "<hash of $1 rounds>"},
	{regexp.MustCompile(`"(key|secret)":( ?)"[0-9a-f]{40}"`), `"$1":$2"<40 hex digits>"`},
	{regexp.MustCompile(`20\d\d-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{1,6}(Z|\+00:00)`), "<time$1>"},
	{regexp.MustCompile(`http://(localhost|127\.0\.0\.1):\d+/`), "http://<server>/"},
	{regexp.MustCompile(`Expected available in \d+ seconds?`), "Expected available in <n> seconds"},
	// Approved change: education rows keep their ids (and images) now, so the numbers differ.
	{regexp.MustCompile(`("id": ?)\d+(, "degree"|,\s+"institution")`), "$1<education id>$2"},
}

// golden compares the recording with the one of the Django version.
func (s *S) golden() {
	s.t.Helper()
	got := s.out.String()
	for _, r := range rules {
		if strings.Contains(got, "2026-01-02T03:04:05.678901") {
			got = strings.ReplaceAll(got, "2026-01-02T03:04:05.678901", "<the seeded time>")
		}
		got = r.what.ReplaceAllString(got, r.with)
	}
	path := filepath.Join("testdata", "golden", strings.ReplaceAll(s.t.Name(), "/", "_")+".txt")
	if *record {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			s.t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	if want := string(data); got != want {
		s.t.Errorf("differs from %s:\n%s", path, difference(want, got))
	}
}

// difference shows the first few blocks that are not the same.
func difference(want, got string) string {
	a, b := strings.Split(want, "\n\n"), strings.Split(got, "\n\n")
	var out strings.Builder
	shownBlocks := 0
	for i := 0; i < max(len(a), len(b)) && shownBlocks < 6; i++ {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x == y {
			continue
		}
		shownBlocks++
		xs, ys := strings.Split(x, "\n"), strings.Split(y, "\n")
		fmt.Fprintf(&out, "--- block %d: %s\n", i, xs[0])
		n := 0
		for j := 0; j < max(len(xs), len(ys)) && n < 6; j++ {
			var p, q string
			if j < len(xs) {
				p = xs[j]
			}
			if j < len(ys) {
				q = ys[j]
			}
			if p != q {
				fmt.Fprintf(&out, "  want %s\n  got  %s\n", clip(p), clip(q))
				n++
			}
		}
	}
	return out.String()
}

// --- Cloudinary ------------------------------------------------------------------------------------

type cloud struct {
	sync.Mutex
	uploads []string
	n       int
	fail    bool
	port    int
}

// newCloud answers uploads like Cloudinary does. The Django version runs in a container and needs a
// known address: PWB_TEST_CLOUD=:18999.
func newCloud() *cloud {
	c := &cloud{}
	address := os.Getenv("PWB_TEST_CLOUD")
	if address == "" {
		address = "127.0.0.1:0"
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		panic(err)
	}
	c.port = listener.Addr().(*net.TCPAddr).Port
	go func() { _ = http.Serve(listener, c) }()
	return c
}

func (c *cloud) reset() { c.Lock(); defer c.Unlock(); c.uploads, c.n, c.fail = nil, 0, false }

func (c *cloud) take() []string {
	c.Lock()
	defer c.Unlock()
	list := c.uploads
	c.uploads = nil
	return list
}

func (c *cloud) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, params, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	reader := multipart.NewReader(req.Body, params["boundary"])
	values := map[string]string{}
	about, sum := "", ""
	for {
		part, err := reader.NextRawPart()
		if err != nil {
			break
		}
		data, _ := io.ReadAll(part)
		if part.FormName() == "file" {
			hash := sha256.Sum256(data)
			sum = hex.EncodeToString(hash[:4])
			about = fmt.Sprintf("%q %d bytes %s", part.FileName(), len(data), sum)
			continue
		}
		values[part.FormName()] = string(data)
	}
	var signed []string
	for name, value := range values {
		if value != "" && !slices.Contains([]string{"file", "cloud_name", "resource_type", "api_key", "signature"}, name) {
			signed = append(signed, name+"="+value)
		}
	}
	sort.Strings(signed)
	hash := sha1.Sum([]byte(strings.Join(signed, "&") + "cloudsecret"))
	signature := "bad signature"
	if values["signature"] == hex.EncodeToString(hash[:]) {
		signature = "signed"
	}
	age := "a wrong timestamp"
	var stamp int64
	if _, err := fmt.Sscan(values["timestamp"], &stamp); err == nil && time.Since(time.Unix(stamp, 0)).Abs() < time.Minute {
		age = "now"
	}
	c.Lock()
	defer c.Unlock()
	if c.fail {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"Invalid image file"}}`)
		return
	}
	c.n++
	c.uploads = append(c.uploads, fmt.Sprintf("%s folder=%s transformation=%s type=%s api_key=%s timestamp=%s, %s; file %s",
		req.URL.Path, values["folder"], values["transformation"], values["type"], values["api_key"], age, signature, about))
	kind, format, name := "image", "jpg", fmt.Sprintf("%s/file%d", values["folder"], c.n)
	if strings.Contains(req.URL.Path, "/raw/") {
		kind, format, name = "raw", "", name+".pdf"
	}
	result := map[string]any{"public_id": name, "version": 1700000000 + c.n, "signature": "0", "resource_type": kind, "type": "upload",
		"url": "http://res.cloudinary.com/democloud/x", "secure_url": "https://res.cloudinary.com/democloud/x", "bytes": 1}
	if format != "" {
		result["format"] = format
	}
	_ = json.NewEncoder(w).Encode(result)
}
