package web

import (
	"bytes"
	"cmp"
	"embed"
	"fmt"
	"html"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"pwb/internal/core"
	"pwb/internal/units"
)

// The public CV page comes complete: the data, the styles its template uses, and a small script for
// what is left (web/src/cv.ts). Nothing else has to be asked for, except the font and pictures.

//go:embed cv/*.html
var cvFiles embed.FS

// The templates are written with line breaks, which would be visible as spaces between some
// elements. So a line break and the indentation after it don't count, as in JSX.
var lineBreak = regexp.MustCompile(`\n\s*`)

var cvPages = func() *template.Template {
	all := template.New("").Funcs(template.FuncMap{
		"icon": icon, "linkIcon": linkIcon, "date": monthYear, "first": firstLetter, "link": link, "section": sectionName,
		// Two texts next to each other stay two, as they always were: letters aren't moved closer together across them.
		"cut": func() template.HTML { return "<!-- -->" },
		"photo": func(address string, size int) string {
			return sized(address, fmt.Sprintf("c_lfill,g_center,h_%d,w_%d", size, size))
		},
		"logo": func(address string, size int) string {
			return sized(address, fmt.Sprintf("c_limit,h_%d,w_%d", size, size))
		},
		"card": func(address string) string { return sized(address, "c_limit,w_1200") },
	})
	for _, name := range []string{"classic", "modern", "minimal"} {
		text, err := cvFiles.ReadFile("cv/" + name + ".html")
		if err != nil {
			panic(err)
		}
		template.Must(all.New(name).Parse(lineBreak.ReplaceAllString(string(text), "")))
	}
	return all
}()

// page is what the templates show: the CV, and what they work out from it.
type page struct {
	*units.Unit
	Photo      string
	Initials   string
	Place      string
	Since      int // the year of the first job
	Years      int
	Categories []category
	Nav        []section
	FirstLinks []units.Link
}

type category struct {
	Name, Color string
	Skills      []units.Skill
}

type section struct{ ID, Label string }

var categoryColors = []string{
	"bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300",
	"bg-violet-100 text-violet-700 dark:bg-violet-900/40 dark:text-violet-300",
	"bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300",
	"bg-orange-100 text-orange-700 dark:bg-orange-900/40 dark:text-orange-300",
	"bg-pink-100 text-pink-700 dark:bg-pink-900/40 dark:text-pink-300",
	"bg-cyan-100 text-cyan-700 dark:bg-cyan-900/40 dark:text-cyan-300",
}

func newPage(u *units.Unit, now time.Time) *page {
	p := &page{Unit: u, Place: "Available for work", Initials: firstLetter(u.FirstName) + firstLetter(u.LastName), FirstLinks: u.Links[:min(2, len(u.Links))]}
	if u.Location != nil {
		p.Place = *u.Location
	}
	if len(u.Photos) > 0 {
		photo := u.Photos[0]
		if i := slices.IndexFunc(u.Photos, func(p units.Photo) bool { return p.IsMain }); i >= 0 {
			photo = u.Photos[i]
		}
		if photo.Image != nil {
			p.Photo = *photo.Image
		}
	}
	for _, e := range u.Experience {
		if year, err := strconv.Atoi(strings.Split(e.From, "-")[0]); err == nil && (p.Since == 0 || year < p.Since) {
			p.Since = year
		}
	}
	if p.Since > 0 {
		p.Years = now.Year() - p.Since
	}
	p.Categories = categories(u.Skills)
	p.Sections = slices.DeleteFunc(slices.Clone(u.Sections), func(s units.Section) bool { return len(s.Items) == 0 })
	slices.SortStableFunc(p.Sections, func(a, b units.Section) int { return cmp.Compare(a.Order, b.Order) })
	for i := range p.Sections {
		items := slices.Clone(p.Sections[i].Items)
		slices.SortStableFunc(items, func(a, b units.Item) int { return cmp.Compare(a.Order, b.Order) })
		p.Sections[i].Items = items
	}
	add := func(show bool, id, label string) {
		if show {
			p.Nav = append(p.Nav, section{id, label})
		}
	}
	add(u.About != nil && *u.About != "", "about", "About")
	add(len(u.Skills) > 0, "skills", "Skills")
	add(len(u.Experience) > 0, "experience", "Experience")
	add(len(u.Portfolio) > 0, "projects", "Projects")
	add(len(u.Certifications) > 0 || len(u.Awards) > 0, "achievements", "Achievements")
	return p
}

