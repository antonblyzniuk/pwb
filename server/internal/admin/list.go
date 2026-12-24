package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"pwb/internal/core"
)

const perPage, showAllUpTo = 100, 200

func like(term string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term) + "%"
}

// asText is a value as the text that show and the form fields read; NULL is "".
func asText(value string, k kind) string {
	if k == moment {
		value = `to_char(` + value + ` AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS')`
	}
	return `COALESCE((` + value + `)::text, '')`
}

func pointers(cells []string) []any {
	out := make([]any, len(cells))
	for i := range cells {
		out[i] = &cells[i]
	}
	return out
}

// show is a value for people.
func show(value string, k kind, choices []choice) html {
	switch {
	case k == boolean && value == "true":
		return `<span class="yes" role="img" aria-label="Yes">✓</span>`
	case k == boolean:
		return `<span class="no" role="img" aria-label="No">✕</span>`
	case value == "":
		return "–"
	case k == moment:
		if at, err := time.Parse("2006-01-02T15:04:05", value); err == nil {
			return h(`<time datetime="%sZ">%s</time>`, value, at.Format("2006-01-02 15:04"))
		}
	case k == oneOf:
		for _, c := range choices {
			if c.value == value {
				return h("%s", c.label)
			}
		}
	}
	return h("%s", value)
}

// with is the current address with one parameter changed ("" removes it); back on page 1.
func (r *request) with(name, value string) string {
	q := r.URL.Query()
	q.Del("p")
	q.Del(name)
	if value != "" {
		q.Set(name, value)
	}
	return "?" + q.Encode()
}

