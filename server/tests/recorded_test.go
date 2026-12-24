package tests

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	api   = "/api/v1/"
	units = "/api/v1/pwbunits/"
)

func picture(kind string) string {
	img := image.NewPaletted(image.Rect(0, 0, 10, 10), color.Palette{color.Black, color.White})
	var out bytes.Buffer
	switch kind {
	case "png":
		_ = png.Encode(&out, img)
	case "jpg":
		_ = jpeg.Encode(&out, img, nil)
	case "gif":
		_ = gif.Encode(&out, img, nil)
	case "webp":
		data, _ := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
		return string(data)
	case "bmp":
		return "BM\x3a\x00\x00\x00\x00\x00\x00\x00\x36\x00\x00\x00\x28\x00\x00\x00\x01\x00\x00\x00\x01\x00\x00\x00\x01\x00\x18\x00\x00\x00\x00\x00\x04\x00\x00\x00\x13\x0b\x00\x00\x13\x0b\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\xff\xff\xff\x00"
	}
	return out.String()
}

const full = `{"unit_name": "john-doe", "first_name": "John", "last_name": "Doe", "headline": "Software Engineer <b>&amp; more</b> \u2028 \ud83d\ude00",
 "email": "john@example.com", "phone": "+1234567890", "location": "New York", "about": "About me\nsecond line", "template": "modern",
 "skills": [{"name": "Python", "category": "Backend", "level": "Expert", "order": 2}, {"name": "Go", "category": null, "level": null, "order": 1}, {"name": "SQL"}],
 "links": [{"name": "GitHub", "url": "https://github.com/johndoe"}, {"name": "ftp", "url": "ftp://files.example.com/a?b=c&d=e"}],
 "languages": [{"name": "English", "level": "Native"}, {"name": "German", "level": "B2 Upper-Intermediate"}],
 "experience_units": [{"title": "Senior Engineer", "organization": "Acme Corp", "location": "NY", "description": "Built things", "from_date": "2020-01-01", "to_date": null, "order": 0},
  {"title": "Junior", "from_date": "2018-01-01", "to_date": "2019-01-01", "order": 1}],
 "education_units": [{"institution": "MIT", "degree": "BSc", "field_of_study": "CS", "from_date": "2015-09-01", "to_date": "2019-06-01", "order": 0}],
 "portfolio_items": [{"title": "My App", "category": "Web", "description": "A web app", "date": "2023-05-01", "order": 0, "links": [{"name": "Live", "url": "https://myapp.example.com"}, {"name": "Code", "url": "https://code.example.com"}]},
  {"title": "No links", "order": 3}],
 "certifications": [{"name": "AWS Certified", "issuing_organization": "Amazon", "issue_date": "2022-01-01", "expiry_date": "2025-01-01", "credential_id": "X1", "credential_url": "https://aws.example.com/x", "order": 0}],
 "awards": [{"title": "Best Dev", "issuer": "DevConf", "date": "2023-06-01", "order": 0}],
 "custom_sections": [{"title": "Publications", "order": 1, "items": [{"title": "My Paper", "subtitle": "Journal", "order": 1}, {"title": "Other", "url": "https://x.example.com", "from_date": "2020-01-01", "to_date": "2021-01-01", "description": "d", "order": 0}]}, {"title": "Empty", "order": 0}]}`

// small is a valid unit with some fields changed: extra is JSON like `"phone": "1"`.
func small(name string, extra ...string) string {
	fields := []string{fmt.Sprintf(`"unit_name": %q`, name), `"first_name": "A"`, `"last_name": "B"`, `"headline": "H"`, `"email": "a@b.com"`}
	return "{" + strings.Join(append(fields, extra...), ", ") + "}"
}

func TestPlumbing(t *testing.T) {
	s := start(t)
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "DELETE"} {
		s.do(s.nobody, method, api+"ping/", nil)
	}
	s.do(s.owner, "GET", api+"ping/", nil)
	s.note("not found, and addresses without the slash at the end")
	s.do(s.nobody, "GET", api+"nothing/", nil)
	s.do(s.nobody, "GET", api+"nothing", nil)
	s.do(s.nobody, "GET", api+"ping", nil)
	s.do(s.nobody, "GET", api+"ping?a=1&b=%20", nil)
	s.do(s.nobody, "POST", api+"token", `{}`)
	s.do(s.nobody, "GET", units+"john-doe", nil)
	s.do(s.nobody, "GET", "/nothing/", nil)
	s.do(s.nobody, "GET", units+"with%20space/photos/", nil)
	s.do(s.nobody, "GET", units+"x/photos/abc/", nil)
	s.note("the browser's question before a request from another origin")
	origin := header{"Origin", "https://www.example.org"}
	ask := []header{origin, {"Access-Control-Request-Method", "POST"}, {"Access-Control-Request-Headers", "content-type"}}
	s.do(s.nobody, "OPTIONS", api+"token/", nil, ask...)
	s.do(s.nobody, "OPTIONS", api+"nothing/", nil, ask...)
	s.do(s.nobody, "GET", api+"ping/", nil, origin)
	s.do(s.nobody, "GET", api+"nothing/", nil, origin)
	s.do(s.nobody, "GET", units+"missing/", nil, origin)
	s.golden()
}

func TestSignIn(t *testing.T) {
	s := start(t)
	path := api + "user/my-info/"
	s.do(s.nobody, "GET", path, nil)
	s.do(s.inactive, "GET", path, nil)
	s.do(s.owner, "GET", path, nil)
	for _, value := range []string{"Bearer", "Bearer a b", "Bearer abc", "Bearer a.b.c", "bearer " + s.owner.Token, "Basic abc", "Token x", " "} {
		s.do(s.nobody, "GET", path, nil, header{"Authorization", value})
	}
	odd := func(about string, token string) {
		s.note("%s", about)
		s.do(person{Token: token}, "GET", path, nil)
		s.do(s.nobody, "POST", api+"token/refresh/", map[string]string{"refresh": token})
	}
	now := time.Now().Unix()
	claims := func(change map[string]any) map[string]any {
		c := map[string]any{"token_type": "access", "exp": now + 1000, "iat": now, "jti": "abc", "user_id": "1"}
		for k, v := range change {
			if v == nil {
				delete(c, k)
			} else {
				c[k] = v
			}
		}
		return c
	}
	odd("expired", jwt("access", 1, -time.Hour))
	odd("a refresh token", jwt("refresh", 1, time.Hour))
	odd("somebody who doesn't exist", jwt("access", 999, time.Hour))
	odd("another secret", sign(claims(nil), "other", "HS256"))
	odd("another algorithm", sign(claims(nil), secretKey, "HS512"))
	odd("no algorithm", sign(claims(nil), secretKey, "none"))
	odd("a number as the user", sign(claims(map[string]any{"user_id": 1}), secretKey, "HS256"))
	odd("no user", sign(claims(map[string]any{"user_id": nil}), secretKey, "HS256"))
	odd("no type", sign(claims(map[string]any{"token_type": nil}), secretKey, "HS256"))
	odd("no id", sign(claims(map[string]any{"jti": nil}), secretKey, "HS256"))
	odd("no expiry", sign(claims(map[string]any{"exp": nil}), secretKey, "HS256"))
	odd("issued in the future", sign(claims(map[string]any{"iat": now + 500}), secretKey, "HS256"))
	odd("a refresh token of an inactive user", jwt("refresh", s.inactive.ID, time.Hour))
	s.note("a bad token matters on public addresses, too")
	s.do(person{Token: "abc"}, "GET", api+"ping/", nil)
	s.do(person{Token: "abc"}, "GET", units+"missing/", nil)
	s.do(person{Token: "abc"}, "POST", api+"token/", `{"email": "owner@example.com", "password": "x"}`)
	s.do(person{Token: "abc"}, "POST", units+"missing/track/", `{}`)
	s.golden()
}

