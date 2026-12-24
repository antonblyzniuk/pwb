package tests

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// staff is somebody with a browser in the admin.
type staff struct {
	*S
	cookie string
}

// signIn opens the admin with the password that everybody has.
func (s *S) signIn(email string) *staff {
	s.t.Helper()
	b := &staff{S: s}
	if a := b.post("/admin/login/", "username", email, "password", password); a.Status != 302 || a.Header.Get("Location") != "/admin/" || b.cookie == "" {
		s.t.Fatalf("%s can't sign in: %d %s", email, a.Status, words(a.Body))
	}
	return b
}

func (b *staff) keep(a answer) answer {
	for _, line := range a.Header.Values("Set-Cookie") {
		if value, ok := strings.CutPrefix(line, "admin_session="); ok {
			b.cookie, _, _ = strings.Cut(value, ";")
		}
	}
	return a
}

func (b *staff) get(path string) answer {
	b.t.Helper()
	return b.keep(b.send(b.nobody, "GET", path, nil, header{"Cookie", "admin_session=" + b.cookie}))
}

// post sends a form: names and values, and files.
func (b *staff) post(path string, parts ...any) answer {
	b.t.Helper()
	var body form
	for i := 0; i < len(parts); i++ {
		if f, ok := parts[i].(file); ok {
			body = append(body, f)
			continue
		}
		body = append(body, field{parts[i].(string), fmt.Sprint(parts[i+1])})
		i++
	}
	return b.keep(b.send(b.nobody, "POST", path, body, header{"Cookie", "admin_session=" + b.cookie}, header{"Sec-Fetch-Site", "same-origin"}))
}

// saved: the form was taken.
func (b *staff) saved(a answer) string {
	b.t.Helper()
	if a.Status != 302 {
		b.t.Fatalf("not saved: %d %s", a.Status, problems(a))
	}
	return a.Header.Get("Location")
}

var (
	errorBoxes = regexp.MustCompile(`<p class="error" role="alert">(.*?)</p>`)
	tags       = regexp.MustCompile(`<[^>]*>`)
)

func problems(a answer) (out []string) {
	for _, m := range errorBoxes.FindAllStringSubmatch(a.Body, -1) {
		out = append(out, words(m[1]))
	}
	return out
}

