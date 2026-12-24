package tests

import (
	"regexp"
	"strings"
	"testing"
)

// show asks for a page of the website. It isn't shown at the API's own address, which in these tests
// is 127.0.0.1.
func (s *S) show(path string) answer {
	s.t.Helper()
	site := *s
	site.base = strings.Replace(s.base, "127.0.0.1", "localhost", 1)
	return site.send(s.nobody, "GET", path, nil)
}

// The public CV page is rendered here, so nothing that a user writes may become HTML or a script.
func TestCVPageIsSafe(t *testing.T) {
	s := mine(t)
	const evil = `</script></title><img src=x onerror=alert(1)>'"\`
	for i, template := range []string{"classic", "modern", "minimal"} {
		name, id := "evil-"+template, 100+i
		s.sql(`INSERT INTO pwb_pwbunit (id, unit_name, first_name, last_name, headline, email, phone, location, about, owner_id, template) VALUES ($1, $2, $3::text, $3::text, $3::text, $3::text, 'x', $3::text, $3::text, 1, $4)`, id, name, evil, template)
		s.sql(`INSERT INTO pwb_link (name, url, pwb_unit_id) VALUES ($1, 'https://example.com/"onclick="alert(1)', $2), ($1, 'javascript:alert(1)', $2)`, evil, id)
		s.sql(`INSERT INTO pwb_customsection (id, title, "order", pwb_unit_id) VALUES ($1, $2, 0, $1)`, id, evil)
		s.sql(`INSERT INTO pwb_customsectionitem (title, url, "order", section_id) VALUES ($1, 'JavaScript:alert(1)', 0, $2)`, evil, id)
		page := s.show("/cv/" + name)
		s.want(page, 200, `<div id="root">`)
		if n := strings.Count(page.Body, "<script>"); n != 2 { // the theme's and the page's
			t.Errorf("%s: %d scripts", template, n)
		}
		for _, bad := range []string{"<img src=x", `"onclick=`, "javascript:", "JavaScript:"} {
			if at := strings.Index(page.Body, bad); at >= 0 {
				t.Errorf("%s: %q in the page: %s", template, bad, clip(page.Body[at:]))
			}
		}
	}
	if n := s.count(`SELECT count(*) FROM pwb_pwbunitview`); n != 0 {
		t.Error("showing the page counted as a view: only its script may do that")
	}
}

func TestCVPage(t *testing.T) {
	s := mine(t)
	s.want(s.send(s.owner, "POST", units, full), 201)
	for _, path := range []string{"/cv/john-doe", "/cv/john-doe/", "/CV/john%2Ddoe"} {
		s.want(s.show(path), 200, "<title>John Doe — Software Engineer", `<body data-unit="john-doe">`, `href="mailto:john@example.com"`, `href="tel:+1234567890"`)
	}
	s.want(s.send(s.nobody, "GET", "/cv/john-doe", nil), 404) // the API's address
	page := s.show("/cv/john-doe")
	for name, want := range map[string]string{"Cache-Control": "no-cache, no-transform", "X-Frame-Options": "SAMEORIGIN", "Content-Type": "text/html; charset=utf-8", "X-Content-Type-Options": "nosniff"} {
		if got := page.Header.Get(name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	for _, path := range []string{"/cv/nobody", "/cv/%00", "/cv/%FF"} {
		s.want(s.show(path), 200, "Profile not found.")
	}
}

// The website: finished pages for three addresses, one shell for the others, files that never change.
func TestWebsite(t *testing.T) {
	s := start(t)
	if program == nil {
		t.Skip("the first version's website is another program")
	}
	shell := s.show("/dashboard")
	s.want(shell, 200, `<div id="root"></div>`, `window._env_ = { API_BASE_URL: "`+s.base+`" }`)
	for path, want := range map[string]string{"/": `data-page="/"`, "/login": `data-page="/login"`, "/register": `data-page="/register"`} {
		page := s.show(path)
		s.want(page, 200, want, `window._env_ = { API_BASE_URL: "`+s.base+`" }`)
		if strings.Contains(page.Body, `<div id="root"></div>`) {
			t.Error(path, "isn't finished")
		}
	}
	for _, path := range []string{"/nothing/here", "/dashboard/pwbunits/x/edit", "/docs", "/admin/"} {
		if s.show(path).Body != shell.Body {
			t.Error(path, "isn't the shell")
		}
	}
	for name, want := range map[string]string{"Cache-Control": "no-cache", "X-Frame-Options": "SAMEORIGIN", "X-Content-Type-Options": "nosniff"} {
		if got := shell.Header.Get(name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	files := regexp.MustCompile(`/assets/[\w.-]+\.(?:js|css|woff2)`).FindAllString(shell.Body, -1)
	if len(files) < 3 {
		t.Fatal("the shell names only", files)
	}
	for _, path := range files {
		if a := s.show(path); a.Status != 200 || !strings.Contains(a.Header.Get("Cache-Control"), "immutable") {
			t.Error(path, a.Status, a.Header.Get("Cache-Control"))
		}
	}
	s.want(s.show("/assets/gone.js"), 404)
	s.want(s.send(s.nobody, "GET", "/login", nil), 404) // the API's address
}