func TestToken(t *testing.T) {
	s := start(t)
	path := api + "token/"
	for _, body := range []string{
		`{"email": "owner@example.com", "password": "StrongPass1!"}`, `{"email": "owner@example.com", "password": " StrongPass1! "}`,
		`{"email": "OWNER@example.com", "password": "StrongPass1!"}`, `{"email": "owner@example.com", "password": "wrong"}`, `{"email": "nobody@example.com", "password": "wrong"}`,
		`{"email": "inactive@example.com", "password": "StrongPass1!"}`, `{}`, `{"email": "", "password": ""}`, `{"email": null, "password": null}`, `{"email": 5, "password": true}`,
		`{"email": ["a"], "password": {"a": 1}}`, `[]`, `[1]`, `"text"`, `5`, `null`, ``, `{`, `{"a"`, `{"a": }`, `{"a": 1,}`, `{a: 1}`, `{"a": 1} x`, `{"a": tru}`, `{"a": NaN}`, `{"a": "b`, `{"a": "\x"}`, "{\"a\": \"\n\"}", `[1, 2`, `{"a" 1}`, `{"a": 1 "b": 2}`, `[1 2]`, "\xff", `{"email": "a\u0000b", "password": "x"}`,
	} {
		s.do(s.nobody, "POST", path, body)
	}
	s.do(s.nobody, "GET", path, nil)
	s.do(s.nobody, "POST", path, nil)
	s.do(s.nobody, "POST", path, raw{"text/plain", "hello"})
	s.do(s.nobody, "POST", path, raw{"application/x-www-form-urlencoded", "email=owner%40example.com&password=StrongPass1%21"})
	s.do(s.nobody, "POST", path, raw{"application/x-www-form-urlencoded", "email=&password="})
	s.do(s.nobody, "POST", path, form{field{"email", "owner@example.com"}, field{"password", password}})
	s.do(s.nobody, "POST", path, raw{"multipart/form-data", "x"})
	refresh := api + "token/refresh/"
	s.do(s.nobody, "POST", refresh, map[string]string{"refresh": jwt("refresh", 1, time.Hour)})
	for _, body := range []string{`{}`, `{"refresh": ""}`, `{"refresh": null}`, `{"refresh": "abc"}`, `{"refresh": 5}`} {
		s.do(s.nobody, "POST", refresh, body)
	}
	s.note("an old hash is renewed when its owner signs in")
	s.sql(`UPDATE user_user SET password = $1 WHERE id = $2`, djangoHash(password, "saltsaltsaltsaltsaltsa", 870000), s.other.ID)
	s.do(s.nobody, "POST", path, `{"email": "other@example.com", "password": "nope"}`)
	s.do(s.nobody, "POST", path, `{"email": "other@example.com", "password": "StrongPass1!"}`)
	s.dump("user_user")
	s.golden()
}

func TestRegister(t *testing.T) {
	s := start(t)
	path := api + "user/register/"
	one := func(email, pass, first, last string) string {
		return fmt.Sprintf(`{"email": %q, "password": %q, "first_name": %q, "last_name": %q}`, email, pass, first, last)
	}
	for _, body := range []string{
		one("new@example.com", password, "John", "Smith"), one("new@example.com", password, "John", "Smith"), one("NEW@Example.com", password, " John ", "Smith"),
		`{}`, `{"email": "a@b.com"}`, one("", "", "", ""), `{"email": null, "password": null, "first_name": null, "last_name": null}`, `{"email": 1, "password": 2, "first_name": 3, "last_name": 4.50}`,
		one("a@b.com", "12345678901", "A", "B"), one("a@b.com", "123", "A", "B"), one("a@b.com", "password", "A", "B"), one("a@b.com", "PassWord", "A", "B"), one("a@b.com", "  short  ", "A", "B"),
		one("a@b.com", "٣٤٥٦٧٨٩٠١٢", "A", "B"), one("similar@example.com", "similar@example.com", "similar", "B"), one("a@b.com", password, strings.Repeat("x", 151), strings.Repeat("ü", 150)),
		one(strings.Repeat("x", 250)+"@b.com", password, "A", "B"), `{"email": "z@b.com", "password": "StrongPass1!", "first_name": "a\u0000", "last_name": "\ud800"}`, `[]`, `{"email": "x@b.com", "password": "StrongPass1!", "first_name": true, "last_name": ["x"]}`,
	} {
		s.do(s.nobody, "POST", path, body)
	}
	for _, email := range []string{"plain", "a@b", "a@localhost", "a@b.c", "a@b.co", "a@-b.com", "a@b-.com", "a b@c.com", `"a b"@c.com`, "a@[127.0.0.1]", "a@[::1]", "a@[1.2.3]", "a@b..com", ".a@b.com", "a.@b.com", "a@müller.de", "ü@b.com", "a@b.com.", "a@@b.com", "a@b_c.com",
		"a@xn--80ak6aa92e.com", "a@b.123", "a@b.c1", "a+tag@sub.example.co.uk", "a@b.com\n", "a@" + strings.Repeat("x", 64) + ".com", "a@" + strings.Repeat("x", 63) + ".com"} {
		s.do(s.nobody, "POST", path, one(email, "x", "A", "B"))
	}
	s.do(s.nobody, "POST", path, form{field{"email", "form@example.com"}, field{"password", password}, field{"first_name", "F"}, field{"last_name", "M"}})
	s.do(s.nobody, "POST", path, raw{"application/x-www-form-urlencoded", "email=x"})
	s.do(s.nobody, "GET", path, nil)
	admin := api + "admin/register/"
	s.do(s.nobody, "POST", admin, one("boss@example.com", password, "Bo", "Ss"))
	s.do(s.nobody, "POST", admin, `{"email": "boss@example.com", "password": "1", "first_name": "Bo", "last_name": "Ss", "secret_code": "wrong"}`)
	s.do(s.nobody, "POST", admin, `{"email": "boss@example.com", "password": "StrongPass1!", "first_name": "Bo", "last_name": "Ss", "secret_code": "`+adminCode+`"}`)
	s.dump("user_user")
	s.golden()
}