func words(html string) string {
	return strings.NewReplacer("&#34;", `"`, "&#39;", "'", "&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(strings.Join(strings.Fields(tags.ReplaceAllString(html, " ")), " "))
}

func adminTest(t *testing.T) *S {
	s := start(t)
	if program == nil {
		t.Skip("Django's admin has other forms")
	}
	s.sql(`TRUNCATE django_session`)
	return s
}

func TestAdminSignIn(t *testing.T) {
	s := adminTest(t)
	b := &staff{S: s}
	if a := b.get("/admin/pwb/pwbunit/?q=x"); a.Status != 302 || a.Header.Get("Location") != "/admin/login/?next=%2Fadmin%2Fpwb%2Fpwbunit%2F%3Fq%3Dx" {
		t.Error("a stranger sees", a.Status, a.Header.Get("Location"))
	}
	s.want(b.get("/admin/login/"), 200, `name="password"`)
	s.want(b.get("/admin/style.css"), 200)
	s.want(s.show("/admin/login/"), 200, "<title>PWB") // the website's address has no admin
	if page := s.show("/admin/login/"); strings.Contains(page.Body, "PWB administration") {
		t.Error("the admin is at the website's address")
	}
	for _, who := range [][2]string{{s.admin.Email, "wrong"}, {s.owner.Email, password}, {s.inactive.Email, password}, {"nobody@example.com", password}, {"\x00", "\x00"}} {
		if a := b.post("/admin/login/", "username", who[0], "password", who[1]); a.Status != 200 || len(problems(a)) != 1 || b.cookie != "" {
			t.Error(who, "gets", a.Status, problems(a))
		}
	}
	for next, want := range map[string]string{"/admin/user/user/": "/admin/user/user/", "https://evil.example/": "/admin/", "//evil.example/admin/": "/admin/", "/admin/\\evil": "/admin/"} {
		if a := (&staff{S: s}).post("/admin/login/", "username", s.admin.Email, "password", password, "next", next); a.Header.Get("Location") != want {
			t.Error(next, "leads to", a.Header.Get("Location"))
		}
	}
	b = s.signIn(s.admin.Email)
	page := b.get("/admin/")
	s.want(page, 200, "Site administration", "Password reset codes", "Teammates")
	if page.Header.Get("Cache-Control") != "no-store" || page.Header.Get("X-Frame-Options") != "DENY" {
		t.Error("headers:", page.Header)
	}
	if n := s.count(`SELECT count(*) FROM user_user WHERE last_login > now() - interval '1 minute'`); n != 1 {
		t.Error("last_login of", n)
	}
	if n := s.count(`SELECT count(*) FROM django_session WHERE session_key = $1 OR session_data LIKE '%' || $1 || '%'`, b.cookie); n != 0 {
		t.Error("the cookie can be read in the database")
	}

	// A form on another website can't do anything.
	for _, h := range []header{{"Sec-Fetch-Site", "cross-site"}, {"Origin", "https://evil.example"}} {
		s.want(s.send(s.nobody, "POST", "/admin/user/user/2/delete/", form{field{"sure", "yes"}}, header{"Cookie", "admin_session=" + b.cookie}, h), 403)
	}

	// A new password ends the other sessions, and this one goes on.
	other := s.signIn(s.admin.Email)
	if got := problems(b.post("/admin/password_change/", "old_password", "x", "password1", "New-Pass-77", "password2", "New-Pass-7")); len(got) != 2 {
		t.Error("wrong passwords:", got)
	}
	b.saved(b.post("/admin/password_change/", "old_password", password, "password1", "New-Pass-77", "password2", "New-Pass-77"))
	s.want(b.get("/admin/"), 200)
	s.want(other.get("/admin/"), 302)
	s.want(s.send(s.nobody, "POST", "/api/v1/token/", `{"email":"admin@example.com","password":"New-Pass-77"}`), 200)

	old := b.cookie
	s.want(b.post("/admin/logout/"), 200, "Logged out")
	b.cookie = old
	s.want(b.get("/admin/"), 302)
	b.cookie = ""

	s.ip = "9.9.9.9"
	for range 20 {
		b.post("/admin/login/", "username", "nobody@example.com", "password", "x")
	}
	if got := problems(b.post("/admin/login/", "username", s.admin.Email, "password", "New-Pass-77")); len(got) != 1 || !strings.HasPrefix(got[0], "Too many") {
		t.Error("after 20 attempts:", got)
	}
}

func TestAdminPages(t *testing.T) {
	s := adminTest(t)
	s.want(s.send(s.owner, "POST", units, full), 201)
	s.sql(`INSERT INTO pwb_pwbunitengagement (timestamp, session_id, ip_hash, device_type, referrer, page_url, time_on_page, language, timezone, color_scheme, connection_type, pdf_downloaded, email_clicked, phone_clicked, links_clicked, sections_viewed, pwb_unit_id)
		SELECT now(), 's' || n, '', CASE WHEN n % 2 = 0 THEN 'mobile' ELSE '' END, '', '', n, '', '', 'dark', '', n = 7, false, false, '["<b>"]', '[]', 1 FROM generate_series(1, 230) n`)
	s.sql(`INSERT INTO user_passwordresetcode (code, created_at, expires_at, is_used, user_id) VALUES ('123456', now(), now(), false, 1)`)
	s.sql(`INSERT INTO team_projectrole (name) VALUES ('Dev'), ('Ops')`)
	s.sql(`INSERT INTO team_teammate (first_name, last_name, email) VALUES ('Tea', 'Mate', 't@example.com')`)
	s.sql(`INSERT INTO team_link (name, teammate_id) VALUES ('Site', 1)`)
	b := s.signIn(s.admin.Email)
	for _, m := range []string{"user/user", "user/passwordresetcode", "pwb/pwbunit", "pwb/pwbunitengagement", "team/teammate", "team/projectrole", "team/link"} {
		for _, page := range []string{"", "add/", "1/change/", "1/history/", "1/delete/", "?o=1", "?o=-1", "?o=99&p=-4&q=%25_%00&all=1"} {
			s.want(b.get("/admin/"+m+"/"+page), 200, "<h1>")
		}
		s.want(b.get("/admin/"+m+"/999/change/"), 404)
		s.want(b.get("/admin/"+m+"/x/change/"), 404)
		s.want(b.get("/admin/"+m+"/1/nothing/"), 404)
	}
	for _, path := range []string{"/admin/user/apicredential/", "/admin/pwb/skill/", "/admin/x/", "/admin/pwb/pwbunit/1/change/x/"} {
		s.want(b.get(path), 404)
	}

	list := "/admin/pwb/pwbunitengagement/"
	for query, want := range map[string]string{
		"":                             "Total: 230",
		"?device_type=mobile":          "Total: 115 of 230",
		"?device_type=":                "Total: 115 of 230",
		"?pdf_downloaded=true":         "Total: 1 of 230",
		"?color_scheme=light":          "Total: 0 of 230",
		"?q=john+s22":                  "Total: 11 of 230", // every word must be somewhere
		"?q=JOHN-DOE&device_type=none": "Total: 0 of 230",
	} {
		s.want(b.get(list+query), 200, want)
	}
	first, last := b.get(list), b.get(list+"?p=3")
	if a, z := strings.Count(first.Body, `name="id"`), strings.Count(last.Body, `name="id"`); a != 100 || z != 30 {
		t.Errorf("pages of %d and %d", a, z)
	}
	if strings.Contains(b.get(list+"1/change/").Body, "<b>") {
		t.Error("a value became HTML")
	}

	// Opening a form and saving it changes nothing.
	before := s.contents()
	for _, path := range []string{"/admin/pwb/pwbunit/1/change/", list + "7/change/", "/admin/user/user/1/change/", "/admin/user/passwordresetcode/1/change/", "/admin/team/link/1/change/"} {
		b.saved(b.post(path, b.get(path).formValues()...))
	}
	if after := s.contents(); after != before {
		t.Error("saving without a change:\n" + difference(before, after))
	}
	if n := s.count(`SELECT count(*) FROM django_admin_log WHERE change_message <> '[]'`); n != 0 {
		t.Error("the history says that something changed")
	}
}

// contents is everything that the tables hold.
func (s *S) contents() string {
	s.out.Reset()
	s.dump(slices.DeleteFunc(slices.Clone(tables), func(name string) bool { return name == "user_user" })...)
	return s.out.String()
}

var (
	hiddenRows = regexp.MustCompile(`(?s)<template>.*?</template>(\s*<button type="button"[^>]*>[^<]*</button></fieldset></div></template>)?`)
	control    = regexp.MustCompile(`(?s)<input ([^>]*)>|<textarea id="[^"]*" name="([^"]*)"[^>]*>\n(.*?)</textarea>|<select id="[^"]*" name="([^"]*)"[^>]*>(.*?)</select>`)
	attribute  = regexp.MustCompile(`(\w+)="([^"]*)"`)
	selected   = regexp.MustCompile(`<option value="([^"]*)" selected>`)
)

// formValues are what a browser would send if one pressed "Save".
func (a answer) formValues() (out []any) {
	plain := func(s string) string {
		return strings.NewReplacer("&#34;", `"`, "&#39;", "'", "&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s)
	}
	body := a.Body[strings.Index(a.Body, "<main>"):]
	for _, m := range control.FindAllStringSubmatch(hiddenRows.ReplaceAllString(body, ""), -1) {
		switch {
		case m[2] != "":
			out = append(out, m[2], strings.ReplaceAll(plain(m[3]), "\n", "\r\n"))
		case m[4] != "":
			value := ""
			if on := selected.FindStringSubmatch(m[5]); on != nil {
				value = plain(on[1])
			}
			out = append(out, m[4], value)
		default:
			about := map[string]string{}
			for _, pair := range attribute.FindAllStringSubmatch(m[1], -1) {
				about[pair[1]] = plain(pair[2])
			}
			if about["type"] == "file" {
				continue
			}
			if about["type"] == "checkbox" {
				if !strings.HasSuffix(m[1], " checked") {
					continue
				}
				if about["value"] == "" {
					about["value"] = "on"
				}
			}
			out = append(out, about["name"], about["value"])
		}
	}
	return out
}

// with changes some of the values, or adds them.
func with(values []any, changes ...any) []any {
	out := slices.Clone(values)
	for i := 0; i < len(changes); i += 2 {
		found := false
		for j := 0; j < len(out); j += 2 {
			if out[j] == changes[i] {
				out[j+1], found = changes[i+1], true
			}
		}
		if !found {
			out = append(out, changes[i], changes[i+1])
		}
	}
	return out
}

func (s *S) lastMessage() (text string) {
	s.t.Helper()
	s.scan(&text, `SELECT action_flag || ' ' || object_repr || ' ' || change_message FROM django_admin_log ORDER BY id DESC LIMIT 1`)
	return text
}

func TestAdminUnit(t *testing.T) {
	s := adminTest(t)
	b := s.signIn(s.admin.Email)
	add := "/admin/pwb/pwbunit/add/"
	base := []any{"unit_name", "ada", "owner_id", s.owner.ID, "first_name", " Ada ", "last_name", "L", "headline", "H", "email", "a@example.com", "template", "classic", "phone", "", "location", " ", "about", "one\r\ntwo"}

	wrong := with(base, "unit_name", "bad name", "owner_id", "77", "template", "x", "email", "x", "first_name", "",
		"skills-0-id", "", "skills-0-name", "", "skills-0-order", "0",
		"skills-1-id", "", "skills-1-name", "Go", "skills-1-order", "-1", "skills-1-level", "Guru",
		"links-0-id", "", "links-0-name", "a", "links-0-url", "no pe",
		"languages-0-id", "", "languages-0-name", "en", "languages-0-level", "",
		"experience_units-4-id", "", "experience_units-4-title", "Dev", "experience_units-4-from_date", "2020-01-02", "experience_units-4-to_date", "2020-01-02", "experience_units-4-order", "40000",
		"custom_sections-0-id", "", "custom_sections-0-title", "", "custom_sections-0-order", "0",
		"custom_sections-0-items-0-id", "", "custom_sections-0-items-0-title", "it", "custom_sections-0-items-0-order", "0",
		"photos-0-id", "", "photos-0-is_main", "on", "photos-1-id", "", "photos-1-is_main", "on")
	wrong = append(wrong, file{"photos-0-image", "x.png", "image/png", "no picture"}, file{"pdf_resume", "x.pdf", "application/pdf", "<html>"})
	page := b.post(add, wrong...)
	want := []string{"Please correct the errors below.", `Enter a valid "slug" consisting of letters, numbers, underscores or hyphens.`, "Select a valid choice.", "This field is required.", "Enter a valid email address.",
		`"x" is not a valid choice.`, "Upload a valid PDF.", `"Guru" is not a valid choice.`, "Ensure this value is greater than or equal to 0.", "Enter a valid URL.", "This field is required.",
		"to_date must be later than from_date", "Ensure this value is less than or equal to 32767.", "This field is required.",
		"Upload a valid image. The file you uploaded was either not an image or a corrupted image.", "PWBUnit can have only one main photo."}
	if got := problems(page); !slices.Equal(got, want) {
		t.Errorf("problems:\n%q\nwant\n%q", got, want)
	}
	if n := s.count(`SELECT count(*) FROM pwb_pwbunit`) + len(s.cloud.take()); n != 0 {
		t.Error("a wrong form left something")
	}

	good := with(base, "skills-0-id", "", "skills-0-name", "Go", "skills-0-order", "0", "skills-0-level", "Expert",
		"links-3-id", "", "links-3-name", "Site", "links-3-url", "example.com",
		"portfolio_items-0-id", "", "portfolio_items-0-title", "P", "portfolio_items-0-order", "2", "portfolio_items-0-links-0-id", "", "portfolio_items-0-links-0-name", "code", "portfolio_items-0-links-0-url", "https://example.com/c",
		"custom_sections-0-id", "", "custom_sections-0-title", "S", "custom_sections-0-order", "0", "custom_sections-0-items-0-id", "", "custom_sections-0-items-0-title", "it", "custom_sections-0-items-0-order", "0",
		"photos-0-id", "", "photos-0-is_main", "on")
	good = append(good, file{"photos-0-image", "me.png", "image/png", picture("png")}, file{"pdf_resume", "cv.pdf", "application/pdf", "%PDF-1"}, file{"portfolio_items-0-image", "p.png", "image/png", picture("png")})
	b.saved(b.post(add, good...))
	uploads := strings.Join(s.cloud.take(), "\n")
	for _, want := range []string{"/raw/upload folder=PWBUnit_pdf_resumes transformation= type=upload api_key=1234567890 timestamp=now, signed", "/image/upload folder=PWBUnit_photos_pwb transformation=c_limit,f_auto,h_1200,q_auto,w_1200", "folder=pwb_project_images transformation=f_auto,q_auto:best"} {
		if !strings.Contains(uploads, want) {
			t.Errorf("no %q in\n%s", want, uploads)
		}
	}
	if got := s.lastMessage(); got != `1 ada [{"added":{}},{"added":{"name":"skill","object":"Go"}},{"added":{"name":"link","object":"Site"}},{"added":{"name":"portfolio item","object":"P"}},{"added":{"name":"portfolio item link","object":"code"}},{"added":{"name":"custom section","object":"S"}},{"added":{"name":"custom section item","object":"it"}},{"added":{"name":"photo","object":"Photo 1"}}]` {
		t.Error("history:", got)
	}
	cv := s.send(s.nobody, "GET", units+"ada/", nil)
	for path, want := range map[string]any{"first_name": "Ada", "about": "one\ntwo", "phone": nil, "location": nil, "skills.0.level": "Expert", "skills.0.category": nil, "links.0.url": "https://example.com", "portfolio_items.0.links.0.name": "code", "portfolio_items.0.order": 2.0, "custom_sections.0.items.0.title": "it", "photos.0.is_main": true} {
		if got := cv.get(path); got != want {
			t.Errorf("%s is %v", path, got)
		}
	}
	if got := problems(b.post(add, base...)); len(got) != 2 || got[1] != "PWB unit with this Unit name already exists." {
		t.Error("the same name again:", got)
	}

	// Change it: another main photo, a new skill, one item gone.
	change := "/admin/pwb/pwbunit/1/change/"
	values := with(b.get(change).formValues(), "headline", "H2", "skills-0-name", "Go 2", "skills-7-id", "", "skills-7-name", "SQL", "skills-7-order", "1", "custom_sections-0-items-0-delete", "on",
		"photos-1-id", "", "photos-1-is_main", "on")
	if got := problems(b.post(change, values...)); len(got) != 2 {
		t.Error("two main photos:", got)
	}
	values = slices.Delete(values, slices.Index(values, "photos-0-is_main"), slices.Index(values, "photos-0-is_main")+2)
	if to := b.saved(b.post(change, append(values, "_continue", "")...)); to != change {
		t.Error("goes on at", to)
	}
	if got := s.lastMessage(); got != `2 ada [{"changed":{"fields":["Headline"]}},{"changed":{"name":"skill","object":"Go","fields":["Name"]}},{"added":{"name":"skill","object":"SQL"}},{"deleted":{"name":"custom section item","object":"it"}},{"changed":{"name":"photo","object":"Photo 1","fields":["Main"]}},{"added":{"name":"photo","object":"Photo 2"}}]` {
		t.Error("history:", got)
	}
	s.want(b.get("/admin/pwb/pwbunit/1/history/"), 200, "Headline; changed skill “Go”: Name; added skill “SQL”")
	if n := s.count(`SELECT count(*) FROM pwb_photo WHERE is_main AND id = 2`)*100 + s.count(`SELECT count(*) FROM pwb_photo WHERE is_main`)*10 + s.count(`SELECT count(*) FROM pwb_customsectionitem`); n != 110 {
		t.Error("photos and items:", n)
	}

	// The owner saves while the form is open: the skills have new ids then.
	values = b.get(change).formValues()
	s.want(s.send(s.owner, "PATCH", units+"ada/", `{"skills":[{"name":"Rust","order":0}]}`), 200)
	page = b.post(change, values...)
	if got := problems(page); len(got) != 3 || !strings.HasPrefix(got[1], "Somebody else") {
		t.Error("an old form:", got)
	}
	if n := s.count(`SELECT count(*) FROM pwb_skill`); n != 1 {
		t.Error(n, "skills after an old form")
	}
	b.saved(b.post(change, page.formValues()...)) // as the message says: now they are added
	if n := s.count(`SELECT count(*) FROM pwb_skill`); n != 3 {
		t.Error(n, "skills after saving again")
	}

	// Files can be taken away; deleting takes everything along.
	values = with(b.get(change).formValues(), "pdf_resume-clear", "on")
	b.saved(b.post(change, values...))
	if n := s.count(`SELECT count(*) FROM pwb_pwbunit WHERE pdf_resume IS NULL`); n != 1 {
		t.Error("the PDF is still there")
	}
	s.cloud.fail = true
	if got := problems(b.post(change, append(values, file{"pdf_resume", "cv.pdf", "", "%PDF-1"})...)); len(got) != 2 || !strings.Contains(got[1], "uploaded") {
		t.Error("Cloudinary says no:", got)
	}
	s.want(b.get("/admin/pwb/pwbunit/1/delete/"), 200, "Are you sure?")
	s.want(b.post("/admin/pwb/pwbunit/", "action", "delete", "id", "1"), 200, "Are you sure?")
	b.saved(b.post("/admin/pwb/pwbunit/", "action", "delete", "id", "1", "sure", "yes"))
	for _, table := range tables {
		if strings.HasPrefix(table, "pwb_") && s.count(`SELECT count(*) FROM `+table) != 0 {
			t.Error("still something in", table)
		}
	}
	if got := s.lastMessage(); got != "3 ada " {
		t.Error("history:", got)
	}
}

func TestAdminUsers(t *testing.T) {
	s := adminTest(t)
	b := s.signIn(s.admin.Email)
	add := "/admin/user/user/add/"
	for _, c := range []struct {
		want string
		form []any
	}{
		{"This password is too common. This password is entirely numeric.", []any{"email", "alice@example.com", "password1", "12345678", "password2", "12345678", "first_name", "A", "last_name", "B"}},
		{"The password is too similar to the email.", []any{"email", "alice@example.com", "password1", "alice@example", "password2", "alice@example", "first_name", "A", "last_name", "B"}},
		{"The two password fields didn’t match.", []any{"email", "alice@example.com", "password1", "Corr3ct-horse!", "password2", "x", "first_name", "A", "last_name", "B"}},
		{"User with this Email already exists.", []any{"email", s.owner.Email, "password1", "Corr3ct-horse!", "password2", "Corr3ct-horse!", "first_name", "A", "last_name", "B"}},
	} {
		if got := problems(b.post(add, c.form...)); len(got) != 2 || got[1] != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	to := b.saved(b.post(add, "email", "alice@EXAMPLE.com", "password1", "Corr3ct-horse!", "password2", "Corr3ct-horse!", "first_name", "Alice", "last_name", "B", "is_active", "on", file{"profile_picture", "a.png", "image/png", picture("png")}))
	if got := strings.Join(s.cloud.take(), ""); !strings.Contains(got, "folder=profile_pictures transformation= ") {
		t.Error("the picture:", got)
	}
	if to != "/admin/user/user/6/change/" { // (5 went to the one that couldn't be stored)
		t.Fatal("goes on at", to)
	}
	s.want(s.send(s.nobody, "POST", "/api/v1/token/", `{"email":"alice@EXAMPLE.com","password":"Corr3ct-horse!"}`), 200)
	var row string
	s.scan(&row, `SELECT plan || is_staff || is_superuser || is_active || (date_joined > now() - interval '1 minute') || (last_login IS NULL) FROM user_user WHERE email = 'alice@EXAMPLE.com'`)
	if row != "freefalsefalsetruetruetrue" {
		t.Error("the new user is", row)
	}

	// Upgrade the plan, make her staff with a few rights.
	var viewUnit, changeUnit, changeSkill, changeUser, deleteUser int
	for name, into := range map[string]*int{"view_pwbunit": &viewUnit, "change_pwbunit": &changeUnit, "change_skill": &changeSkill, "change_user": &changeUser, "delete_user": &deleteUser} {
		s.scan(into, `SELECT id FROM auth_permission WHERE codename = $1 AND content_type_id IN (SELECT id FROM django_content_type WHERE app_label IN ('pwb', 'user'))`, name)
	}
	values := with(b.get(to).formValues(), "plan", "pro", "is_staff", "on")
	b.saved(b.post(to, append(values, "user_permissions", viewUnit, "user_permissions", changeSkill)...))
	if got := s.lastMessage(); got != `2 alice@EXAMPLE.com [{"changed":{"fields":["Plan","Staff: may sign in here","Permissions"]}}]` {
		t.Error("history:", got)
	}
	if n := s.count(`SELECT count(*) FROM user_user_user_permissions`); n != 2 {
		t.Error(n, "permissions")
	}
	b.saved(b.post(strings.Replace(to, "change", "password", 1), "password1", password, "password2", password))
	s.want(s.send(s.owner, "POST", units, full), 201)
	alice := s.signIn("alice@EXAMPLE.com")
	for path, status := range map[string]int{"/admin/": 200, "/admin/pwb/pwbunit/": 200, "/admin/pwb/pwbunit/1/change/": 200, "/admin/pwb/pwbunit/add/": 403, "/admin/pwb/pwbunit/1/delete/": 403, "/admin/user/user/": 403, "/admin/team/teammate/": 403, "/admin/user/user/1/password/": 403} {
		if a := alice.get(path); a.Status != status {
			t.Errorf("Alice at %s: %d, want %d", path, a.Status, status)
		}
	}
	page := alice.get("/admin/pwb/pwbunit/1/change/")
	if strings.Contains(page.Body, `name="headline"`) || !strings.Contains(page.Body, `name="skills-0-name"`) || strings.Contains(page.Body, `name="skills-0-delete"`) || strings.Contains(page.Body, "Portfolio items") {
		t.Error("Alice sees more or less than she may")
	}
	alice.saved(alice.post("/admin/pwb/pwbunit/1/change/", with(page.formValues(), "headline", "hacked", "skills-0-name", "Gopher", "skills-0-delete", "on", "skills-90-id", "", "skills-90-name", "new", "skills-90-order", "0", "links-0-id", "1", "links-0-name", "hacked", "links-0-url", "https://x.example", "links-0-delete", "on")...))
	if n := s.count(`SELECT count(*) FROM pwb_skill WHERE name = 'Gopher'`); n != 1 {
		t.Error("Alice can't change a skill")
	}
	if n := s.count(`SELECT (SELECT count(*) FROM pwb_pwbunit WHERE headline = 'hacked') + (SELECT count(*) FROM pwb_skill WHERE name = 'new') + (SELECT count(*) FROM pwb_link WHERE name = 'hacked')`); n != 0 {
		t.Error("Alice did what she may not")
	}
	s.want(alice.post("/admin/pwb/pwbunit/", "action", "delete", "id", "1", "sure", "yes"), 403)

	// Rights over users don't reach superusers, and nobody makes themselves one.
	s.sql(`INSERT INTO user_user_user_permissions (user_id, permission_id) VALUES (6, $1), (6, $2)`, changeUser, deleteUser)
	for _, path := range []string{"/admin/user/user/3/change/", "/admin/user/user/3/delete/", "/admin/user/user/3/password/"} {
		if a := alice.post(path, "email", "x@example.com", "first_name", "x", "last_name", "x", "plan", "free", "password1", "Corr3ct-horse!", "password2", "Corr3ct-horse!", "sure", "yes"); a.Status != 403 {
			t.Error(path, a.Status)
		}
	}
	alice.saved(alice.post(to, with(alice.get(to).formValues(), "is_superuser", "on", "user_permissions", changeUnit)...))
	if n := s.count(`SELECT (SELECT count(*) FROM user_user WHERE is_superuser AND id = 6) + (SELECT count(*) FROM user_user_user_permissions WHERE permission_id = $1)`, changeUnit); n != 0 {
		t.Error("Alice gave herself rights")
	}
	s.want(alice.get("/admin/user/user/1/delete/"), 200, "you have no permission", "PWB units") // it would delete CVs
	alice.post("/admin/user/user/1/delete/", "id", "1", "sure", "yes")
	if n := s.count(`SELECT count(*) FROM user_user WHERE id = 1`); n != 1 {
		t.Error("Alice deleted the owner of a CV")
	}
	s.sql(`UPDATE user_user SET is_staff = false WHERE id = 6`)
	s.want(alice.get("/admin/"), 302)

	// Deleting a user takes everything along.
	s.want(s.send(s.owner, "POST", "/api/v1/user/api-key/", nil), 201)
	s.want(b.get("/admin/user/user/1/delete/"), 200, "PWB units: 1", "API keys: 1")
	b.saved(b.post("/admin/user/user/", "id", "1", "id", "6", "action", "delete", "sure", "yes"))
	if n := s.count(`SELECT (SELECT count(*) FROM pwb_pwbunit) + (SELECT count(*) FROM user_apicredential) + (SELECT count(*) FROM user_user WHERE id IN (1, 6))`); n != 0 {
		t.Error("something is left")
	}
	b.saved(b.post("/admin/user/user/3/delete/", "id", "3", "sure", "yes")) // oneself, like before
	s.want(b.get("/admin/"), 302)
}

func TestAdminTeam(t *testing.T) {
	s := adminTest(t)
	b := s.signIn(s.admin.Email)
	b.saved(b.post("/admin/team/projectrole/add/", "name", "Dev"))
	if got := problems(b.post("/admin/team/projectrole/add/", "name", "Dev")); len(got) != 2 || got[1] != "Project role with this Name already exists." {
		t.Error("the same role:", got)
	}
	b.saved(b.post("/admin/team/projectrole/add/", "name", "Ops", "_addanother", ""))
	person := []any{"first_name", "Tea", "last_name", "Mate", "email", "t@Example.com", "story", "a\r\nb", "date_of_birth", "2000-02-03", "links-0-id", "", "links-0-name", "site", "links-0-link", "example.com", "links-1-id", "", "links-1-name", "", "links-1-link", ""}
	if got := problems(b.post("/admin/team/teammate/add/", person...)); !slices.Equal(got, []string{"Please correct the errors below.", "This field is required."}) {
		t.Error("no roles:", got)
	}
	b.saved(b.post("/admin/team/teammate/add/", append(person, "project_roles", 3, "project_roles", 1, file{"photo", "me.png", "image/png", picture("png")})...))
	// As recorded from the Django version: this folder, and no transformation.
	if got := s.cloud.take(); len(got) != 1 || !strings.HasPrefix(got[0], "/v1_1/democloud/image/upload folder=teammates transformation= type=upload api_key=1234567890 timestamp=now, signed") {
		t.Error("upload:", got)
	}
	s.want(s.send(s.nobody, "GET", "/api/v1/teammates/1/", nil), 200, `"https://example.com"`, `/teammates/file1.jpg`)
	change := "/admin/team/teammate/1/change/"
	values := b.get(change).formValues()
	b.saved(b.post(change, values...))
	if got := s.lastMessage(); got != `2 Tea Mate []` {
		t.Error("nothing changed, but:", got)
	}
	at := slices.Index(values, any("project_roles"))
	b.saved(b.post(change, slices.Delete(values, at, at+2)...))
	if got := s.lastMessage(); got != `2 Tea Mate [{"changed":{"fields":["Project roles"]}}]` || s.count(`SELECT count(*) FROM team_teammate_project_roles`) != 1 {
		t.Error("one role less:", got)
	}
	b.saved(b.post("/admin/team/link/add/", "name", "Blog", "teammate_id", "1", "link", ""))
	s.want(b.get("/admin/team/link/?q=blog"), 200, "Total: 1 of 2")
	b.saved(b.post("/admin/team/projectrole/3/delete/", "id", "3", "sure", "yes"))
	b.saved(b.post("/admin/team/teammate/1/delete/", "id", "1", "sure", "yes"))
	if n := s.count(`SELECT (SELECT count(*) FROM team_teammate) + (SELECT count(*) FROM team_link) + (SELECT count(*) FROM team_teammate_project_roles)`); n != 0 {
		t.Error("something is left")
	}

	// The two models without a list of their own.
	b.saved(b.post("/admin/user/passwordresetcode/add/", "user_id", s.owner.ID, "code", "123456", "expires_at", "2026-01-01T10:00"))
	for value, want := range map[string]string{"{": "Enter a JSON list", `{"a":1}`: "Enter a JSON list", `[1]`: "Enter a JSON list"} {
		if got := problems(b.post("/admin/pwb/pwbunitengagement/add/", "links_clicked", value, "sections_viewed", "")); len(got) != 3 || !strings.HasPrefix(got[2], want) {
			t.Errorf("%s: %q", value, got)
		}
	}
	s.want(s.send(s.owner, "POST", units, full), 201)
	b.saved(b.post("/admin/pwb/pwbunitengagement/add/", "pwb_unit_id", 1, "links_clicked", `["<x>"]`, "sections_viewed", "", "time_on_page", "", "scroll_depth", "7"))
	var row string
	s.scan(&row, `SELECT links_clicked::text || sections_viewed::text || scroll_depth || (time_on_page IS NULL) || (timestamp > now() - interval '1 minute') FROM pwb_pwbunitengagement`)
	if row != `["<x>"][]7truetrue` {
		t.Error("engagement:", row)
	}
	if got := problems(b.post("/admin/pwb/pwbunitengagement/add/", "pwb_unit_id", 1, "links_clicked", `["\u0000"]`)); len(got) != 2 {
		t.Error("NUL:", got)
	}
}