func (r *request) list(m *model) error {
	q := r.URL.Query()
	var args []any
	add := func(value any) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}
	where := " WHERE true"
	for _, word := range strings.Fields(core.Printable(q.Get("q"))) {
		if len(m.search) > 0 {
			term := add(like(word))
			where += " AND (upper(" + strings.Join(m.search, ") LIKE upper("+term+") OR upper(") + ") LIKE upper(" + term + "))"
		}
	}
	limited := len(args) > 0
	for _, f := range m.filters {
		if q.Has(f.param) {
			limited = true
			where += " AND (" + f.value + ")::text = " + add(core.Printable(q.Get(f.param)))
		}
	}

	order := m.order
	sorted, _ := strconv.Atoi(q.Get("o"))
	if n := max(sorted, -sorted); n >= 1 && n <= len(m.columns) {
		order = m.columns[n-1].value
		if sorted < 0 {
			order += " DESC NULLS LAST"
		}
		order += ", x.id"
	} else {
		sorted = 0
	}

	var total, all int
	if err := r.app.DB.QueryRow(r.Context(), `SELECT count(*) FROM `+m.table+` x`+where, args...).Scan(&total); err != nil {
		return err
	}
	if all = total; limited {
		if err := r.app.DB.QueryRow(r.Context(), `SELECT count(*) FROM `+m.table).Scan(&all); err != nil {
			return err
		}
	}
	size, pages := perPage, max(1, (total+perPage-1)/perPage)
	page, _ := strconv.Atoi(q.Get("p"))
	page = min(max(page, 1), pages)
	if q.Has("all") && total <= showAllUpTo {
		size, pages, page = showAllUpTo, 1, 1
	}

	values := []string{"x.id::text", asText(m.repr, text)}
	for _, c := range m.columns {
		values = append(values, asText(c.value, c.kind))
	}
	rows, err := r.app.DB.Query(r.Context(), `SELECT `+strings.Join(values, ", ")+` FROM `+m.table+` x`+where+
		` ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), args...)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([]string, error) {
		cells := make([]string, len(values))
		return cells, row.Scan(pointers(cells)...)
	})
	if err != nil {
		return err
	}

	var b builder
	b.add(`<div class="top"><h1>%s</h1>%s</div>`, m.plural, when(r.can("add", m), h(`<a class="button primary" href="%sadd/">Add</a>`, m.url())))
	if len(m.search) > 0 {
		b.add(`<form class="search" method="get" role="search">`)
		for name, value := range q {
			if name != "q" && name != "p" && len(value) > 0 {
				b.add(`<input type="hidden" name="%s" value="%s">`, name, value[0])
			}
		}
		b.add(`<input type="search" name="q" value="%s" aria-label="Search"><button>Search</button></form>`, q.Get("q"))
	}
	if len(m.filters) > 0 {
		b.add(`<div class="filters">`)
		for _, f := range m.filters {
			choices := f.choices
			if choices == nil {
				rows, err := r.app.DB.Query(r.Context(), `SELECT DISTINCT `+f.value+` FROM `+m.table+` x ORDER BY 1 LIMIT 50`)
				if err != nil {
					return err
				}
				there, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					return err
				}
				choices = same(there...)
			}
			current := q.Get(f.param)
			b.add(`<div><span>%s</span><a href="%s"%s>All</a>`, f.label, r.with(f.param, ""), when(!q.Has(f.param), ` aria-current="true"`))
			for _, c := range choices {
				to, label := r.with(f.param, c.value), c.label
				if c.value == "" { // (with would remove it)
					to, label = to+"&"+f.param+"=", "–"
				}
				b.add(`<a href="%s"%s>%s</a>`, to, when(q.Has(f.param) && current == c.value, ` aria-current="true"`), label)
			}
			b.add(`</div>`)
		}
		b.add(`</div>`)
	}

	deletes := r.can("delete", m)
	b.add(`<form method="post" class="card table">`)
	if len(found) == 0 {
		b.add(`<p class="empty">Nothing found.</p>`)
	} else {
		b.add(`<div class="scroll"><table><thead><tr>%s`, when(deletes, `<th class="check"><input type="checkbox" data-all aria-label="Select all"></th>`))
		for i, c := range m.columns {
			next, arrow := i+1, ""
			switch sorted {
			case i + 1:
				next, arrow = -(i + 1), " ↑"
			case -(i + 1):
				arrow = " ↓"
			}
			b.add(`<th%s><a href="%s">%s%s</a></th>`, when(c.kind == number, ` class="num"`), r.with("o", strconv.Itoa(next)), c.label, arrow)
		}
		b.add(`</tr></thead><tbody>`)
		for _, cells := range found {
			b.add(`<tr>%s`, when(deletes, h(`<td class="check"><input type="checkbox" name="id" value="%s" aria-label="%s"></td>`, cells[0], cells[1])))
			for i, c := range m.columns {
				value := show(cells[i+2], c.kind, c.choices)
				if i == 0 {
					value = h(`<a href="%s%s/change/">%s</a>`, m.url(), cells[0], value)
				}
				b.add(`<td%s>%s</td>`, when(c.kind == number, ` class="num"`), value)
			}
			b.add(`</tr>`)
		}
		b.add(`</tbody></table></div>`)
	}
	b.add(`<div class="foot">%s<span class="grow"></span><span>Total: %d%s</span>`, when(deletes && len(found) > 0, `<button class="danger" name="action" value="delete">Delete selected</button>`),
		total, when(all != total, h(` of %d`, all)))
	if pages > 1 {
		link := func(to int, label string) html {
			if to < 1 || to > pages || to == page {
				return h(`<span class="off">%s</span>`, label)
			}
			return h(`<a href="%s">%s</a>`, r.with("p", strconv.Itoa(to)), label)
		}
		b.add(`<span class="pages">%s %s <b>%d / %d</b> %s %s</span>%s`, link(1, "«"), link(page-1, "‹"), page, pages, link(page+1, "›"), link(pages, "»"),
			when(total <= showAllUpTo, h(`<a href="%s">Show all</a>`, r.with("all", "1"))))
	}
	b.add(`</div></form>`)
	r.page(http.StatusOK, m.plural, b.html())
	return nil
}

// --- Deleting ---------------------------------------------------------------------------------------------

func (r *request) deleteSelected(m *model) error {
	if !r.can("delete", m) || r.post("action") != "delete" {
		return errForbidden
	}
	var ids []int64
	for _, text := range r.texts["id"] {
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return errNotFound
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		r.done("Select at least one first.")
		return r.redirect(r.URL.RequestURI())
	}
	return r.delete(m, ids, m.url())
}

// superusersOnly: a superuser's account is only for another superuser to change.
func (r *request) superusersOnly(m *model, ids []int64) error {
	if m != users || r.user.IsSuperuser {
		return nil
	}
	var there bool
	err := r.app.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM user_user WHERE is_superuser AND id = ANY($1))`, ids).Scan(&there)
	if err == nil && there {
		return errForbidden
	}
	return err
}