func TestProfile(t *testing.T) {
	s := start(t)
	path := api + "user/my-info/"
	for _, body := range []string{`{"first_name": "Updated"}`, `{"last_name": "  New  "}`, `{}`, `{"first_name": ""}`, `{"first_name": null, "last_name": 5}`, `{"email": "x@y.com", "plan": "owner", "is_staff": true}`,
		`{"profile_picture": null}`, `{"profile_picture": "text"}`, `{"profile_picture": ""}`, `[]`, `{"first_name": "` + strings.Repeat("x", 151) + `"}`} {
		s.do(s.owner, "PATCH", path, body)
	}
	s.do(s.nobody, "PATCH", path, `{"first_name": "x"}`)
	s.do(s.owner, "PUT", path, `{}`)
	send := func(parts ...any) { s.do(s.owner, "PATCH", path, form(parts)) }
	send(field{"first_name", "Form"}, field{"last_name", ""})
	send(field{"first_name", "Form"})
	send(file{"profile_picture", "me.png", "image/png", picture("png")})
	send(field{"first_name", "Both"}, file{"profile_picture", "me.jpg", "image/jpeg", picture("jpg")})
	send(file{"profile_picture", "me.gif", "text/plain", picture("gif")})
	send(file{"profile_picture", "me.webp", "image/webp", picture("webp")})
	send(file{"profile_picture", "me.txt", "image/png", picture("png")})
	send(file{"profile_picture", "me", "image/png", picture("png")})
	send(file{"profile_picture", "me.png", "image/png", "not a picture"})
	send(file{"profile_picture", "me.png", "image/png", ""})
	send(file{"profile_picture", "me.png", "image/png", picture("png")[:60]})
	send(field{"profile_picture", ""})
	send(field{"profile_picture", "text"})
	s.dump("user_user")
	s.golden()
}

func TestChangePassword(t *testing.T) {
	s := start(t)
	path := api + "user/change-password/"
	try := func(old, new string) {
		s.do(s.owner, "POST", path, map[string]string{"current_password": old, "new_password": new})
	}
	s.do(s.nobody, "POST", path, `{}`)
	for _, body := range []string{`{}`, `{"current_password": "", "new_password": ""}`, `{"current_password": null, "new_password": 5}`} {
		s.do(s.owner, "POST", path, body)
	}
	try("wrong", "NewStrong2@")
	for _, weak := range []string{"123", "12345678", "password", "olivia12", "Olivia-Owner", "owner@example", "owner@example.com", "example1", "examplecom", "xolivia", "0livia0", strings.Repeat("owner", 20), "ownerowner", "aivilorenwo"} {
		try(password, weak)
	}
	try(password, "NewStrong2@")
	try(password, "NewStrong3@")
	try("NewStrong2@", " "+password+" ")
	s.dump("user_user")
	s.do(s.nobody, "POST", api+"token/", `{"email": "owner@example.com", "password": "StrongPass1!"}`)
	s.golden()
}

func TestAPIKeys(t *testing.T) {
	s := start(t)
	path := api + "user/api-key/"
	for _, method := range []string{"GET", "POST", "DELETE", "PUT"} {
		s.do(s.nobody, method, path, nil)
	}
	s.do(s.owner, "GET", path, nil)
	s.do(s.owner, "DELETE", path, nil)
	s.do(s.owner, "POST", path+"rotate/", nil)
	made := s.do(s.owner, "POST", path, nil)
	s.do(s.owner, "POST", path, nil)
	s.do(s.owner, "GET", path, nil)
	key, _ := made.get("key").(string)
	secret, _ := made.get("secret").(string)
	try := func(about string, p person) {
		s.note("%s", about)
		s.do(p, "GET", api+"user/my-info/", nil)
	}
	try("right", person{Key: key, Secret: secret})
	try("right again", person{Key: key, Secret: secret})
	try("wrong secret", person{Key: key, Secret: "wrong"})
	try("wrong secret again", person{Key: key, Secret: "wrong"})
	try("wrong key", person{Key: "wrong", Secret: secret})
	try("only the key", person{Key: key})
	try("only the secret", person{Secret: secret})
	try("a good token and a bad key", person{Token: s.owner.Token, Key: key})
	try("a bad token and a good key", person{Token: "abc", Key: key, Secret: secret})
	s.do(person{Key: key, Secret: "wrong"}, "GET", api+"ping/", nil)
	turned := s.do(s.owner, "POST", path+"rotate/", nil)
	try("the old secret", person{Key: key, Secret: secret})
	secret, _ = turned.get("secret").(string)
	try("the new secret", person{Key: key, Secret: secret})
	s.do(person{Key: key, Secret: secret}, "POST", units, small("by-key"))
	s.sql(`UPDATE user_apicredential SET is_active = false`)
	try("switched off", person{Key: key, Secret: secret})
	s.sql(`UPDATE user_apicredential SET is_active = true`)
	s.sql(`UPDATE user_user SET is_active = false WHERE id = $1`, s.owner.ID)
	try("the user is inactive", person{Key: key, Secret: secret})
	s.sql(`UPDATE user_user SET is_active = true WHERE id = $1`, s.owner.ID)
	s.dump("user_apicredential")
	s.do(s.owner, "DELETE", path, nil)
	try("deleted", person{Key: key, Secret: secret})
	s.golden()
}

func TestCreateUnit(t *testing.T) {
	s := start(t)
	s.do(s.nobody, "POST", units, full)
	s.do(s.owner, "POST", units, full)
	s.do(s.nobody, "GET", units+"john-doe/", nil)
	s.do(s.owner, "POST", units, full)
	s.do(s.owner, "POST", units, small("minimal-unit"))
	s.note("the plan's limit")
	s.do(s.other, "POST", units, small("bobs"))
	s.do(s.other, "POST", units, small("bobs-second"))
	s.do(s.other, "POST", units, small("bobs"))
	s.do(s.other, "POST", units, `{}`)
	s.dump("pwb_pwbunit", "pwb_skill", "pwb_link", "pwb_language", "pwb_experienceunit", "pwb_educationunit", "pwb_portfolioitem", "pwb_portfolioitemlink",
		"pwb_certification", "pwb_award", "pwb_customsection", "pwb_customsectionitem", "pwb_photo", "pwb_pwbunitview")
	s.golden()
}

