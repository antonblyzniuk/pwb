package tests

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
)

// What this program does differently from the Django version, on purpose. The owner agreed to these.

func mine(t *testing.T) *S {
	if os.Getenv("PWB_TEST_URL") != "" {
		t.Skip("only true for this program")
	}
	return start(t)
}

func (s *S) want(a answer, status int, parts ...string) {
	s.t.Helper()
	if a.Status != status {
		s.t.Errorf("status %d instead of %d: %s", a.Status, status, clip(a.Body))
	}
	for _, part := range parts {
		if !strings.Contains(a.Body, part) {
			s.t.Errorf("%q is missing in %s", part, clip(a.Body))
		}
	}
}

func TestTrackerDataArrives(t *testing.T) {
	s := mine(t)
	s.want(s.send(s.owner, "POST", units, small("mine")), 201)
	path := units + "mine/track-engagement/"
	a := s.send(s.nobody, "POST", path, raw{"text/plain;charset=UTF-8", `{"session_id": "s", "time_on_page": 7}`}, header{"Origin", "https://elsewhere.example"})
	s.want(a, 204)
	if n := s.count(`SELECT count(*) FROM pwb_pwbunitengagement WHERE time_on_page = 7`); n != 1 {
		t.Errorf("%d rows", n)
	}
	s.want(s.send(s.nobody, "POST", path, raw{"text/plain", `nonsense`}), 400, "JSON parse error")
	s.want(s.send(s.owner, "PATCH", units+"mine/", raw{"text/plain", `{}`}), 415) // nowhere else
	script := s.send(s.nobody, "GET", "/static/pwb-tracker.js", nil)
	s.want(script, 200, "navigator.sendBeacon(endpoint, payload)")
	if script.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Error("other websites can't load the script")
	}
}

func TestEducationKeepsItsImage(t *testing.T) {
	s := mine(t)
	s.want(s.send(s.owner, "POST", units, small("mine", `"education_units": [{"institution": "MIT", "from_date": "2020-01-01"}, {"institution": "ETH", "from_date": "2021-01-01"}]`)), 201)
	s.sql(`UPDATE pwb_educationunit SET image = 'image/upload/v1/x' WHERE id = 1`)
	// The order changes, one is changed, one is new.
	a := s.send(s.owner, "PATCH", units+"mine/", `{"education_units": [{"institution": "New", "from_date": "2022-01-01"}, {"id": 1, "institution": "MIT 2", "from_date": "2020-01-01"}]}`)
	s.want(a, 200, "image/upload")
	if n := s.count(`SELECT count(*) FROM pwb_educationunit WHERE id = 1 AND institution = 'MIT 2' AND image = 'image/upload/v1/x'`); n != 1 {
		t.Error("the image is lost")
	}
	if n := s.count(`SELECT count(*) FROM pwb_educationunit`); n != 2 {
		t.Errorf("%d rows", n)
	}
}

func TestLimitsUseTheRealAddress(t *testing.T) {
	s := mine(t)
	s.ip = "198.51.100.7"
	blocked := 0
	for i := range 22 { // the proxy adds the real address at the end; what comes before is the caller's invention
		a := s.send(s.nobody, "POST", api+"token/", `{"email": "nobody@example.com"}`, header{"X-Forwarded-For", fmt.Sprintf("10.0.0.%d, 198.51.100.7", i)})
		if a.Status == http.StatusTooManyRequests {
			blocked++
		}
	}
	if blocked != 2 {
		t.Errorf("%d of 22 were blocked, not 2", blocked)
	}
	blocked = 0
	for i := range 22 { // one household has 2^64 addresses
		s.ip = fmt.Sprintf("2001:db8:1:2::%x", i+1)
		if s.send(s.nobody, "POST", api+"token/", `{"email": "nobody@example.com"}`).Status == http.StatusTooManyRequests {
			blocked++
		}
	}
	if blocked != 2 {
		t.Errorf("%d of 22 with IPv6 were blocked, not 2", blocked)
	}
	s.ip = "198.51.100.8"
	s.want(s.send(s.nobody, "POST", api+"token/", `{"email": "nobody@example.com"}`), 400)
}

func TestNoMoreErrors(t *testing.T) {
	s := mine(t)
	s.want(s.send(s.owner, "POST", units, small("mine")), 201)
	s.want(s.send(s.nobody, "POST", units+"mine/track/", `[]`), 400, "Expected a dictionary")
	s.sql(`INSERT INTO pwb_photo (image, is_main, pwb_unit_id) VALUES ('image/upload/v1/x', false, 1)`)
	s.want(s.send(s.owner, "PATCH", units+"mine/photos/1/", `[]`), 400, "Expected a dictionary")
	s.want(s.send(s.owner, "PATCH", units+"mine/", `{"experience_units": [{"title": "x"}]}`), 400, `{"experience_units":[{"from_date":["This field is required."]}]}`)
	// Two rows of one visit, as the old version could leave them: the newest one is changed.
	for range 2 {
		s.sql(`INSERT INTO pwb_pwbunitengagement (pwb_unit_id, session_id, timestamp, ip_hash, device_type, referrer, page_url, language, timezone, color_scheme, connection_type,
			pdf_downloaded, email_clicked, phone_clicked, links_clicked, sections_viewed) VALUES (1, 'twice', now(), '', '', '', '', '', '', '', '', false, false, false, '[]', '[]')`)
	}
	s.want(s.send(s.nobody, "POST", units+"mine/track-engagement/", `{"session_id": "twice", "scroll_depth": 50}`), 204)
	if n := s.count(`SELECT count(*) FROM pwb_pwbunitengagement WHERE (id = 2) = (scroll_depth IS NOT NULL)`); n != 2 {
		t.Error("the wrong row was changed")
	}
}