// categories groups the skills in the order in which the categories appear; names that are numbers
// come first, as in a JavaScript object.
func categories(skills []units.Skill) []category {
	var out []category
	for _, s := range skills {
		name := "General"
		if s.Category != nil {
			name = *s.Category
		}
		i := slices.IndexFunc(out, func(c category) bool { return c.Name == name })
		if i < 0 {
			i, out = len(out), append(out, category{Name: name})
		}
		out[i].Skills = append(out[i].Skills, s)
	}
	number := func(c category) uint64 {
		n, err := strconv.ParseUint(c.Name, 10, 32)
		if err != nil || n == 1<<32-1 || strconv.FormatUint(n, 10) != c.Name {
			return 1 << 40
		}
		return n
	}
	slices.SortStableFunc(out, func(a, b category) int { return cmp.Compare(number(a), number(b)) })
	for i := range out {
		out[i].Color = categoryColors[i%len(categoryColors)]
	}
	return out
}

// monthYear: "2020-03-01" is "Mar 2020", and no date is "Present".
func monthYear(date any) string {
	text, _ := date.(string)
	if p, ok := date.(*string); ok && p != nil {
		text = *p
	}
	parts := strings.Split(text, "-")
	if len(parts) < 2 {
		return "Present"
	}
	month, _ := strconv.Atoi(parts[1])
	return time.Month(month).String()[:3] + " " + parts[0]
}

// firstLetter in upper case. Of an emoji JavaScript takes one half, which shows as "�".
func firstLetter(s string) string {
	for _, r := range s {
		if utf16.RuneLen(r) != 1 {
			return "\ufffd"
		}
		if r == 'ß' {
			return "SS"
		}
		return string(unicode.ToUpper(r))
	}
	return ""
}

var spaces = regexp.MustCompile(`[\s\v\p{Z}\x{feff}]+`)

func sectionName(title string) string {
	return "custom-" + spaces.ReplaceAllString(strings.ToLower(title), "-")
}

// link is the attribute href, for the kinds of addresses that a CV may have. (html/template knows
// neither tel: nor ftp:, and it would rewrite addresses with unusual letters.)
func link(before, address string) template.HTMLAttr {
	address = before + address
	scheme, _, _ := strings.Cut(strings.ToLower(address), ":")
	switch scheme {
	case "http", "https", "ftp", "ftps", "mailto", "tel":
		return template.HTMLAttr(`href="` + html.EscapeString(address) + `"`)
	}
	return `href="#"`
}

var plainPicture = regexp.MustCompile(`^(https://res\.cloudinary\.com/[^/]+/image/upload/)(v\d+/.+)$`)

// sized asks Cloudinary for a picture that isn't larger than it is shown (on a sharp screen).
func sized(address, size string) string {
	if m := plainPicture.FindStringSubmatch(address); m != nil {
		return m[1] + size + "/f_auto,q_auto:best/" + m[2]
	}
	return address
}

var icons = map[string]string{
	"download":      `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" x2="12" y1="15" y2="3"/>`,
	"external-link": `<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>`,
	"github":        `<path d="M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5.08-1.25-.27-2.48-1-3.5.28-1.15.28-2.35 0-3.5 0 0-1 0-3 1.5-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.403 5.403 0 0 0 4 9c0 3.5 3 5.5 6 5.5-.39.49-.68 1.05-.85 1.65-.17.6-.22 1.23-.15 1.85v4"/><path d="M9 18c-4.51 2-5-2-7-2"/>`,
	"globe":         `<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>`,
	"linkedin":      `<path d="M16 8a6 6 0 0 1 6 6v7h-4v-7a2 2 0 0 0-2-2 2 2 0 0 0-2 2v7h-4v-7a6 6 0 0 1 6-6z"/><rect width="4" height="12" x="2" y="9"/><circle cx="4" cy="4" r="2"/>`,
	"mail":          `<rect width="20" height="16" x="2" y="4" rx="2"/><path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"/>`,
	"map-pin":       `<path d="M20 10c0 6-8 12-8 12s-8-6-8-12a8 8 0 0 1 16 0Z"/><circle cx="12" cy="10" r="3"/>`,
	"phone":         `<path d="M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.5 19.5 0 0 1-6-6 19.79 19.79 0 0 1-3.07-8.67A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7A2 2 0 0 1 22 16.92z"/>`,
	"send":          `<path d="m22 2-7 20-4-9-9-4Z"/><path d="M22 2 11 13"/>`,
}