func TestUnitRules(t *testing.T) {
	s := start(t)
	post := func(body any) { s.do(s.admin, "POST", units, body) }
	for _, body := range []string{`{}`, `[]`, `"x"`, `5`, `null`, `{"unit_name": "", "first_name": "", "last_name": " ", "headline": "", "email": ""}`, `{"unit_name": null, "first_name": null, "last_name": null, "headline": null, "email": null, "phone": null, "location": null, "about": null, "template": null}`,
		`{"unit_name": true, "first_name": [], "last_name": {}, "headline": false, "email": 1, "template": 1}`} {
		post(body)
	}
	for i, extra := range []string{
		`"phone": ""`, `"phone": " "`, `"phone": 1234567890123456789012345`, `"phone": 1.50`, `"phone": 1e400`, `"phone": 1e22`, `"phone": 1E-7`, `"phone": 123456789012345680000.0`, `"phone": -0.0`, `"phone": "` + strings.Repeat("1", 33) + `"`, `"about": ""`, `"about": " x "`,
		`"about": "` + strings.Repeat("long ", 3000) + `"`, `"about": 5`, `"template": "classic"`, `"template": "Classic"`, `"template": ""`, `"template": null`, `"template": ["classic"]`, `"template": {"a": "b", "c": [1, 2.5, null, true]}`, `"template": "it's"`, `"unknown": 1`, `"owner": 1, "id": 77`,
		`"headline": "` + strings.Repeat("x", 121) + `"`, `"first_name": "` + strings.Repeat("ü", 63) + `"`, `"first_name": "` + strings.Repeat("x", 64) + `", "last_name": "` + strings.Repeat("x", 64) + `"`,
		`"unit_name": "with space"`, `"unit_name": "ümlaut"`, `"unit_name": "a.b"`, `"unit_name": "` + strings.Repeat("x", 51) + `"`, `"unit_name": "_-_"`, `"unit_name": 12345`,
		`"skills": null`, `"skills": {}`, `"skills": "x"`, `"skills": 5`, `"skills": [1]`, `"skills": [null]`, `"skills": [[]]`, `"skills": [{}]`, `"skills": [{"name": "ok"}, {}, {"name": "ok"}, {"name": ""}]`,
		`"skills": [{"name": "` + strings.Repeat("x", 101) + `", "category": "` + strings.Repeat("x", 101) + `", "level": "expert", "order": -1}]`,
		`"skills": [{"name": "a", "category": "", "level": "", "order": "7"}]`, `"skills": [{"name": "a", "order": 32768}]`, `"skills": [{"name": "a", "order": 1.0}]`, `"skills": [{"name": "a", "order": 1.5}]`, `"skills": [{"name": "a", "order": null}]`,
		`"skills": [{"name": "a", "order": "x"}, {"name": "a", "order": true}, {"name": "a", "order": []}, {"name": "a", "order": " 3 "}, {"name": "a", "order": "4.0"}, {"name": "a", "order": "1_0"}, {"name": "a", "order": ""}]`, `"skills": [{"name": "a", "order": 99999999999999999999999999}]`,
		`"skills": [{"name": "a", "order": " 3 "}, {"name": "b", "order": "4.00"}, {"name": "c", "order": "1_0"}, {"name": "d", "order": "+5"}, {"name": "e", "order": "٣"}]`,
		`"links": [{}]`, `"links": [{"name": "", "url": ""}]`, `"links": [{"name": null, "url": null}]`, `"languages": [{}]`, `"languages": [{"name": "x", "level": "Fluent"}, {"name": "x", "level": ""}, {"name": "x", "level": null}]`,
		`"experience_units": [{}]`, `"experience_units": [{"title": "t", "from_date": "2020-01-01", "to_date": "2020-01-01"}]`, `"experience_units": [{"title": "t", "from_date": "2020-01-01", "to_date": "2019-01-01"}, {"title": "t", "from_date": "2020-01-01", "to_date": "2021-01-01"}]`,
		`"experience_units": [{"title": "t", "from_date": "", "to_date": ""}]`, `"experience_units": [{"title": "t", "from_date": "01/02/2020", "to_date": "2020-13-01"}]`, `"experience_units": [{"title": "t", "from_date": "2020-1-2", "to_date": "20210203"}]`,
		`"experience_units": [{"title": "t", "from_date": 20200101, "to_date": true}]`, `"experience_units": [{"title": "t", "from_date": "2020-01-01T00:00:00Z"}]`, `"experience_units": [{"title": "t", "from_date": "2020-02-30"}]`, `"experience_units": [{"title": "t", "from_date": "0001-01-01", "to_date": "9999-12-31"}]`, `"experience_units": [{"title": "t", "from_date": "2020-W01-1"}]`, `"experience_units": [{"title": "t", "from_date": " 2020-01-01"}]`,
		`"education_units": [{}]`, `"education_units": [{"institution": "i", "from_date": "2020-01-01", "to_date": "2019-01-01", "degree": "", "image": "x", "id": 5}]`, `"education_units": [{"institution": "i", "from_date": "2020-01-01", "image": "x", "id": 5}]`,
		`"portfolio_items": [{}]`, `"portfolio_items": [{"title": "t", "id": "x", "date": "x", "links": [{}, {"name": "n", "url": "x"}]}]`, `"portfolio_items": [{"title": "t", "links": null}]`, `"portfolio_items": [{"title": "t", "id": null}]`, `"portfolio_items": [{"title": "t", "id": 0}, {"title": "u", "id": 12345, "links": []}]`, `"portfolio_items": [{"title": "t", "links": {"a": 1}}]`,
		`"certifications": [{}]`, `"certifications": [{"name": "n", "issuing_organization": "o", "issue_date": "2020-01-01", "expiry_date": "2020-01-01"}]`, `"certifications": [{"name": "n", "issuing_organization": "o", "credential_url": "", "credential_id": ""}]`, `"certifications": [{"name": "n", "issuing_organization": "o", "credential_url": "nope"}]`,
		`"awards": [{}]`, `"awards": [{"title": "t", "date": "x"}]`, `"custom_sections": [{}]`, `"custom_sections": [{"title": "t", "items": [{}]}, {"title": "t", "items": [{"title": "i", "url": "x"}, {"title": "i", "from_date": "2020-01-01", "to_date": "2019-01-01"}]}]`, `"custom_sections": [{"title": "t", "items": null}]`, `"custom_sections": [{"title": "t", "items": [{"title": "i", "url": "", "subtitle": ""}]}]`,
		`"email": "nope", "skills": [{}], "links": [{"name": "x", "url": "nope"}], "awards": 5`,
	} {
		name := fmt.Sprintf("unit-%d", i)
		if strings.HasPrefix(extra, `"unit_name"`) {
			post(small("x", extra))
			continue
		}
		post(small(name, extra))
	}
	s.note("addresses")
	for i, address := range []string{"http://localhost", "http://localhost:8000/x", "HTTP://EXAMPLE.COM", "example.com", "//example.com", "javascript:alert(1)", "mailto:a@b.com", "http://", "http://a", "http://a.b", "http://a.bc", "http://1.2.3.4", "http://1.2.3.256", "http://[::1]/x", "http://[::g]/",
		"http://user:pass@example.com/", "http://us er@example.com", "http://example.com/a b", "http://example.com/ü?q=ü#ü", "http://müller.de", "http://xn--mller-kva.de", "ftps://a.bc", "ws://a.bc", "http://example.com:99999/", "http://example.com:999999/", "http://-a.com", "http://a-.com", "http://a..com", "http://example.com.", "http://a_b.com", "http://example.com\n", " http://example.com ", "http://example.com/" + strings.Repeat("x", 200), "http://.com", "http://example.c", "http://example.123", "http://example.com?x", "http://example.com#x", "http:///x", "http://01.2.3.4"} {
		post(small(fmt.Sprintf("url-%d", i), fmt.Sprintf(`"links": [{"name": "x", "url": %q}]`, address)))
	}
	s.note("forms")
	base := []any{field{"first_name", "A"}, field{"last_name", "B"}, field{"headline", "H"}, field{"email", "a@b.com"}}
	post(form(append(base, field{"unit_name", "form-one"})))
	post(form(append(base, field{"unit_name", "form-two"}, field{"phone", ""}, field{"template", ""}, field{"skills[0]name", "Go"}, field{"skills[0]order", "3"}, field{"skills[1]name", "C"}, field{"portfolio_items[0]title", "P"}, field{"portfolio_items[0]links[0]name", "L"}, field{"portfolio_items[0]links[0]url", "http://a.bc"})))
	post(form(append(base, field{"unit_name", "form-three"}, field{"skills[0]order", "3"}, field{"links", "x"})))
	s.dump("pwb_skill", "pwb_link", "pwb_experienceunit", "pwb_educationunit", "pwb_portfolioitem", "pwb_certification", "pwb_award", "pwb_customsectionitem")
	s.golden()
}

