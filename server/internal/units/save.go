package units

import (
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"

	"pwb/internal/core"
)

// Every list of a CV is written with one or two statements, whatever its length, and all of them
// travel to the database together. The lists go there as JSON.

// column of a table, and what a new row gets when the value is missing.
type column struct{ name, kind, missing string }

// simple lists are replaced as a whole.
var simple = map[string]struct {
	table   string
	columns []column
}{
	"skills":           {"pwb_skill", []column{{"name", "text", "''"}, {"category", "text", ""}, {"level", "text", ""}, {`"order"`, "int", "0"}}},
	"links":            {"pwb_link", []column{{"name", "text", "''"}, {"url", "text", "''"}}},
	"languages":        {"pwb_language", []column{{"name", "text", "''"}, {"level", "text", "''"}}},
	"experience_units": {"pwb_experienceunit", []column{{"title", "text", "''"}, {"organization", "text", ""}, {"location", "text", ""}, {"description", "text", ""}, {"from_date", "date", ""}, {"to_date", "date", ""}, {`"order"`, "int", "0"}}},
	"awards":           {"pwb_award", []column{{"title", "text", "''"}, {"issuer", "text", ""}, {"date", "date", ""}, {"description", "text", ""}, {`"order"`, "int", "0"}}},
}

// kept lists have rows with a life of their own (their id, a picture). A row that comes with the id
// of one that is there changes it, and only what was sent; the others are new.
var kept = map[string]struct {
	table, ids string
	columns    []column
}{
	"education_units": {"pwb_educationunit", "pwb_educationunit_id_seq", []column{{"institution", "text", "''"}, {"degree", "text", ""}, {"field_of_study", "text", ""}, {"location", "text", ""}, {"from_date", "date", ""}, {"to_date", "date", ""}, {"description", "text", ""}, {`"order"`, "int", "0"}}},
	"portfolio_items": {"pwb_portfolioitem", "pwb_project_id_seq", []column{{"title", "text", "''"}, {"category", "text", ""}, {"description", "text", ""}, {"date", "date", ""}, {`"order"`, "int", "0"}}},
	"certifications":  {"pwb_certification", "pwb_certification_id_seq", []column{{"name", "text", "''"}, {"issuing_organization", "text", "''"}, {"issue_date", "date", ""}, {"expiry_date", "date", ""}, {"credential_id", "text", ""}, {"credential_url", "text", ""}, {`"order"`, "int", "0"}}},
}

func key(c column) string { return "'" + strings.Trim(c.name, `"`) + "'" }

// read is a column's value in the JSON object `from`.
func (c column) read(from string) string {
	value := "(" + from + "->>" + key(c) + ")::" + c.kind
	if c.missing != "" {
		value = "coalesce(" + value + ", " + c.missing + ")"
	}
	return value
}

func names(columns []column) string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = c.name
	}
	return strings.Join(out, ", ")
}

func values(columns []column, from string) string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = c.read(from)
	}
	return strings.Join(out, ", ")
}

var (
	insertSimple = map[string]string{}
	insertKept   = map[string]string{}
)

func init() {
	for list, t := range simple {
		insertSimple[list] = `INSERT INTO ` + t.table + ` (` + names(t.columns) + `, pwb_unit_id)
			SELECT ` + values(t.columns, "v") + `, $1 FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY x(v, n) ORDER BY n`
	}
	for list, t := range kept {
		var set []string
		for _, c := range t.columns {
			set = append(set, c.name+" = CASE WHEN v ? "+key(c)+" THEN "+c.read("v")+" ELSE t."+c.name+" END")
		}
		statement := `WITH d AS MATERIALIZED (
			SELECT n, v, coalesce(t.id, nextval('` + t.ids + `')) AS id, t.id IS NOT NULL AS there
			FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY x(v, n) LEFT JOIN ` + t.table + ` t ON t.id = (v->>'id')::numeric AND t.pwb_unit_id = $1 ORDER BY n),
		changed AS (UPDATE ` + t.table + ` t SET ` + strings.Join(set, ", ") + ` FROM d WHERE there AND t.id = d.id)`
		added := `INSERT INTO ` + t.table + ` (id, ` + names(t.columns) + `, pwb_unit_id) SELECT id, ` + values(t.columns, "v") + `, $1 FROM d WHERE NOT there ORDER BY n`
		if list == "portfolio_items" {
			statement += `, added AS (` + added + `)
				INSERT INTO pwb_portfolioitemlink (name, url, portfolio_item_id) SELECT coalesce(l->>'name', ''), coalesce(l->>'url', ''), d.id
				FROM d, jsonb_array_elements(coalesce(v->'links', '[]')) WITH ORDINALITY y(l, m) ORDER BY n, m`
		} else {
			statement += added
		}
		insertKept[list] = statement
	}
}

// once merges rows with the same id: what was sent last counts.
func once(rows []*core.Dict) (out []*core.Dict, ids []int64) {
	seen := map[int64]*core.Dict{}
	for _, row := range rows {
		id, _ := row.Values["id"].(int64)
		if id == 0 { // "no id"
			delete(row.Values, "id")
			row.Keys = without(row.Keys, "id")
			out = append(out, row)
			continue
		}
		if first, there := seen[id]; there {
			delete(first.Values, "links")
			first.Keys = without(first.Keys, "links")
			for _, k := range row.Keys {
				if _, had := first.Values[k]; !had {
					first.Keys = append(first.Keys, k)
				}
				first.Values[k] = row.Values[k]
			}
			continue
		}
		seen[id] = row
		out, ids = append(out, row), append(ids, id)
	}
	return out, ids
}