// icon is a picture of the lucide set, version 0.363.
func icon(name string, size int, class string) template.HTML {
	return template.HTML(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="%s">%s</svg>`,
		size, size, strings.TrimSpace("lucide lucide-"+name+" "+class), icons[name]))
}

func linkIcon(l units.Link) string {
	name, address := strings.ToLower(l.Name), strings.ToLower(l.URL)
	switch {
	case strings.Contains(name, "github") || strings.Contains(address, "github.com"):
		return "github"
	case strings.Contains(name, "linkedin") || strings.Contains(address, "linkedin.com"):
		return "linkedin"
	case strings.Contains(name, "telegram") || strings.Contains(address, "t.me"):
		return "send"
	}
	return "globe"
}

// noEmpty turns empty texts into missing ones: the templates treat them the same.
func noEmpty(texts ...**string) {
	for _, t := range texts {
		if *t != nil && **t == "" {
			*t = nil
		}
	}
}

func tidy(u *units.Unit) {
	noEmpty(&u.Phone, &u.Location, &u.About, &u.PDF)
	for i := range u.Experience {
		e := &u.Experience[i]
		noEmpty(&e.Organization, &e.Location, &e.Description)
	}
	for i := range u.Education {
		e := &u.Education[i]
		noEmpty(&e.Degree, &e.FieldOfStudy, &e.Description)
	}
	for i := range u.Portfolio {
		p := &u.Portfolio[i]
		noEmpty(&p.Category, &p.Description, &p.Image)
	}
	for i := range u.Certifications {
		c := &u.Certifications[i]
		noEmpty(&c.URL, &c.Image)
	}
	for i := range u.Awards {
		a := &u.Awards[i]
		noEmpty(&a.Issuer, &a.Description)
	}
	for i := range u.Sections {
		for j := range u.Sections[i].Items {
			t := &u.Sections[i].Items[j]
			noEmpty(&t.Subtitle, &t.Description, &t.URL)
		}
	}
}

var cvAddress = regexp.MustCompile(`(?i)^/cv/([^/]+)/?$`)

const siteTitle = "PWB — Personal Website Builder"

// cv answers /cv/<name>. False: it is another address.
func (s *server) cv(w http.ResponseWriter, req *http.Request) bool {
	m := cvAddress.FindStringSubmatch(req.URL.EscapedPath())
	if m == nil {
		return false
	}
	name, err := url.PathUnescape(m[1])
	if err != nil {
		name = ""
	}
	var body bytes.Buffer
	status, title, unitName, kind := http.StatusOK, siteTitle, "", "missing"
	u, err := units.Load(req, s.app, name)
	if err == nil {
		p := newPage(u, time.Now())
		tidy(u)
		kind = u.Template
		if cvPages.Lookup(kind) == nil {
			kind = "classic"
		}
		title, unitName = u.FirstName+" "+u.LastName+" — "+u.Headline, u.UnitName
		err = cvPages.ExecuteTemplate(&body, kind, p)
	}
	if err != nil {
		if !core.IsNotFound(err) {
			slog.Error("CV not shown", "path", req.URL.Path, "error", err.Error())
			status = http.StatusInternalServerError
		}
		text, _ := cvFiles.ReadFile("cv/missing.html")
		title, unitName, kind = siteTitle, "", "missing"
		body.Reset()
		body.Write(bytes.TrimSpace(text))
	}

	var b bytes.Buffer
	b.WriteString(s.cvHead)
	b.WriteString(html.EscapeString(title))
	b.WriteString("</title>")
	b.WriteString(s.cvStyle[kind])
	b.WriteString("</head><body")
	if unitName != "" {
		b.WriteString(` data-unit="` + html.EscapeString(unitName) + `"`)
	}
	// Cloudflare would hide the email addresses behind a script. This and no-transform keep it away.
	b.WriteString(`><div id="root"><!--email_off-->`)
	b.Write(body.Bytes())
	b.WriteString("<!--/email_off--></div>")
	if unitName != "" {
		b.WriteString(s.cvScript)
	}
	b.WriteString("</body></html>")

	h := siteHeaders(w)
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	core.Write(w, req, status, b.Bytes())
	return true
}

// siteHeaders replaces the API's security headers by the website's.
func siteHeaders(w http.ResponseWriter) http.Header {
	h := w.Header()
	h.Del("Cross-Origin-Opener-Policy")
	h.Del("Access-Control-Allow-Origin")
	h.Del("Vary")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-XSS-Protection", "1; mode=block")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	return h
}

func (s *server) prepareCV() {
	part := func(name string) string {
		data, _ := dist.ReadFile("dist/cv/" + name)
		return string(data)
	}
	font := ""
	for address := range s.files {
		if strings.HasPrefix(address, "/assets/inter-latin-") && !strings.HasPrefix(address, "/assets/inter-latin-ext") {
			font = `<link rel="preload" as="font" type="font/woff2" crossorigin href="` + address + `">`
		}
	}
	s.cvHead = `<!doctype html><html lang="en"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0">` +
		`<script>` + part("theme.js") + `</script>` + font + `<link rel="icon" type="image/svg+xml" href="/favicon.svg">` +
		`<meta name="description" content="Personal Website Builder — create and manage your professional online presence"><title>`
	s.cvScript = `<script>` + part("cv.js") + `</script>`
	s.cvStyle = map[string]string{}
	for _, name := range []string{"classic", "modern", "minimal", "missing"} {
		s.cvStyle[name] = "<style>" + part(name+".css") + "</style>"
	}
}