func TestUpdateUnit(t *testing.T) {
	s := start(t)
	s.do(s.owner, "POST", units, full)
	path := units + "john-doe/"
	s.sql(`UPDATE pwb_portfolioitem SET image = 'image/upload/v1700000000/pwb_project_images/a.jpg' WHERE id = 1`)
	s.sql(`UPDATE pwb_certification SET image = 'image/upload/v1700000000/pwb_certification_images/b.png' WHERE id = 1`)
	s.sql(`INSERT INTO pwb_photo (image, is_main, pwb_unit_id) VALUES ('image/upload/v1700000000/PWBUnit_photos_pwb/c.jpg', false, 1), ('image/upload/f.jpg', true, 1), (NULL, false, 1)`)
	s.sql(`UPDATE pwb_pwbunit SET pdf_resume = 'raw/upload/v1700000000/PWBUnit_pdf_resumes/d.pdf'`)
	s.do(s.nobody, "GET", path, nil)
	s.do(s.owner, "PATCH", path, `{"first_name": "Updated", "unit_name": "ignored"}`)
	s.do(s.owner, "PATCH", path, `{"skills": []}`)
	s.do(s.owner, "PATCH", path, `{"skills": [{"name": "New"}], "links": [], "languages": [], "awards": [], "custom_sections": [{"title": "Only", "items": [{"title": "x"}]}]}`)
	s.do(s.owner, "PATCH", path, `{"portfolio_items": [{"id": 2, "title": "Second first", "order": 0, "links": [{"name": "n", "url": "http://a.bc"}]}, {"id": 1, "title": "First second"}]}`)
	s.do(s.owner, "PATCH", path, `{"portfolio_items": [{"id": 1, "title": "Kept", "category": null}, {"title": "New"}, {"id": 999, "title": "Unknown id"}]}`)
	s.do(s.owner, "PATCH", path, `{"portfolio_items": [{"id": 1, "title": "Twice"}, {"id": 1, "title": "Twice again", "links": [{"name": "n", "url": "http://a.bc"}]}]}`)
	s.do(s.owner, "PATCH", path, `{"certifications": [{"id": 1, "name": "Renamed", "issuing_organization": "Amazon"}, {"name": "Second", "issuing_organization": "O", "order": 5}]}`)
	s.do(s.owner, "PATCH", path, `{"certifications": []}`)
	s.do(s.owner, "PATCH", path, `{"education_units": [{"institution": "Other", "from_date": "2020-01-01"}], "experience_units": []}`)
	s.do(s.owner, "PATCH", path, `{}`)
	s.do(s.owner, "PATCH", path, `{"first_name": "", "skills": [{}]}`)
	s.do(s.owner, "PATCH", path, `[]`)
	s.do(s.owner, "PATCH", path, `{"skills": [{"level": "Expert"}]}`)
	s.do(s.owner, "PATCH", path, `{"experience_units": [{"title": "t", "from_date": "2020-01-01", "to_date": "2019-01-01"}]}`)
	s.do(s.owner, "PUT", path, `{"first_name": "Put", "last_name": "Updated", "headline": "Put headline", "email": "put@example.com", "skills": []}`)
	s.do(s.owner, "PUT", path, `{"first_name": "Put"}`)
	s.do(s.owner, "PUT", path, full)
	s.note("somebody else")
	for _, who := range []person{s.nobody, s.other, s.admin} {
		s.do(who, "PATCH", path, `{"first_name": "Hack"}`)
		s.do(who, "PUT", path, `{}`)
		s.do(who, "DELETE", path, nil)
	}
	s.do(s.owner, "PATCH", units+"missing/", `{}`)
	s.do(s.owner, "DELETE", units+"missing/", nil)
	s.do(s.owner, "POST", path, `{}`)
	s.note("another unit's rows can't be taken over")
	s.do(s.owner, "POST", units, small("second", `"portfolio_items": [{"title": "mine", "id": 1}], "certifications": [{"name": "c", "issuing_organization": "o", "id": 3}]`))
	s.do(s.nobody, "GET", path, nil)
	s.sql(`INSERT INTO pwb_pwbunitview ("timestamp", source, ip_hash, device_type, referrer, pwb_unit_id) VALUES (now(), 'web', '', '', '', 1)`)
	s.do(s.owner, "DELETE", path, nil)
	s.do(s.owner, "GET", path, nil)
	s.dump("pwb_pwbunit", "pwb_skill", "pwb_link", "pwb_language", "pwb_experienceunit", "pwb_educationunit", "pwb_portfolioitemlink", "pwb_award", "pwb_customsection", "pwb_customsectionitem", "pwb_photo", "pwb_pwbunitview")
	s.golden()
}

