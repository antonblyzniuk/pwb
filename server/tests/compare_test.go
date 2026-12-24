package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCompare sends the same random requests to the Django version and to this one and compares the
// answers. It needs a running Django version:
//
//	PWB_OLD_URL=http://localhost:18000 PWB_OLD_DB=postgres://… [PWB_SEED=1] go test -run TestCompare ./tests
func TestCompare(t *testing.T) {
	oldURL, oldDB := os.Getenv("PWB_OLD_URL"), os.Getenv("PWB_OLD_DB")
	if oldURL == "" || os.Getenv("PWB_TEST_URL") != "" {
		t.Skip("set PWB_OLD_URL and PWB_OLD_DB")
	}
	seed, _ := strconv.ParseUint(os.Getenv("PWB_SEED"), 10, 64)
	rnd := rand.New(rand.NewPCG(seed, 1))
	theOld, err := pgxpool.New(context.Background(), oldDB)
	if err != nil {
		t.Fatal(err)
	}
	a := start(t) // this one
	b := *a
	b.db, b.base = theOld, oldURL
	b.sql(`TRUNCATE ` + strings.Join(tables, ", ") + ` RESTART IDENTITY CASCADE`)
	b.sql(`INSERT INTO user_user SELECT * FROM jsonb_populate_recordset(NULL::user_user, $1::jsonb)`, allRows(a, "user_user"))
	b.sql(`SELECT setval('user_user_id_seq', 4)`)
	a.fix, b.fix = nil, nil

	g := generator{rnd}
	masks := []*regexp.Regexp{regexp.MustCompile(`"id":\d+`), regexp.MustCompile(`eyJ[\w.-]+`), regexp.MustCompile(`http://(localhost|127\.0\.0\.1):\d+`)}
	clean := func(text string) string {
		for _, m := range masks {
			text = m.ReplaceAllString(text, "…")
		}
		return text
	}
	different := 0
	both := func(who person, method, path string, body any, headers ...header) (string, int) {
		x, y := a.send(who, method, path, body, headers...), b.send(who, method, path, body, headers...)
		if y.Status == 500 { // where the old one breaks, the new one must not
			if x.Status >= 500 {
				t.Errorf("both 500: %s %s %v", method, path, body)
			}
			if x.Status == 204 {
				a.sql(`DELETE FROM pwb_pwbunitview WHERE id = (SELECT max(id) FROM pwb_pwbunitview)`)
			}
			return x.Body, x.Status
		}
		if x.Status != y.Status || clean(x.Body) != clean(y.Body) {
			different++
			if different < 12 {
				t.Errorf("%s %s %s\n  old %d %s\n  new %d %s", method, path, clipped(body), y.Status, around(clean(y.Body), clean(x.Body)), x.Status, around(clean(x.Body), clean(y.Body)))
			}
		}
		return x.Body, x.Status
	}
	for i := range 420 {
		name := fmt.Sprintf("u%d", i%7)
		body := g.object(unitShape(name))
		switch {
		case i < 7:
			body = fmt.Sprintf(`{"unit_name": "%s", "first_name": "A", "last_name": "B", "headline": "H", "email": "a@b.com"}`, name)
			both(a.admin, "POST", units, body)
		case i%3 == 0:
			both(a.admin, "POST", units, g.object(unitShape(fmt.Sprintf("n%d", i))))
		case i%3 == 1:
			both(a.admin, "PATCH", units+name+"/", body)
			both(a.nobody, "GET", units+name+"/", nil)
		default:
			both(a.admin, "PUT", units+name+"/", body)
		}
	}
	for range 300 {
		both(a.nobody, "POST", units+"u1/track-engagement/", g.object(engagementShape))
		both(a.nobody, "POST", units+"u1/track/", g.broken(g.object(shape{"referrer": g.address})), header{"Referer", ascii(fmt.Sprint(g.address()))})
		both(a.nobody, "POST", api+"user/register/", g.object(shape{"email": func() any { return fmt.Sprintf("%v", g.email()) }, "password": g.word, "first_name": g.text, "last_name": g.text}))
		both(a.nobody, "POST", api+"token/", g.broken(g.object(shape{"email": g.any, "password": g.any})))
	}
	const views = `SELECT string_agg(source || ip_hash || device_type || referrer, E'\n' ORDER BY id) FROM pwb_pwbunitview`
	const engagements = `SELECT string_agg((to_jsonb(t) - 'id' - 'timestamp' - 'ip_hash')::text, E'\n' ORDER BY id) FROM pwb_pwbunitengagement t`
	for _, query := range []string{strings.Replace(views, "ip_hash || ", "", 1), engagements} {
		var x, y string
		a.scan(&x, query)
		b.scan(&y, query)
		if x != y {
			xs, ys := strings.Split(x, "\n"), strings.Split(y, "\n")
			t.Errorf("the databases differ: old %d rows, new %d: %s", len(ys), len(xs), query)
			for i, shown := 0, 0; i < min(len(xs), len(ys)) && shown < 8; i++ {
				if xs[i] != ys[i] {
					shown++
					t.Errorf("row %d\n  old %q\n  new %q", i, ys[i], xs[i])
				}
			}
		}
	}
	t.Logf("%d answers differ", different)
}