func without(keys []string, name string) []string {
	out := keys[:0:0]
	for _, k := range keys {
		if k != name {
			out = append(out, k)
		}
	}
	return out
}

// undated finds rows without the dates that the table insists on. That can only happen in a PATCH,
// where nothing is required.
func undated(d *core.Dict) *core.Object {
	var wrong core.Object
	for _, list := range []string{"experience_units", "education_units"} {
		rows, _ := d.Values[list].([]*core.Dict)
		problems := make([]core.Object, len(rows))
		found := false
		for i, row := range rows {
			problems[i] = core.Object{}
			id, _ := row.Values["id"].(int64)
			if _, there := row.Values["from_date"]; !there && id == 0 {
				problems[i] = core.Object{{Key: "from_date", Value: core.Messages{"This field is required."}}}
				found = true
			}
		}
		if found {
			wrong = append(wrong, core.Pair{Key: list, Value: problems})
		}
	}
	if wrong != nil {
		return &wrong
	}
	return nil
}

// save adds the statements that write the lists. A list that wasn't sent stays as it is.
func save(b *pgx.Batch, unit int64, d *core.Dict) error {
	for _, field := range contents {
		if field.Kind != core.Items {
			continue
		}
		rows, sent := d.Values[field.Name].([]*core.Dict)
		if !sent {
			continue
		}
		if t, ok := simple[field.Name]; ok {
			b.Queue(`DELETE FROM `+t.table+` WHERE pwb_unit_id = $1`, unit)
			if len(rows) == 0 {
				continue
			}
			data, err := json.Marshal(rows)
			if err != nil {
				return err
			}
			b.Queue(insertSimple[field.Name], unit, string(data))
			continue
		}
		if field.Name == "custom_sections" {
			b.Queue(`DELETE FROM pwb_customsectionitem WHERE section_id IN (SELECT id FROM pwb_customsection WHERE pwb_unit_id = $1)`, unit)
			b.Queue(`DELETE FROM pwb_customsection WHERE pwb_unit_id = $1`, unit)
			if len(rows) == 0 {
				continue
			}
			data, err := json.Marshal(rows)
			if err != nil {
				return err
			}
			b.Queue(insertSections, unit, string(data))
			continue
		}
		rows, ids := once(rows)
		if field.Name == "portfolio_items" {
			b.Queue(`DELETE FROM pwb_portfolioitemlink WHERE portfolio_item_id IN (SELECT id FROM pwb_portfolioitem WHERE pwb_unit_id = $1)`, unit)
		}
		if ids == nil {
			ids = []int64{}
		}
		b.Queue(`DELETE FROM `+kept[field.Name].table+` WHERE pwb_unit_id = $1 AND id <> ALL($2)`, unit, ids)
		if len(rows) == 0 {
			continue
		}
		data, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		b.Queue(insertKept[field.Name], unit, string(data))
	}
	return nil
}

const insertSections = `WITH d AS MATERIALIZED (
		SELECT n, v, nextval('pwb_customsection_id_seq') AS id FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY x(v, n) ORDER BY n),
	added AS (INSERT INTO pwb_customsection (id, title, "order", pwb_unit_id) SELECT id, coalesce(v->>'title', ''), coalesce((v->>'order')::int, 0), $1 FROM d ORDER BY n)
	INSERT INTO pwb_customsectionitem (title, subtitle, from_date, to_date, description, url, "order", section_id)
	SELECT coalesce(i->>'title', ''), i->>'subtitle', (i->>'from_date')::date, (i->>'to_date')::date, i->>'description', i->>'url', coalesce((i->>'order')::int, 0), d.id
	FROM d, jsonb_array_elements(coalesce(v->'items', '[]')) WITH ORDINALITY y(i, m) ORDER BY n, m`

// Delete adds the statements that delete a CV: the database doesn't delete what belongs to it.
func Delete(b *pgx.Batch, where string, args ...any) {
	units := `(SELECT id FROM pwb_pwbunit WHERE ` + where + `)`
	b.Queue(`SELECT id FROM pwb_pwbunit WHERE `+where+` FOR UPDATE`, args...)
	b.Queue(`DELETE FROM pwb_customsectionitem WHERE section_id IN (SELECT id FROM pwb_customsection WHERE pwb_unit_id IN `+units+`)`, args...)
	b.Queue(`DELETE FROM pwb_portfolioitemlink WHERE portfolio_item_id IN (SELECT id FROM pwb_portfolioitem WHERE pwb_unit_id IN `+units+`)`, args...)
	for _, table := range []string{"pwb_skill", "pwb_link", "pwb_language", "pwb_experienceunit", "pwb_educationunit", "pwb_portfolioitem", "pwb_certification",
		"pwb_award", "pwb_customsection", "pwb_photo", "pwb_pwbunitview", "pwb_pwbunitengagement"} {
		b.Queue(`DELETE FROM `+table+` WHERE pwb_unit_id IN `+units, args...)
	}
	b.Queue(`DELETE FROM pwb_pwbunit WHERE `+where, args...)
}