func TestListUnits(t *testing.T) {
	s := start(t)
	s.do(s.nobody, "GET", units, nil)
	s.do(s.owner, "GET", units, nil)
	for i := range 45 {
		s.sql(`INSERT INTO pwb_pwbunit (unit_name, first_name, last_name, headline, email, owner_id, template) VALUES ($1, 'F', 'L', 'H', 'e@x.com', $2, 'classic')`, fmt.Sprintf("unit-%02d", i), 1+i%2)
	}
	for _, query := range []string{"", "?page=2", "?page=3", "?page=last", "?page=0", "?page=-1", "?page=x", "?page=", "?page_size=5", "?page_size=5&page=2", "?page_size=5&page=5", "?page=2&page_size=5&x=y%20z", "?page_size=1000", "?page_size=0", "?page_size=-1", "?page_size=x", "?page_size=23", "?page=1&page=2", "?page=%202", "?page=99999999999999999999999"} {
		s.do(s.owner, "GET", units+query, nil)
	}
	s.do(s.owner, "PUT", units, `{}`)
	s.golden()
}

func TestUploads(t *testing.T) {
	s := start(t)
	s.sql(`INSERT INTO pwb_pwbunit (unit_name, first_name, last_name, headline, email, owner_id, template) VALUES ('mine', 'F', 'L', 'H', 'e@x.com', 1, 'classic'), ('bobs', 'F', 'L', 'H', 'e@x.com', 2, 'classic')`)
	s.sql(`INSERT INTO pwb_educationunit (institution, from_date, "order", pwb_unit_id) VALUES ('MIT', '2020-01-01', 0, 1), ('MIT', '2020-01-01', 0, 2)`)
	s.sql(`INSERT INTO pwb_portfolioitem (title, "order", pwb_unit_id) VALUES ('P', 0, 1), ('P', 0, 2)`)
	s.sql(`INSERT INTO pwb_certification (name, issuing_organization, "order", pwb_unit_id) VALUES ('C', 'O', 0, 1), ('C', 'O', 0, 2)`)
	good := file{"image", "a.png", "image/png", picture("png")}
	photos := units + "mine/photos/"
	bad := []form{{}, {field{"image", "text"}}, {file{"image", "a.txt", "text/plain", "x"}}, {file{"image", "a.png", "", picture("png")}}, {file{"image", "a.png", "image/png", "not a picture"}}, {file{"image", "a.png", "image/png", ""}},
		{file{"image", "a.png", "image/png", picture("png")[:50]}}, {file{"image", "a.png", "image/png", strings.Replace(picture("png"), "IDAT", "IDAX", 1)}}, {file{"image", "a.svg", "image/svg+xml", "<svg/>"}}, {file{"file", "a.png", "image/png", picture("png")}}, {file{"image", "a.jpg", "image/jpeg", picture("jpg")[:20]}}}
	s.do(s.owner, "GET", photos, nil)
	for _, body := range bad {
		s.do(s.owner, "POST", photos, body)
	}
	s.do(s.owner, "POST", photos, `{"image": "x"}`)
	s.do(s.owner, "POST", photos, raw{"application/x-www-form-urlencoded", "image=x"})
	s.do(s.owner, "POST", photos, form{good})
	s.do(s.owner, "POST", photos, form{good, field{"is_main", "true"}})
	s.do(s.owner, "POST", photos, form{file{"image", "b.jpg", "image/jpeg", picture("jpg")}, field{"is_main", "YES"}})
	s.do(s.owner, "POST", photos, form{file{"image", "ünicode name.gif", "image/gif", picture("gif")}, field{"is_main", "0"}})
	s.do(s.owner, "POST", photos, form{file{"image", "c.webp", "image/webp", picture("webp")}})
	s.do(s.owner, "POST", photos, form{file{"image", "really-a.bmp", "image/png", picture("bmp")}})
	s.do(s.owner, "GET", photos, nil)
	for _, body := range []string{`{"is_main": true}`, `{"is_main": "false"}`, `{"is_main": "nonsense"}`, `{"is_main": 1}`, `{"is_main": null}`, `{}`, `{"is_main": "true"}`} {
		s.do(s.owner, "PATCH", photos+"1/", body)
	}
	s.do(s.owner, "PATCH", photos+"1/", form{field{"is_main", "true"}})
	s.do(s.owner, "PATCH", photos+"99/", `{"is_main": true}`)
	s.do(s.owner, "GET", photos+"1/", nil)
	s.do(s.owner, "DELETE", photos+"2/", nil)
	s.do(s.owner, "DELETE", photos+"2/", nil)
	s.note("the résumé")
	pdf := units + "mine/pdf-resume/"
	for _, body := range []form{{}, {file{"file", "a.png", "image/png", picture("png")}}, {file{"file", "a.pdf", "application/pdf", "nope"}}, {file{"file", "a.pdf", "application/pdf", ""}}, {file{"file", "a.pdf", "application/pdf", "%PDF-1.4 minimal"}}} {
		s.do(s.owner, "POST", pdf, body)
	}
	s.do(s.nobody, "GET", units+"mine/", nil)
	s.do(s.owner, "GET", pdf, nil)
	s.do(s.owner, "DELETE", pdf, nil)
	s.do(s.owner, "DELETE", pdf, nil)
	for _, kind := range []string{"education-units", "portfolio-items", "certifications"} {
		s.note("%s", kind)
		path := units + "mine/" + kind + "/1/image/"
		for _, body := range bad[:6] {
			s.do(s.owner, "POST", path, body)
		}
		s.do(s.owner, "POST", path, form{good})
		s.do(s.owner, "DELETE", path, nil)
		s.do(s.owner, "POST", path, form{good})
		s.do(s.owner, "POST", units+"mine/"+kind+"/2/image/", form{good})
		s.do(s.owner, "GET", path, nil)
		for _, who := range []person{s.nobody, s.other} {
			s.do(who, "POST", path, form{good})
			s.do(who, "DELETE", path, nil)
		}
	}
	s.note("somebody else")
	for _, who := range []person{s.nobody, s.other, s.admin} {
		s.do(who, "GET", photos, nil)
		s.do(who, "POST", photos, form{good})
		s.do(who, "PATCH", photos+"1/", `{}`)
		s.do(who, "DELETE", photos+"1/", nil)
		s.do(who, "POST", pdf, form{})
		s.do(who, "DELETE", pdf, nil)
	}
	s.do(s.owner, "GET", units+"missing/photos/", nil)
	s.do(s.owner, "POST", units+"missing/pdf-resume/", form{})
	s.dump("pwb_photo", "pwb_pwbunit", "pwb_educationunit", "pwb_portfolioitem", "pwb_certification")
	s.golden()
}

