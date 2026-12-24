package units

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"pwb/internal/core"
)

func Register(a *core.App) {
	a.Handle(core.Route{Path: "pwbunits/", Get: listUnits, Post: createUnit})
	a.Handle(core.Route{Path: "pwbunits/{name}/", Get: getUnit, Put: replaceUnit, Patch: changeUnit, Delete: removeUnit, OpenReads: true})
	a.Handle(core.Route{Path: "pwbunits/{name:slug}/photos/", Get: listPhotos, Post: addPhoto})
	a.Handle(core.Route{Path: "pwbunits/{name:slug}/photos/{id:int}/", Patch: changePhoto, Delete: removePhoto})
	a.Handle(core.Route{Path: "pwbunits/{name:slug}/pdf-resume/", Post: addPDF, Delete: removePDF})
	for _, p := range pictures {
		a.Handle(core.Route{Path: "pwbunits/{name:slug}/" + p.path + "/{id:int}/image/", Post: p.add, Delete: p.remove})
	}
	a.Handle(core.Route{Path: "pwbunits/{name:slug}/track/", Post: track, Open: true, Limit: &core.Limit{Name: "track_view", PerHour: 120}})
	a.Handle(core.Route{Path: "pwbunits/{name:slug}/track-engagement/", Post: trackEngagement, Open: true, Limit: &core.Limit{Name: "track_engagement", PerHour: 60}})
	a.Handle(core.Route{Path: "pwbunits/{name:slug}/analytics/", Get: analytics})
}

// owned finds the CV in the address. It must belong to whoever is asking.
func owned(r *core.Request) (int64, error) {
	var id, owner int64
	err := r.App.DB.QueryRow(r.Ctx(), `SELECT id, owner_id FROM pwb_pwbunit WHERE unit_name = $1`, core.Printable(r.Param(0))).Scan(&id, &owner)
	switch {
	case core.NoRows(err):
		return 0, core.NotFound("PWBUnit")
	case err != nil:
		return 0, err
	case owner != r.User.ID:
		return 0, core.ErrForbidden
	}
	return id, nil
}

// Load reads a CV by its name.
func Load(r *http.Request, a *core.App, name string) (*Unit, error) {
	return scanUnit(a.DB.QueryRow(r.Context(), selectUnit+`u.unit_name = $1`, core.Printable(name)), a.Cfg.Cloud)
}

func getUnit(r *core.Request) error {
	if !r.ByKey { // counted by the page itself
		u, err := Load(r.Request, r.App, r.Param(0))
		if err != nil {
			return err
		}
		return r.OK(u)
	}
	b := &pgx.Batch{}
	name := core.Printable(r.Param(0))
	b.Queue(selectUnit+`u.unit_name = $1`, name)
	if v := newVisit(r, ""); v.device != "bot" {
		v.queue(b, name, "api")
	}
	results := r.App.DB.SendBatch(r.Ctx(), b)
	u, err := scanUnit(results.QueryRow(), r.App.Cfg.Cloud)
	if err = errors.Join(err, results.Close()); err != nil {
		return err
	}
	return r.OK(u)
}

type summary struct {
	UnitName  string  `json:"unit_name"`
	FirstName string  `json:"first_name"`
	LastName  string  `json:"last_name"`
	Headline  string  `json:"headline"`
	Email     string  `json:"email"`
	Phone     *string `json:"phone"`
	Location  *string `json:"location"`
	Template  string  `json:"template"`
}