type named struct {
	id   int64
	repr string
}

// delete asks first, then deletes.
func (r *request) delete(m *model, ids []int64, address string) error {
	if !r.can("delete", m) {
		return errForbidden
	}
	rows, err := r.app.DB.Query(r.Context(), `SELECT x.id, `+asText(m.repr, text)+` FROM `+m.table+` x WHERE x.id = ANY($1) ORDER BY 2, 1`, ids)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (n named, err error) {
		err = row.Scan(&n.id, &n.repr)
		return n, err
	})
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errNotFound
	}
	if err := r.superusersOnly(m, ids); err != nil {
		return err
	}
	var also, blocked builder
	for _, rel := range m.related {
		var n int
		if err := r.app.DB.QueryRow(r.Context(), `SELECT count(*) FROM `+rel.table+` WHERE `+rel.where, ids).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			also.add(`<li>%s: %d</li>`, rel.label, n)
			if other := find(rel.model); other != nil && !r.can("delete", other) {
				blocked.add(`<li>%s</li>`, rel.label)
			}
		}
	}
	if r.post("sure") == "yes" && blocked.Len() == 0 {
		b := &pgx.Batch{}
		m.remove(b, ids)
		for _, n := range found {
			if m != users || n.id != r.user.ID { // (nobody is left who did it)
				r.record(b, m, n.id, n.repr, deleted, "")
			}
		}
		if err := r.app.DB.SendBatch(r.Context(), b).Close(); err != nil {
			return err
		}
		r.done("Deleted: " + strconv.Itoa(len(found)))
		return r.redirect(m.url())
	}
	var b builder
	b.add(`<h1>Delete</h1><form class="card" method="post" action="%s">`, address)
	if blocked.Len() > 0 {
		b.add(`<p class="error">Deleting this would delete other things for which you have no permission:</p><ul>%s</ul>`, blocked.html())
	} else {
		b.add(`<p>Are you sure? This can’t be undone.</p>`)
	}
	b.add(`<ul>`)
	for _, n := range found {
		b.add(`<li>%s: <a href="%s">%s</a><input type="hidden" name="id" value="%d"></li>`, m.single, m.page(n.id), n.repr, n.id)
	}
	b.add(`</ul>%s<div class="buttons"><input type="hidden" name="action" value="delete">%s<a class="button" href="%s">No, take me back</a></div></form>`,
		when(also.Len() > 0, h(`<p>This will be deleted too:</p><ul>%s</ul>`, also.html())),
		when(blocked.Len() == 0, `<button class="danger" name="sure" value="yes">Yes, I’m sure</button>`), m.url())
	r.page(http.StatusOK, "Delete", b.html(), crumb{m.plural, m.url()})
	return nil
}

// --- History ----------------------------------------------------------------------------------------------

const added, changed, deleted = 1, 2, 3

type sender interface {
	Queue(query string, arguments ...any) *pgx.QueuedQuery
}