func TestTracking(t *testing.T) {
	s := start(t)
	s.ip = fmt.Sprintf("203.0.113.%d", 1+time.Now().Nanosecond()%250)
	s.do(s.owner, "POST", units, small("mine"))
	track := units + "mine/track/"
	s.do(s.nobody, "POST", track, nil)
	for _, body := range []string{`{}`, `{"source": "web", "referrer": "https://www.Google.com/search?q=1"}`, `{"referrer": "http://news.example.org:8080/x"}`, `{"referrer": "no address"}`, `{"referrer": "https://user:pw@www.example.org/"}`,
		`{"referrer": "https://` + strings.Repeat("x", 150) + `.com/"}`, `{"referrer": ""}`, `{"referrer": null}`, `{`} {
		s.do(s.nobody, "POST", track, body)
	}
	s.do(s.nobody, "POST", track, `{}`, header{"Referer", "https://www.linkedin.com/feed/"})
	s.do(s.nobody, "POST", track, raw{"application/x-www-form-urlencoded", "referrer=https%3A%2F%2Fform.example.org%2F"})
	s.do(s.owner, "POST", track, `{}`)
	s.do(s.nobody, "GET", track, nil)
	s.do(s.nobody, "POST", units+"missing/track/", `{}`)
	for _, agent := range []string{"Googlebot/2.1", "curl/8.0", "HeadlessChrome/120", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148", "Mozilla/5.0 (iPad; CPU OS 17_0)", "Mozilla/5.0 (Linux; Android 14; Pixel) Mobile", "Mozilla/5.0 (Linux; Android 14; Tablet)", "Something", ""} {
		s.do(s.nobody, "POST", track, `{}`, header{"User-Agent", agent})
	}
	s.note("reads with an API key count")
	made := s.send(s.owner, "POST", api+"user/api-key/", nil)
	key, _ := made.get("key").(string)
	secret, _ := made.get("secret").(string)
	s.do(person{Key: key, Secret: secret}, "GET", units+"mine/", nil, header{"Referer", "https://site.example.org/me"})
	s.do(s.owner, "GET", units+"mine/", nil)
	s.do(s.nobody, "GET", units+"mine/", nil)
	s.do(person{Key: key, Secret: secret}, "GET", units+"mine/", nil, header{"User-Agent", "python-requests/2"})
	s.maskIP()
	s.dump("pwb_pwbunitview")
	s.golden()
}

// maskIP: the tests use another address in every run.
func (s *S) maskIP() {
	for _, table := range []string{"pwb_pwbunitview", "pwb_pwbunitengagement"} {
		s.sql(`UPDATE `+table+` SET ip_hash = 'sha256 of the visitor''s address' WHERE ip_hash = encode(sha256($1), 'hex')`, []byte(s.ip))
	}
}

const visit = `{"session_id": "s-1", "referrer": "https://www.google.com/", "page_url": "http://localhost/cv/mine", "time_on_page": 45, "scroll_depth": 80, "screen_width": 1440, "screen_height": 900, "viewport_width": 1200, "viewport_height": 800,
 "language": "en-US", "timezone": "Europe/Kyiv", "color_scheme": "dark", "connection_type": "4g", "pdf_downloaded": true, "email_clicked": false, "phone_clicked": false, "links_clicked": ["GitHub", "Download CV"], "sections_viewed": ["about", "skills"]}`

func TestEngagement(t *testing.T) {
	s := start(t)
	s.do(s.owner, "POST", units, small("mine"))
	path := units + "mine/track-engagement/"
	same := fmt.Sprintf("198.51.100.%d", 1+time.Now().Nanosecond()%250)
	send := func(body any, headers ...header) {
		s.ip = ""
		if body, ok := body.(string); ok && strings.HasPrefix(body, "+") {
			s.ip = same
		}
		s.do(s.nobody, "POST", path, body, headers...)
	}
	s.ip = same
	s.do(s.nobody, "POST", path, visit)
	s.ip = ""
	for _, body := range []string{`{"time_on_page": -1, "scroll_depth": 101, "screen_width": 10001, "screen_height": "x", "viewport_width": 1.5, "viewport_height": null}`,
		`{"session_id": "` + strings.Repeat("x", 65) + `", "referrer": "` + strings.Repeat("x", 201) + `", "page_url": "` + strings.Repeat("x", 501) + `", "language": "` + strings.Repeat("x", 21) + `", "timezone": "` + strings.Repeat("x", 61) + `", "color_scheme": "blue", "connection_type": "5g"}`,
		`{"session_id": null, "color_scheme": null, "pdf_downloaded": null, "links_clicked": null, "sections_viewed": "x"}`, `{"pdf_downloaded": "maybe", "email_clicked": 2, "phone_clicked": []}`, `{"links_clicked": ["", 5, null, "` + strings.Repeat("x", 101) + `", ["a"]], "sections_viewed": {"a": 1}}`,
		`{"links_clicked": ["1","2","3","4","5","6","7","8","9","10","11","12","13","14","15","16","17","18","19","20","21"]}`, `[]`, `5`, `{`} {
		send(body)
	}
	s.do(s.nobody, "POST", units+"missing/track-engagement/", visit)
	s.do(s.nobody, "GET", path, nil)
	send(visit, header{"User-Agent", "HeadlessChrome"})
	send(`{"pdf_downloaded": "maybe"}`, header{"User-Agent", "HeadlessChrome"})
	s.dump("pwb_pwbunitengagement")
	s.sql(`TRUNCATE pwb_pwbunitengagement RESTART IDENTITY`)
	s.ip = same
	for _, body := range []any{`{}`, visit, strings.Replace(visit, `45`, `99`, 1), strings.Replace(visit, `s-1`, `s-2`, 1), `{"session_id": "s-2"}`, `{"pdf_downloaded": "yes", "email_clicked": "on", "phone_clicked": 1, "time_on_page": "12", "links_clicked": [" a ", 5, 1.5], "screen_width": 0}`, `{"session_id": " s-3 ", "referrer": " "}`,
		form{field{"session_id", "form"}, field{"time_on_page", ""}, field{"links_clicked", "a"}, field{"links_clicked", "b"}, field{"pdf_downloaded", "true"}}} {
		s.do(s.nobody, "POST", path, body, header{"Referer", "https://www.linkedin.com/feed/"})
	}
	s.maskIP()
	s.dump("pwb_pwbunitengagement")
	s.golden()
}

var (
	counts = regexp.MustCompile(`"(by_device|by_color_scheme|by_connection)":\{([^{}]*)\}`)
	ranks  = regexp.MustCompile(`"(top_referrers|by_language|by_timezone)":\[\{(.*?)\}\]`)
	number = regexp.MustCompile(`\d+$`)
)

// anyOrder sorts what the Django version left to the database: the keys of some objects, and
// entries with the same count.
func anyOrder(body string) string {
	body = counts.ReplaceAllStringFunc(body, func(found string) string {
		m := counts.FindStringSubmatch(found)
		pairs := strings.Split(m[2], ",")
		sort.Strings(pairs)
		return `"` + m[1] + `":{` + strings.Join(pairs, ",") + `}`
	})
	return ranks.ReplaceAllStringFunc(body, func(found string) string {
		m := ranks.FindStringSubmatch(found)
		items := strings.Split(m[2], "},{")
		start := 0
		for i := range items {
			if i+1 == len(items) || number.FindString(items[i]) != number.FindString(items[i+1]) {
				sort.Strings(items[start : i+1])
				start = i + 1
			}
		}
		return `"` + m[1] + `":[{` + strings.Join(items, "},{") + `}]`
	})
}