// around shows the text where it starts to differ from the other one.
func around(text, other string) string {
	i := 0
	for i < min(len(text), len(other)) && text[i] == other[i] {
		i++
	}
	return fmt.Sprintf("%q", text[max(0, i-60):min(len(text), i+80)])
}

func ascii(text string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, text)
}

func clipped(body any) string {
	if r, ok := body.(raw); ok {
		return clip(r.data)
	}
	return clip(fmt.Sprint(body))
}

func allRows(s *S, table string) (out string) {
	s.scan(&out, `SELECT jsonb_agg(t)::text FROM `+table+` t`)
	return
}

// generator makes values that are often right and often not.
type generator struct{ *rand.Rand }

type shape map[string]func() any

func pick[T any](g generator, list ...T) T { return list[g.IntN(len(list))] }

func (g generator) any() any {
	return pick[any](g, nil, true, false, 0, 1, -1, 1.5, 3.0, 1e30, 40000, "", " ", "x", "Go", "ü", "\u2028", "a\x00b", json.RawMessage(`"\ud800"`), json.RawMessage(`1e999`), []any{}, []any{1, "a", nil}, map[string]any{}, map[string]any{"a": "it's"}, "2020-01-01", "7", "true")
}

func (g generator) maybe(good func() any) func() any {
	return func() any {
		if g.IntN(12) == 0 {
			return g.any()
		}
		return good()
	}
}

func (g generator) text() any {
	return pick[any](g, "text", " spaced ", "a<b>&c", "日本語 😀", strings.Repeat("x", pick(g, 32, 33, 63, 64, 100, 101, 120, 121, 150, 151)), strings.Repeat("ü", pick(g, 63, 64, 150, 151)), 5, 2.50, nil, "")
}

func (g generator) order() any { return pick[any](g, 0, 1, 2, 3, "4", " 5 ", 32767, 32768, -1, 2.0) }

func (g generator) date() any {
	return pick[any](g, "2020-01-01", "2021-06-30", "2019-1-2", "20200305", "2020-W10-2", "2020-W10", "0001-01-01", "9999-12-31", "2020-02-30", "31.12.2020", nil, "", "2020-01-01T00:00", 2020)
}

func (g generator) level() any {
	return pick[any](g, "Beginner", "Expert", "Native", "A1 Beginner", "", nil, "expert")
}

var letters = []string{"a", "b", "Z", "0", "9", ".", "..", "-", "_", ":", "/", "//", "@", "?", "#", "[", "]", "%", " ", "ü", "ß", "。", "localhost", "example", ".com", ".c", "xn--", "1.2.3.4", "::1", "http://", "https://", "ftp://", "www.", "user:pw@", ":80", ":999999", "\"", "'", "\\", "+", "ſ", "\u00a0", "\n", "😀"}

func (g generator) random() string {
	var b strings.Builder
	for range g.IntN(6) + 1 {
		b.WriteString(pick(g, letters...))
	}
	return b.String()
}

func (g generator) address() any {
	switch g.IntN(4) {
	case 0:
		return pick(g, "http://", "https://", "ftp://", "HTTP://") + pick(g, "", "u@", "u:p@", "u:@", ":p@", "a@b@") + pick(g, "example.com", "a.bc", "localhost", "LOCALHOST", "1.2.3.4", "1.2.3", "256.1.1.1", "[::1]", "[::ffff:1.2.3.4]", "[1]", "a-.bc", "x.xn--p1ai", "x.xn--", "ü.de", "a.b.c.de.", "a.1a", strings.Repeat("a", 64)+".de") + pick(g, "", ":80", ":", ":123456", ":x") + pick(g, "", "/", "/a b", "?q", "#f", "/ü")
	case 1:
		return "https://example.com/" + strings.Repeat("x", pick(g, 1, 179, 180, 181))
	}
	return pick(g, "http://", "https://", "", "") + g.random()
}

func (g generator) email() any {
	if g.IntN(3) == 0 {
		return g.random() + "@" + g.random()
	}
	return pick(g, "a", "a.b", ".a", "a..b", "\"a b\"", "\"a\\\"b\"", "a+b", "ü", "a@b", strings.Repeat("x", 250)) + "@" + pick(g, "example.com", "a.b", "a.bc", "localhost", "[1.2.3.4]", "[::1]", "[x]", "a.b-", "xn--80ak6aa92e.com", "a_b.com", "ü.com", "a.com.")
}

func (g generator) word() any {
	return pick[any](g, "password", "12345678", "StrongPass1!", "Password1", "qwertyuiop", "aaaaaaa", " trustno1 ", "example1", "²³²³²³²³", "٣٤٥٦٧٨٩٠", "long enough", g.random(), "", nil, 123456789)
}