// record adds the statement that writes to the history.
func (r *request) record(b sender, m *model, id int64, repr string, what int, message string) {
	b.Queue(`INSERT INTO django_admin_log (action_time, object_id, object_repr, action_flag, change_message, content_type_id, user_id)
		VALUES (now(), $1, $2, $3, $4, (SELECT id FROM django_content_type WHERE app_label = $5 AND model = $6), $7)`,
		strconv.FormatInt(id, 10), core.Cut(repr, 200), what, message, m.app, m.name, r.user.ID)
}

// detail is one part of a message, in the format that the history has always had:
// [{"changed": {"name": "skill", "object": "Go", "fields": ["Name"]}}].
type detail struct {
	Name   string   `json:"name,omitempty"`
	Object string   `json:"object,omitempty"`
	Fields []string `json:"fields,omitempty"`
}

var words = map[int]string{added: "added", changed: "changed", deleted: "deleted"}

// entries shows a part of the history. Recent: one's own actions, about anything.
func (r *request) entries(b *builder, recent bool, where string, args ...any) error {
	rows, err := r.app.DB.Query(r.Context(), `
		SELECT to_char(l.action_time AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI'), u.email, l.action_flag, l.object_repr, COALESCE(l.object_id, ''), l.change_message, COALESCE(c.app_label || '.' || c.model, '')
		FROM django_admin_log l JOIN user_user u ON u.id = l.user_id LEFT JOIN django_content_type c ON c.id = l.content_type_id WHERE `+where, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	empty := true
	for rows.Next() {
		var at, who, repr, id, message, kind string
		var flag int
		if err := rows.Scan(&at, &who, &flag, &repr, &id, &message, &kind); err != nil {
			return err
		}
		if empty {
			b.add(`<div class="scroll"><table><tbody>`)
			empty = false
		}
		m, what := find(kind), h("%s", repr)
		if recent && m != nil && flag != deleted {
			what = h(`<a href="%s%s/change/">%s</a>`, m.url(), id, repr)
		}
		if recent {
			if who = kind; m != nil {
				who = m.single
			}
		}
		b.add(`<tr><td><time>%s</time></td><td>%s</td><td>%s</td><td>%s</td><td class="long">%s</td></tr>`, at, who, words[flag], what, describe(message))
	}
	if empty {
		b.add(`<p class="empty">Nothing yet.</p>`)
	} else {
		b.add(`</tbody></table></div>`)
	}
	return rows.Err()
}

// describe reads a message: which fields, and which rows of the lists.
func describe(message string) string {
	var parts []map[string]detail
	if json.Unmarshal([]byte(message), &parts) != nil {
		return message
	}
	var out []string
	for _, part := range parts {
		for what, d := range part {
			line := strings.Join(d.Fields, ", ")
			if d.Name != "" {
				if line != "" {
					line = ": " + line
				}
				line = fmt.Sprintf("%s %s “%s”%s", what, d.Name, d.Object, line)
			}
			if line != "" {
				out = append(out, line)
			}
		}
	}
	return strings.Join(out, "; ")
}

func (r *request) history(m *model, id int64) error {
	repr, err := r.reprOf(m, id)
	if err != nil {
		return err
	}
	var b builder
	b.add(`<h1>History: %s</h1><div class="card">`, repr)
	if err := r.entries(&b, false, `l.object_id = $1 AND c.app_label = $2 AND c.model = $3 ORDER BY l.action_time DESC, l.id DESC`, strconv.FormatInt(id, 10), m.app, m.name); err != nil {
		return err
	}
	b.add(`</div>`)
	r.page(http.StatusOK, "History", b.html(), crumb{m.plural, m.url()}, crumb{repr, m.page(id)})
	return nil
}

func (r *request) reprOf(m *model, id int64) (repr string, err error) {
	err = r.app.DB.QueryRow(r.Context(), `SELECT `+asText(m.repr, text)+` FROM `+m.table+` x WHERE x.id = $1`, id).Scan(&repr)
	if core.NoRows(err) {
		err = errNotFound
	}
	return repr, err
}