// hours before today's start for a row of the statistics. A period ends N times 24 hours ago, at
// some time of its last day: no row is on such a day, so the result doesn't depend on the hour.
func hours(h float64) float64 {
	for _, days := range []float64{7, 9, 30, 90, 365} {
		if h > (days-1)*24 && h < days*24 {
			return h - 24
		}
	}
	return h
}

func TestAnalytics(t *testing.T) {
	s := start(t)
	s.do(s.owner, "POST", units, small("mine"))
	s.do(s.owner, "POST", units, small("quiet"))
	path := units + "mine/analytics/"
	s.fix = anyOrder
	for i := range 400 {
		s.sql(`INSERT INTO pwb_pwbunitview ("timestamp", source, ip_hash, device_type, referrer, pwb_unit_id) VALUES (date_trunc('day', now()) - $1::float8 * interval '1 hour', $2, $3, $4, $5, 1)`,
			hours(float64(i)*2.6+1), []string{"web", "web", "api"}[i%3], []string{"", "a", "b", "c", "d"}[i%5], []string{"desktop", "mobile", "tablet", ""}[i%7%4], []string{"", "google.com", "linkedin.com", "x.com", ""}[i%11%5])
	}
	for i := range 150 {
		var width, seconds, depth any = 1000 + i%7*100, i % 13, i % 101
		if i%9 == 0 {
			width, seconds = nil, nil
		}
		s.sql(`INSERT INTO pwb_pwbunitengagement ("timestamp", session_id, ip_hash, device_type, referrer, page_url, time_on_page, scroll_depth, screen_width, screen_height, language, timezone, color_scheme, connection_type, pdf_downloaded, email_clicked, phone_clicked, links_clicked, sections_viewed, pwb_unit_id)
			VALUES (date_trunc('day', now()) - $1::float8 * interval '1 hour', '', '', 'desktop', '', '', $2::int, $3::int, $4::int, $5::int, $6, $7, $8, $9, $10, $11, $12, $13::jsonb, $14::jsonb, 1)`,
			hours(float64(i)*5.3+1), seconds, depth, width, 700+i%3*50, []string{"en-US", "de", "", "uk"}[i%10%4], []string{"Europe/Kyiv", "UTC", "", "America/New_York"}[i%11%4], []string{"dark", "light", "", "dark"}[i%9%4], []string{"4g", "3g", "", "unknown"}[i%7%4],
			i%4 == 0, i%5 == 0, i%6 == 0, []string{`["GitHub", "LinkedIn"]`, `[]`, `["Mail"]`, `["GitHub"]`, `["a", "b", "c", "d", "e", "f", "g", "h", "i"]`}[i%12%5], []string{`["about", "skills"]`, `["about"]`, `["experience", "about"]`, `{"a": 1}`, `[]`}[i%8%5])
	}
	for _, query := range []string{"", "?period=7", "?period=90", "?period=365", "?period=1", "?period=1000", "?period=x", "?period=", "?period=7.5", "?period=+9", "?period=-5"} {
		a := s.do(s.owner, "GET", path+query, nil)
		_ = a
	}
	s.do(s.owner, "GET", units+"quiet/analytics/", nil)
	s.do(s.nobody, "GET", path, nil)
	s.do(s.other, "GET", path, nil)
	s.do(s.owner, "GET", units+"missing/analytics/", nil)
	s.do(s.owner, "POST", path, nil)
	// The days in the answers are relative to today.
	text := s.out.String()
	today := time.Now().UTC()
	for i := range 366 {
		text = strings.ReplaceAll(text, today.AddDate(0, 0, -i).Format("2006-01-02"), fmt.Sprintf("<today - %d>", i))
	}
	s.out.Reset()
	s.out.WriteString(text)
	s.golden()
}

func TestTeammates(t *testing.T) {
	s := start(t)
	path := api + "teammates/"
	s.do(s.nobody, "GET", path, nil)
	s.sql(`INSERT INTO team_projectrole (name) VALUES ('Backend'), ('Design')`)
	s.sql(`INSERT INTO team_teammate (first_name, last_name, email, story, date_of_birth, photo) VALUES ('Ann', 'One', 'ann@example.com', 'A story', '1990-01-02', 'image/upload/v1700000000/teammates/a.jpg'), ('Ben', 'Two', 'ben@example.com', NULL, NULL, NULL)`)
	s.sql(`INSERT INTO team_teammate_project_roles (teammate_id, projectrole_id) VALUES (1, 1), (1, 2)`)
	s.sql(`INSERT INTO team_link (name, link, teammate_id) VALUES ('GitHub', 'https://github.com/x', 1), ('None', NULL, 1)`)
	s.do(s.nobody, "GET", path, nil)
	for _, id := range []string{"1", "2", "3", "x", "01"} {
		s.do(s.nobody, "GET", path+id+"/", nil)
	}
	for _, who := range []person{s.nobody, s.owner, s.admin} {
		s.do(who, "POST", path, `{}`)
		s.do(who, "DELETE", path+"1/", nil)
	}
	s.golden()
}

func TestLimits(t *testing.T) {
	s := start(t)
	fixed := func() {
		s.ip = fmt.Sprintf("192.0.%d.%d", time.Now().Nanosecond()/1000%250, time.Now().Nanosecond()%250)
	}
	many := func(n int, about string, one func() answer) {
		fixed()
		counts := map[int]int{}
		var last answer
		for range n {
			last = one()
			counts[last.Status]++
		}
		fmt.Fprintf(&s.out, "=== %d × %s: %v\n    %s\n    Retry-After: %t\n\n", n, about, counts, last.Body, last.Header.Get("Retry-After") != "")
	}
	many(22, "token", func() answer { return s.send(s.nobody, "POST", api+"token/", `{}`) })
	many(12, "register", func() answer { return s.send(s.nobody, "POST", api+"user/register/", `{}`) })
	many(3, "admin register, the same counter", func() answer { return s.send(s.nobody, "POST", api+"admin/register/", `{}`) })
	many(122, "track", func() answer { return s.send(s.nobody, "POST", units+"x/track/", `{}`) })
	many(62, "engagement", func() answer { return s.send(s.nobody, "POST", units+"x/track-engagement/", `{}`) })
	many(130, "track, signed in", func() answer { return s.send(s.owner, "POST", units+"x/track/", `{}`) })
	many(100, "refresh", func() answer { return s.send(s.nobody, "POST", api+"token/refresh/", `{}`) })
	s.golden()
}
