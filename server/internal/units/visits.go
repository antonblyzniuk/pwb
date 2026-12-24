package units

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5"

	"pwb/internal/core"
)

// device guesses what the visitor holds in the hand. Programs are "bot" and aren't counted.
func device(agent string) string {
	agent = strings.ToLower(agent)
	for _, d := range []struct {
		name  string
		words []string
	}{
		{"bot", []string{"bot", "crawl", "spider", "slurp", "mediapartners", "lighthouse", "pagespeed", "headless", "python-requests", "curl/", "wget/"}},
		{"tablet", []string{"ipad", "tablet", "kindle", "playbook", "silk"}},
		{"mobile", []string{"mobile", "android", "iphone", "ipod", "windows phone", "blackberry", "opera mini"}},
	} {
		for _, word := range d.words {
			if strings.Contains(agent, word) {
				return d.name
			}
		}
	}
	return "desktop"
}

// domain is the website in a link: "https://www.Example.org/x" gives "example.org".
func domain(link string) string {
	link = strings.TrimLeftFunc(link, func(r rune) bool { return r <= ' ' })
	link = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(link)
	if scheme, rest, ok := strings.Cut(link, ":"); ok && isScheme(scheme) {
		link = rest
	}
	host, ok := strings.CutPrefix(link, "//")
	if !ok {
		return ""
	}
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if strings.ContainsAny(host, "[]") && !bracketed(host) {
		return ""
	}
	return core.Printable(core.Cut(strings.TrimPrefix(strings.ToLower(strings.ReplaceAll(host, "İ", "i̇")), "www."), 100))
}

// bracketed: "[::1]" or "[::1]:80", maybe after "user@".
func bracketed(host string) bool {
	host = host[strings.LastIndexByte(host, '@')+1:]
	inner, port, ok := strings.Cut(strings.TrimPrefix(host, "["), "]")
	ip, err := netip.ParseAddr(inner)
	return host[:min(1, len(host))] == "[" && ok && (port == "" || port[0] == ':') && err == nil && ip.Is6()
}

func isScheme(s string) bool {
	for i, r := range s {
		letter := r|0x20 >= 'a' && r|0x20 <= 'z'
		if !letter && (i == 0 || (r < '0' || r > '9') && r != '+' && r != '-' && r != '.') {
			return false
		}
	}
	return s != ""
}

type visit struct{ device, ip, referrer string }

// newVisit describes who is asking. The page can say itself where the visitor came from.
func newVisit(r *core.Request, referrer string) visit {
	if referrer == "" {
		referrer = r.Referer()
	}
	v := visit{device: device(r.UserAgent()), referrer: domain(referrer)}
	if ip := r.App.VisitorIP(r.Request); ip != "" {
		sum := sha256.Sum256([]byte(ip))
		v.ip = hex.EncodeToString(sum[:])
	}
	return v
}

// queue stores a view of the CV with this name, if there is one.
func (v visit) queue(b *pgx.Batch, name, source string) {
	b.Queue(`INSERT INTO pwb_pwbunitview (timestamp, source, ip_hash, device_type, referrer, pwb_unit_id)
		SELECT clock_timestamp(), $2, $3, $4, $5, id FROM pwb_pwbunit WHERE unit_name = $1`, name, source, v.ip, v.device, v.referrer)
}

// track counts a visit of the website's page.
func track(r *core.Request) error {
	in, wrong := r.Input(core.TakesAll)
	var from any
	switch in := in.(type) {
	case *core.Dict:
		from = in.Values["referrer"]
	case *core.Form:
		from = in.Get("referrer")
	default:
		if wrong == nil {
			_, problem := core.Validate(nil, in, true)
			wrong = core.Invalid(*problem)
		}
	}
	referrer, isText := from.(string)
	switch v := from.(type) { // an empty list or object says nothing, like 0
	case []any:
		if len(v) == 0 {
			from = nil
		}
	case *core.Dict:
		if len(v.Keys) == 0 {
			from = nil
		}
	}
	switch from {
	case nil, false, 0.0, core.Int("0"):
	default:
		if !isText {
			referrer = " " // something, but no address
		}
	}
	v := newVisit(r, referrer)
	if wrong != nil || v.device == "bot" {
		var there bool
		if err := r.App.DB.QueryRow(r.Ctx(), `SELECT EXISTS (SELECT 1 FROM pwb_pwbunit WHERE unit_name = $1)`, r.Param(0)).Scan(&there); err != nil {
			return err
		}
		if !there {
			return core.NotFound("PWBUnit")
		}
		if wrong != nil {
			return wrong
		}
		return r.NoContent()
	}
	b := &pgx.Batch{}
	v.queue(b, r.Param(0), "web")
	results := r.App.DB.SendBatch(r.Ctx(), b)
	done, err := results.Exec()
	if err2 := results.Close(); err == nil {
		err = err2
	}
	if err != nil && !core.Violates(err, "23503") {
		return err
	}
	if err != nil || done.RowsAffected() == 0 {
		return core.NotFound("PWBUnit")
	}
	return r.NoContent()
}