func listUnits(r *core.Request) error {
	query := core.ParseQuery(r.URL.RawQuery)
	size := 20
	if n, ok := core.WholeNumber(query.Get("page_size")); ok && n > 0 {
		size = int(min(n, 100))
	}
	page, last := int64(1), false
	if text := query.Get("page"); text == "last" {
		last = true
	} else if text != "" {
		page, _ = core.WholeNumber(text) // anything else is no page
	}
	count := 0
	list := []summary{}
	// The count comes with the rows; one that is out of range comes alone.
	rows, err := r.App.DB.Query(r.Ctx(), `WITH n AS (SELECT count(*) AS n FROM pwb_pwbunit WHERE owner_id = $1)
		SELECT n.n, u.* FROM n LEFT JOIN LATERAL (SELECT unit_name, first_name, last_name, headline, email, phone, location, template FROM pwb_pwbunit
			WHERE owner_id = $1 ORDER BY id LIMIT $2::bigint OFFSET CASE WHEN $4 THEN greatest((n.n - 1) / $2, 0) * $2 ELSE greatest($3::bigint - 1, 0) * $2 END) u ON true`,
		r.User.ID, int64(size), min(page, 1<<40), last)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var unitName, first, lastName, headline, email, template *string
		var s summary
		if err := rows.Scan(&count, &unitName, &first, &lastName, &headline, &email, &s.Phone, &s.Location, &template); err != nil {
			return err
		}
		if unitName != nil {
			s.UnitName, s.FirstName, s.LastName, s.Headline, s.Email, s.Template = *unitName, *first, *lastName, *headline, *email, *template
			list = append(list, s)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	pages := int64(max((count+size-1)/size, 1))
	if last {
		page = pages
	}
	if page < 1 || page > pages {
		return &core.Error{Status: http.StatusNotFound, Body: core.Detail("Invalid page.")}
	}
	var next, previous *string
	if page < pages {
		next = pageLink(r, query, page+1)
	}
	if page > 1 {
		previous = pageLink(r, query, page-1)
	}
	return r.OK(core.Object{{Key: "count", Value: count}, {Key: "next", Value: next}, {Key: "previous", Value: previous}, {Key: "results", Value: list}})
}

// pageLink is this address with another page. The first page has no number.
func pageLink(r *core.Request, query *core.Form, page int64) *string {
	values := query.Strings()
	delete(values, "page")
	if page > 1 {
		values["page"] = []string{strconv.FormatInt(page, 10)}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	var pairs []string
	for _, name := range names {
		for _, v := range values[name] {
			pairs = append(pairs, url.QueryEscape(name)+"="+url.QueryEscape(v))
		}
	}
	link := "http://" + r.Host + r.URL.EscapedPath()
	if pairs != nil {
		link += "?" + strings.Join(pairs, "&")
	}
	return &link
}

var plans = map[string]struct {
	name  string
	units int
}{"free": {"Free", 1}, "pro": {"Pro", 3}, "pro_plus": {"Pro+", 10}} // others: as many as they like

const nameTaken = "pwb unit with this unit name already exists."

func createUnit(r *core.Request) error {
	in, err := r.Input(core.TakesAll)
	if err != nil {
		return err
	}
	var broken error
	name := core.Field{Name: "unit_name", Kind: core.Slug, Required: true, Max: 50, Then: func(name string) core.Messages {
		var taken bool
		if broken = r.App.DB.QueryRow(r.Ctx(), `SELECT EXISTS (SELECT 1 FROM pwb_pwbunit WHERE unit_name = $1)`, name).Scan(&taken); taken {
			return core.Messages{nameTaken}
		}
		return nil
	}}
	d, wrong := core.Validate(append([]core.Field{name}, contents...), in, false)
	if broken != nil {
		return broken
	}
	if wrong != nil {
		return core.Invalid(*wrong)
	}
	plan, limited := plans[r.User.Plan]
	if !limited {
		plan.units = 1 << 30
	}
	template, ok := d.Values["template"]
	if !ok {
		template = "classic"
	}
	var unit *Unit
	err = pgx.BeginFunc(r.Ctx(), r.App.DB, func(tx pgx.Tx) error {
		// The user's row is locked: of two requests at once, the second one counts the first one's CV.
		b := &pgx.Batch{}
		b.Queue(`SELECT 1 FROM user_user WHERE id = $1 FOR NO KEY UPDATE`, r.User.ID)
		b.Queue(`INSERT INTO pwb_pwbunit (unit_name, owner_id, first_name, last_name, headline, email, phone, location, about, template)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10 WHERE (SELECT count(*) FROM pwb_pwbunit WHERE owner_id = $2) < $11 RETURNING id`,
			d.Values["unit_name"], r.User.ID, d.Values["first_name"], d.Values["last_name"], d.Values["headline"], d.Values["email"],
			d.Values["phone"], d.Values["location"], d.Values["about"], template, plan.units)
		var id int64
		results := tx.SendBatch(r.Ctx(), b)
		_, err := results.Exec()
		if err == nil {
			err = results.QueryRow().Scan(&id)
		}
		if err2 := results.Close(); err == nil {
			err = err2
		}
		if core.NoRows(err) {
			return &core.Error{Status: http.StatusForbidden, Body: core.Detail(fmt.Sprintf("Your %s plan allows up to %d PWBUnit(s). Contact %s to upgrade.",
				plan.name, plan.units, r.App.Cfg.UpgradeEmail))}
		}
		if core.Violates(err, "23505") {
			return core.Invalid(core.Object{{Key: "unit_name", Value: core.Messages{nameTaken}}})
		}
		if err != nil {
			return err
		}
		b = &pgx.Batch{}
		if err := save(b, id, d); err != nil {
			return err
		}
		unit, err = saveAndRead(r, tx, b, id)
		return err
	})
	if err != nil {
		return err
	}
	return r.JSON(http.StatusCreated, unit)
}

type sender interface {
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}

// saveAndRead sends the statements and reads the CV after them, in one round trip.
func saveAndRead(r *core.Request, db sender, b *pgx.Batch, id int64) (*Unit, error) {
	before := b.Len()
	b.Queue(selectUnit+`u.id = $1`, id)
	results := db.SendBatch(r.Ctx(), b)
	for range before {
		if _, err := results.Exec(); err != nil {
			_ = results.Close()
			return nil, err
		}
	}
	unit, err := scanUnit(results.QueryRow(), r.App.Cfg.Cloud)
	if err2 := results.Close(); err == nil {
		err = err2
	}
	return unit, err
}

func replaceUnit(r *core.Request) error { return updateUnit(r, false) }
func changeUnit(r *core.Request) error  { return updateUnit(r, true) }

func updateUnit(r *core.Request, partial bool) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	in, err := r.Input(core.TakesAll)
	if err != nil {
		return err
	}
	d, wrong := core.Validate(contents, in, partial)
	if wrong == nil {
		wrong = undated(d)
	}
	if wrong != nil {
		return core.Invalid(*wrong)
	}
	// One batch is one transaction. The CV's row comes first and stays locked, so that two saves at
	// once don't mix.
	b := &pgx.Batch{}
	set, args := []string{}, []any{id}
	for _, field := range contents {
		if v, sent := d.Values[field.Name]; sent && field.Kind != core.Items {
			args = append(args, v)
			set = append(set, field.Name+" = $"+strconv.Itoa(len(args)))
		}
	}
	if len(set) == 0 {
		b.Queue(`SELECT 1 FROM pwb_pwbunit WHERE id = $1 FOR NO KEY UPDATE`, id)
	} else {
		b.Queue(`UPDATE pwb_pwbunit SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...)
	}
	if err := save(b, id, d); err != nil {
		return err
	}
	unit, err := saveAndRead(r, r.App.DB, b, id)
	if core.Violates(err, "23503") { // deleted in the meantime
		return core.NotFound("PWBUnit")
	}
	if err != nil {
		return err
	}
	return r.OK(unit)
}

func removeUnit(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	b := &pgx.Batch{}
	Delete(b, `id = $1`, id)
	if err := r.App.DB.SendBatch(r.Ctx(), b).Close(); err != nil {
		return err
	}
	return r.NoContent()
}