func (g generator) list(one shape) func() any {
	return func() any {
		if g.IntN(15) == 0 {
			return g.any()
		}
		out := []any{}
		for range g.IntN(4) {
			if g.IntN(15) == 0 {
				out = append(out, g.any())
				continue
			}
			out = append(out, g.values(one))
		}
		return out
	}
}

func (g generator) values(s shape) any {
	out := map[string]any{}
	names := make([]string, 0, len(s))
	for name := range s {
		names = append(names, name)
	}
	sort.Strings(names) // the same seed gives the same requests
	for _, name := range names {
		if g.IntN(12) > 0 {
			out[name] = g.maybe(s[name])()
		}
	}
	if g.IntN(10) == 0 {
		out["unknown"] = 1
	}
	return out
}

func (g generator) object(s any) any {
	if f, ok := s.(func(g generator) shape); ok {
		s = f(g)
	}
	data, err := json.Marshal(g.values(s.(shape)))
	if err != nil {
		panic(err)
	}
	return string(data)
}

// broken damages some of the texts.
func (g generator) broken(body any) any {
	text := body.(string)
	if g.IntN(3) > 0 || text == "" {
		return body
	}
	at := g.IntN(len(text))
	bad := pick(g, "", ",", "}", "{", "\"", "\\", "\\u12", "\\ud83d", "NaN", "\t", "\x01", "01", "-", "\xff", "\xc3", "\xe2\x82", "nul", "1e5", " ")
	return text[:at] + bad + text[at+pick(g, 0, 1):]
}

func unitShape(name string) func(g generator) shape {
	return func(g generator) shape {
		good := func(v any) func() any { return func() any { return v } }
		mostly := func(v any, f func() any) func() any {
			return func() any {
				if g.IntN(3) > 0 {
					return v
				}
				return f()
			}
		}
		links := shape{"name": mostly("n", g.text), "url": mostly("https://a.bc", g.address)}
		return shape{
			"unit_name": mostly(name, func() any { return g.random() }), "first_name": mostly("A", g.text), "last_name": good("B"), "headline": mostly("H", g.text), "email": mostly("a@b.com", g.email),
			"phone": g.text, "location": g.text, "about": g.text, "template": func() any { return pick[any](g, "classic", "modern", "minimal", "minimal", "x") },
			"skills":           g.list(shape{"name": mostly("n", g.text), "category": g.text, "level": g.level, "order": g.order}),
			"links":            g.list(links),
			"languages":        g.list(shape{"name": mostly("n", g.text), "level": mostly("Native", g.level)}),
			"experience_units": g.list(shape{"title": mostly("n", g.text), "organization": g.text, "from_date": mostly("2018-01-01", g.date), "to_date": g.date, "order": g.order}),
			"education_units":  g.list(shape{"institution": mostly("n", g.text), "degree": g.text, "from_date": mostly("2018-01-01", g.date), "to_date": g.date, "order": g.order}),
			"portfolio_items":  g.list(shape{"id": func() any { return pick[any](g, 1, 2, 3, 4, 5, 6, 7, 8, 0, "3") }, "title": mostly("n", g.text), "date": g.date, "order": g.order, "links": g.list(links)}),
			"certifications":   g.list(shape{"name": good("n"), "issuing_organization": mostly("n", g.text), "issue_date": g.date, "expiry_date": g.date, "credential_url": g.address, "order": g.order}),
			"awards":           g.list(shape{"title": mostly("n", g.text), "issuer": g.text, "date": g.date}),
			"custom_sections":  g.list(shape{"title": mostly("n", g.text), "order": g.order, "items": g.list(shape{"title": good("i"), "subtitle": g.text, "from_date": g.date, "to_date": g.date, "url": g.address, "order": g.order})}),
		}
	}
}

func engagementShape(g generator) shape {
	number := func(max int) func() any {
		return func() any { return pick[any](g, 0, 1, max, max+1, -1, "7", 3.0, 2.5, nil, "") }
	}
	flag := func() any { return pick[any](g, true, false, 1, 0, "true", "Yes", "off", "maybe", 2, 1.0) }
	texts := func() any {
		out := []any{}
		for range g.IntN(pick(g, 3, 3, 3, 23)) {
			out = append(out, g.maybe(func() any { return pick[any](g, "GitHub", " a ", 5, strings.Repeat("x", 50)) })())
		}
		return out
	}
	return shape{"session_id": func() any { return pick[any](g, "s1", "s2", "s3", "", " s4 ") }, "referrer": g.address, "page_url": g.text, "time_on_page": number(86400), "scroll_depth": number(100),
		"screen_width": number(10000), "viewport_height": number(10000), "language": func() any { return pick[any](g, "en-US", "de", "") }, "timezone": g.text,
		"color_scheme": func() any { return pick[any](g, "dark", "light", "", "unknown", "x") }, "connection_type": func() any { return pick[any](g, "4g", "slow-2g", "", "5g") },
		"pdf_downloaded": flag, "email_clicked": flag, "links_clicked": texts, "sections_viewed": texts}
}