func optionalText(name string, max int) core.Field {
	return core.Field{Name: name, Blank: true, Max: max, Default: ""}
}

func upTo(name string, max int64) core.Field {
	return core.Field{Name: name, Kind: core.Number, Null: true, High: max}
}

func flag(name string) core.Field { return core.Field{Name: name, Kind: core.Boolean, Default: false} }

// engagement is what a page tells about a visit. Everything is optional.
var engagement = []core.Field{
	optionalText("session_id", 64), optionalText("referrer", 200), optionalText("page_url", 500),
	upTo("time_on_page", 86400), upTo("scroll_depth", 100),
	upTo("screen_width", 10000), upTo("screen_height", 10000), upTo("viewport_width", 10000), upTo("viewport_height", 10000),
	optionalText("language", 20), optionalText("timezone", 60),
	{Name: "color_scheme", Kind: core.Choice, Blank: true, Default: "", Choices: []string{"dark", "light", "unknown", ""}},
	{Name: "connection_type", Kind: core.Choice, Blank: true, Default: "", Choices: []string{"4g", "3g", "2g", "slow-2g", "unknown", ""}},
	flag("pdf_downloaded"), flag("email_clicked"), flag("phone_clicked"),
	{Name: "links_clicked", Kind: core.Texts, ItemMax: 100, Max: 20, Default: []string{}},
	{Name: "sections_viewed", Kind: core.Texts, ItemMax: 50, Max: 20, Default: []string{}},
}

func trackEngagement(r *core.Request) error {
	var unit int64
	err := r.App.DB.QueryRow(r.Ctx(), `SELECT id FROM pwb_pwbunit WHERE unit_name = $1`, r.Param(0)).Scan(&unit)
	if core.NoRows(err) {
		return core.NotFound("PWBUnit")
	}
	if err != nil {
		return err
	}
	// Browsers deliver a closing page's data to another website only as plain text.
	in, err := r.Input(core.TakesText)
	if err != nil {
		return err
	}
	d, wrong := core.Validate(engagement, in, false)
	if wrong != nil {
		return core.Invalid(*wrong)
	}
	v := newVisit(r, "")
	if v.device == "bot" {
		return r.NoContent()
	}
	if said := d.Values["referrer"].(string); said != "" {
		v.referrer = said
	}
	session := d.Values["session_id"].(string)
	args := []any{unit, session, v.ip, v.device, v.referrer}
	for _, field := range engagement[2:] {
		value := d.Values[field.Name]
		if n, ok := value.(int64); ok {
			value = int32(n)
		}
		args = append(args, value)
	}
	const columns = `ip_hash, device_type, referrer, page_url, time_on_page, scroll_depth, screen_width, screen_height, viewport_width, viewport_height,
		language, timezone, color_scheme, connection_type, pdf_downloaded, email_clicked, phone_clicked, links_clicked, sections_viewed`
	const values = `$3, $4, $5, $6, $7::int, $8::smallint, $9::smallint, $10::smallint, $11::smallint, $12::smallint, $13, $14, $15, $16, $17, $18, $19, to_jsonb($20::text[]), to_jsonb($21::text[])`
	b := &pgx.Batch{}
	if session == "" {
		b.Queue(`INSERT INTO pwb_pwbunitengagement (pwb_unit_id, session_id, timestamp, `+columns+`) VALUES ($1, $2, clock_timestamp(), `+values+`)`, args...)
	} else {
		// A page reports the same visit more than once; the last report counts. Reports of one visit
		// take turns, so there is one row. (Old data may have two: the newest one is changed.)
		b.Queue(`SELECT pg_advisory_xact_lock(hashtextextended($2, $1))`, unit, session)
		b.Queue(`WITH changed AS (UPDATE pwb_pwbunitengagement SET (`+columns+`) = (`+values+`)
				WHERE id = (SELECT id FROM pwb_pwbunitengagement WHERE pwb_unit_id = $1 AND session_id = $2 AND session_id <> '' ORDER BY id DESC LIMIT 1) RETURNING 1)
			INSERT INTO pwb_pwbunitengagement (pwb_unit_id, session_id, timestamp, `+columns+`) SELECT $1, $2, clock_timestamp(), `+values+` WHERE NOT EXISTS (SELECT 1 FROM changed)`, args...)
	}
	err = r.App.DB.SendBatch(r.Ctx(), b).Close()
	if core.Violates(err, "23503") {
		return core.NotFound("PWBUnit")
	}
	if err != nil {
		return err
	}
	return r.NoContent()
}