// DRF's extras are gone: they aren't documented and nobody uses them.
func TestDroppedExtras(t *testing.T) {
	s := mine(t)
	s.want(s.send(s.nobody, "GET", api, nil), 404)
	s.want(s.send(s.nobody, "GET", api+"ping.json", nil), 404)
	s.want(s.send(s.nobody, "GET", api+"ping/?format=api", nil), 200, `{"ping":"pong"}`)
	s.want(s.send(s.nobody, "GET", api+"ping/", nil, header{"Accept", "text/html"}), 200, `{"ping":"pong"}`)
}

// --- at the same time ---------------------------------------------------------------------------------------

func (s *S) together(n int, do func(i int) answer) map[int]int {
	var wg sync.WaitGroup
	var lock sync.Mutex
	statuses := map[int]int{}
	for i := range n {
		wg.Go(func() {
			a := do(i)
			lock.Lock()
			defer lock.Unlock()
			statuses[a.Status]++
			if a.Status >= 500 {
				s.t.Errorf("status %d: %s", a.Status, a.Body)
			}
		})
	}
	wg.Wait()
	return statuses
}

func TestAtTheSameTime(t *testing.T) {
	s := mine(t)
	got := s.together(20, func(i int) answer { return s.send(s.other, "POST", units, small(fmt.Sprintf("free-%d", i))) })
	if got[201] != 1 || got[403] != 19 {
		t.Errorf("one CV is allowed, answers: %v", got)
	}
	got = s.together(20, func(i int) answer { return s.send(s.admin, "POST", units, small("same", `"skills": [{"name": "Go"}]`)) })
	if got[201] != 1 || got[400] != 19 {
		t.Errorf("one name, one CV: %v", got)
	}
	s.want(s.send(s.owner, "POST", units, full), 201)
	id := s.count(`SELECT id FROM pwb_pwbunit WHERE owner_id = $1`, s.owner.ID)
	path := units + "john-doe/"
	before := s.send(s.nobody, "GET", path, nil)
	list := s.count(`SELECT count(*) FROM pwb_skill WHERE pwb_unit_id = $1`, id)
	s.together(30, func(i int) answer {
		switch i % 3 {
		case 0:
			return s.send(s.owner, "PUT", path, strings.Replace(full, `"unit_name"`, `"x"`, 1))
		case 1:
			return s.send(s.owner, "PATCH", path, `{"about": "x"}`)
		}
		return s.send(s.nobody, "GET", path, nil)
	})
	if n := s.count(`SELECT count(*) FROM pwb_skill WHERE pwb_unit_id = $1`, id); n != list || before.Status != 200 {
		t.Errorf("%d skills after saving at once, %d before", n, list)
	}
	for range 6 {
		s.sql(`INSERT INTO pwb_photo (image, is_main, pwb_unit_id) VALUES ('image/upload/v1/x', false, $1)`, id)
	}
	first := s.count(`SELECT min(id) FROM pwb_photo WHERE pwb_unit_id = $1`, id)
	s.together(24, func(i int) answer {
		return s.send(s.owner, "PATCH", fmt.Sprintf("%sphotos/%d/", path, first+i%6), `{"is_main": true}`)
	})
	if n := s.count(`SELECT count(*) FROM pwb_photo WHERE is_main AND pwb_unit_id = $1`, id); n != 1 {
		t.Errorf("%d main photos", n)
	}
	got = s.together(40, func(i int) answer {
		return s.send(s.nobody, "POST", path+"track-engagement/", fmt.Sprintf(`{"session_id": "s%d", "scroll_depth": %d}`, i%2, i))
	})
	if n := s.count(`SELECT count(*) FROM pwb_pwbunitengagement`); n != 2 || got[204] != 40 {
		t.Errorf("%d rows for two visits, answers %v", n, got)
	}
	// A CV is deleted while it is being used.
	got = s.together(30, func(i int) answer {
		switch i % 5 {
		case 0:
			return s.send(s.owner, "DELETE", path, nil)
		case 1:
			return s.send(s.nobody, "POST", path+"track-engagement/", `{"session_id": "z"}`)
		case 2:
			return s.send(s.nobody, "POST", path+"track/", `{}`)
		case 3:
			return s.send(s.owner, "PATCH", path, `{"skills": [{"name": "late"}]}`)
		}
		return s.send(s.nobody, "GET", path, nil)
	})
	if n := s.count(`SELECT count(*) FROM pwb_pwbunit WHERE id = $1`, id); n != 0 {
		t.Errorf("not deleted: %v", got)
	}
}

func TestKeyChangesWhileInUse(t *testing.T) {
	s := mine(t)
	a := s.send(s.owner, "POST", api+"user/api-key/", nil)
	s.want(a, 201)
	who := func(a answer) person {
		return person{Key: fmt.Sprint(a.get("key")), Secret: fmt.Sprint(a.get("secret"))}
	}
	old := who(a)
	s.want(s.send(old, "GET", units, nil), 200)
	got := s.together(20, func(i int) answer {
		if i == 10 {
			a = s.send(s.owner, "POST", api+"user/api-key/rotate/", nil)
			return a
		}
		return s.send(old, "GET", units, nil)
	})
	if got[200]+got[201]+got[401]+got[403] != 20 {
		t.Errorf("answers %v", got)
	}
	if s.send(old, "GET", units, nil).Status == 200 {
		t.Error("the old key still works")
	}
	s.want(s.send(who(a), "GET", units, nil), 200)
}
