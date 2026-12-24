package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pwb/internal/accounts"
	"pwb/internal/cloud"
	"pwb/internal/core"
)

// entry is one row in a form: what the database has, what the browser sent, what is wrong with it.
// The rows of its lists are entries too. Their names in the form are like "skills-0-name".
type entry struct {
	id     int64 // 0: new
	prefix string
	repr   string
	values map[string]string // as text, by the field's name
	stored map[string]string
	chosen map[string][]string // of manyOf fields
	had    map[string][]string
	files  map[string]*core.Upload
	errors map[string]string // "": about the row
	remove bool
	lists  map[*model][]*entry
}

func newEntry(m *model, prefix string) *entry {
	e := &entry{prefix: prefix, values: map[string]string{}, stored: map[string]string{}, chosen: map[string][]string{}, had: map[string][]string{},
		files: map[string]*core.Upload{}, errors: map[string]string{}, lists: map[*model][]*entry{}}
	for _, fd := range m.fields {
		e.values[fd.name] = fd.initial
	}
	return e
}

func (e *entry) fail(name, message string) {
	if e.errors[name] == "" {
		e.errors[name] = message
	}
}

// each visits the entry and the rows of its lists.
func (e *entry) each(m *model, visit func(m *model, e *entry)) {
	visit(m, e)
	for _, list := range m.lists {
		for _, row := range e.lists[list] {
			row.each(list, visit)
		}
	}
}

func (e *entry) wrong(m *model) (wrong bool) {
	e.each(m, func(_ *model, e *entry) { wrong = wrong || !e.remove && len(e.errors) > 0 })
	return wrong
}

// changedFields are the labels of what was changed.
func (e *entry) changedFields(m *model) (out []string) {
	for _, fd := range m.fields {
		if e.changed(&fd) {
			out = append(out, fd.label)
		}
	}
	return out
}

func (e *entry) changed(fd *field) bool {
	if fd.kind == manyOf {
		return !slices.Equal(e.chosen[fd.name], e.had[fd.name])
	}
	return fd.kind != password && (e.files[fd.name] != nil || e.values[fd.name] != e.stored[fd.name])
}

// untouched: a new row where nothing was filled in.
func (e *entry) untouched(m *model) bool {
	for _, fd := range m.fields {
		if e.files[fd.name] != nil || e.values[fd.name] != fd.initial {
			return false
		}
	}
	for _, rows := range e.lists {
		if len(rows) > 0 {
			return false
		}
	}
	return true
}

// editable: may this person change this field here?
func (r *request) editable(m *model, fd *field, adding bool) bool {
	return fd.kind != password && !fd.fixed && (!fd.super || r.user.IsSuperuser) && (adding && !fd.later && r.can("add", m) || !adding && r.can("change", m))
}

// --- Reading ------------------------------------------------------------------------------------------------

// load reads rows with everything that belongs to them, by the id of the row or of its owner.
func (r *request) load(m *model, column string, ids []int64) (out []*entry, owners []int64, err error) {
	owner := m.owner
	if owner == "" {
		owner = "id"
	}
	values := []string{asText(m.repr, text)}
	for _, fd := range m.fields {
		if fd.kind == manyOf {
			values = append(values, `(SELECT COALESCE(string_agg(`+fd.many.other+`::text, ',' ORDER BY `+fd.many.other+`), '') FROM `+fd.many.table+` WHERE `+fd.many.own+` = x.id)`)
		} else {
			values = append(values, asText("x."+quoted(fd.name), fd.kind))
		}
	}
	rows, err := r.app.DB.Query(r.Context(), `SELECT x.id, x.`+owner+`, `+strings.Join(values, ", ")+` FROM `+m.table+` x WHERE x.`+column+` = ANY($1) ORDER BY `+m.order, ids)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var own []int64
	for rows.Next() {
		e, ownerID, cells := newEntry(m, ""), int64(0), make([]string, len(values))
		if err := rows.Scan(append([]any{&e.id, &ownerID}, pointers(cells)...)...); err != nil {
			return nil, nil, err
		}
		e.repr = cells[0]
		for i, fd := range m.fields {
			value := cells[i+1]
			switch fd.kind {
			case manyOf:
				if value != "" {
					e.had[fd.name] = strings.Split(value, ",")
				}
				e.chosen[fd.name] = e.had[fd.name]
				continue
			case texts:
				if clean, ok := textList(value); ok {
					value = clean
				}
			case text, area:
				value = lines(value)
			}
			e.values[fd.name], e.stored[fd.name] = value, value
		}
		out, owners, own = append(out, e), append(owners, ownerID), append(own, e.id)
	}
	if err := rows.Err(); err != nil || len(out) == 0 {
		return nil, nil, err
	}
	for _, list := range m.lists {
		children, of, err := r.load(list, list.owner, own)
		if err != nil {
			return nil, nil, err
		}
		for i, child := range children {
			parent := out[slices.Index(own, of[i])]
			parent.lists[list] = append(parent.lists[list], child)
		}
	}
	return out, owners, nil
}

// lines have the ends that browsers don't send.
func lines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// textList is a JSON list of texts, written the one way we write it.
func textList(raw string) (string, bool) {
	var list []string
	if json.Unmarshal([]byte(raw), &list) != nil || list == nil {
		return "", false
	}
	var b bytes.Buffer
	to := json.NewEncoder(&b)
	to.SetEscapeHTML(false)
	_ = to.Encode(list)
	return strings.TrimSpace(b.String()), true
}

// read takes what the browser sent.
func (r *request) read(m *model, e *entry) error {
	for i := range m.fields {
		fd := &m.fields[i]
		if !r.editable(m, fd, e.id == 0) {
			continue
		}
		name := e.prefix + fd.name
		switch fd.kind {
		case manyOf:
			sent := slices.DeleteFunc(slices.Clone(r.texts[name]), func(id string) bool { return !core.IsID(id) })
			slices.SortFunc(sent, func(a, b string) int { return len(a)*1000 - len(b)*1000 + strings.Compare(a, b) }) // as numbers
			if e.chosen[fd.name] = slices.Compact(sent); len(sent) == 0 && fd.required {
				e.fail(fd.name, "This field is required.")
			}
		case picture, pdf:
			if u := r.form.Upload(name); u != nil && u.Size > 0 {
				e.files[fd.name] = u
				if problem := fileProblem(fd, u); problem != "" {
					e.fail(fd.name, problem)
				}
			} else if r.post(name+"-clear") != "" {
				e.values[fd.name] = ""
			}
		case refers:
			value := strings.TrimSpace(r.post(name))
			e.values[fd.name] = value
			if value == "" {
				e.fail(fd.name, "This field is required.")
				continue
			}
			there := false
			if core.IsID(value) {
				if err := r.app.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM `+find(fd.to).table+` WHERE id = $1::text::bigint)`, value).Scan(&there); err != nil {
					return err
				}
			}
			if !there {
				e.fail(fd.name, "Select a valid choice.")
			}
		default:
			value, problem := fd.check(lines(r.post(name)))
			e.values[fd.name] = value
			if problem != "" {
				e.fail(fd.name, problem)
			}
		}
	}
	if from, to := e.values[m.dates[0]], e.values[m.dates[1]]; m.dates[0] != "" && from != "" && to != "" && e.errors[m.dates[0]] == "" && to <= from {
		e.fail(m.dates[1], m.dates[1]+" must be later than "+m.dates[0])
	}
	for _, list := range m.lists {
		if err := r.readList(list, e); err != nil {
			return err
		}
	}
	return nil
}

func (r *request) readList(m *model, owner *entry) error {
	prefix, there := owner.prefix+m.key+"-", owner.lists[m]
	var numbers []int
	for name := range r.texts {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			if digits, ok := strings.CutSuffix(rest, "-id"); ok {
				if n, err := strconv.Atoi(digits); err == nil {
					numbers = append(numbers, n)
				}
			}
		}
	}
	slices.Sort(numbers)
	owner.lists[m] = nil
	mains := 0
	for _, n := range numbers {
		e := newEntry(m, prefix+strconv.Itoa(n)+"-")
		id := r.post(e.prefix + "id")
		known := slices.IndexFunc(there, func(e *entry) bool { return strconv.FormatInt(e.id, 10) == id })
		if known >= 0 {
			there[known].prefix = e.prefix
			e = there[known]
			there = slices.Delete(there, known, known+1)
		} else if !r.can("add", m) {
			continue
		}
		e.remove = r.post(e.prefix+"delete") != "" && (e.id == 0 || r.can("delete", m))
		if e.remove && e.id == 0 {
			continue
		}
		if err := r.read(m, e); err != nil {
			return err
		}
		if e.id == 0 && id != "" {
			e.fail("", "Somebody else replaced or deleted this row in the meantime. Save again to add it as a new one, or remove it here.")
		} else if e.id == 0 && e.untouched(m) {
			continue
		}
		owner.lists[m] = append(owner.lists[m], e)
		if m == photos && !e.remove && e.values["is_main"] == "true" {
			if mains++; mains > 1 {
				e.fail("is_main", "PWBUnit can have only one main photo.")
			}
		}
	}
	for i, e := range there { // rows that the browser didn't know about: they stay as they are
		e.prefix = prefix + strconv.Itoa(1000000+i) + "-"
		owner.lists[m] = append(owner.lists[m], e)
	}
	return nil
}

// check cleans one value and says what is wrong with it.
func (fd *field) check(raw string) (value, problem string) {
	value = core.Strip(raw)
	if fd.kind == boolean {
		return strconv.FormatBool(value != ""), ""
	}
	if value == "" {
		if fd.required {
			return "", "This field is required."
		}
		if fd.kind == texts {
			return "[]", ""
		}
		return "", ""
	}
	switch fd.kind {
	case moment:
		for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04"} {
			if at, err := time.Parse(layout, value); err == nil && at.Year() > 0 {
				return at.Format("2006-01-02T15:04:05"), ""
			}
		}
		return value, "Enter a valid date and time."
	case texts:
		if clean, ok := textList(value); ok {
			return clean, ""
		}
		return value, `Enter a JSON list of texts, like ["one", "two"].`
	case address:
		if u, err := url.Parse(value); err != nil || u.Scheme == "" {
			value = "https://" + value
		}
	}
	d, wrong := core.Validate([]core.Field{fd.asField()}, &core.Dict{Keys: []string{fd.name}, Values: map[string]any{fd.name: value}}, false)
	if wrong != nil {
		if messages, ok := (*wrong)[0].Value.(core.Messages); ok {
			return value, messages[0]
		}
		return value, "Enter a valid value."
	}
	return fmt.Sprint(d.Values[fd.name]), ""
}

func fileProblem(fd *field, u *core.Upload) string {
	if fd.kind == pdf {
		start := make([]byte, 4)
		if _, err := u.Open().Read(start); err != nil || string(start) != "%PDF" {
			return "Upload a valid PDF."
		}
	} else if !u.IsPicture() {
		return "Upload a valid image. The file you uploaded was either not an image or a corrupted image."
	}
	return ""
}

// --- Writing ------------------------------------------------------------------------------------------------

func (r *request) change(m *model, id int64) error {
	adding := id == 0
	if adding && !r.can("add", m) {
		return errForbidden
	}
	e := newEntry(m, "")
	if !adding {
		found, _, err := r.load(m, "id", []int64{id})
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return errNotFound
		}
		e = found[0]
	}
	if r.form == nil {
		return r.showForm(m, e)
	}
	if !adding && !r.can("change", m) && !slices.ContainsFunc(m.lists, func(list *model) bool { return r.can("add", list) || r.can("change", list) || r.can("delete", list) }) {
		return errForbidden
	}
	if !adding {
		if err := r.superusersOnly(m, []int64{id}); err != nil {
			return err
		}
	}
	saved, err := r.save(m, e)
	if err != nil {
		return err
	}
	if saved == 0 {
		return r.showForm(m, e)
	}
	r.done("Saved.")
	switch {
	case r.form.Has("_continue") || adding && m == users:
		return r.redirect(m.page(saved))
	case r.form.Has("_addanother"):
		return r.redirect(m.url() + "add/")
	}
	return r.redirect(m.url())
}

// save writes the form. It returns the row's id, or 0 when something in the form is wrong.
func (r *request) save(m *model, e *entry) (int64, error) {
	ctx := r.Context()
	if err := r.read(m, e); err != nil {
		return 0, err
	}
	hash, err := "", error(nil)
	if e.id == 0 && m == users {
		hash, err = r.newPassword(e, &core.User{Email: e.values["email"], FirstName: e.values["first_name"], LastName: e.values["last_name"]})
		if err != nil {
			return 0, err
		}
	}
	if e.wrong(m) {
		return 0, nil
	}
	e.each(m, func(m *model, e *entry) {
		for _, fd := range m.fields {
			if u := e.files[fd.name]; u != nil && !e.remove {
				stored, err := cloud.Upload(ctx, r.app.Cfg.Cloud, fd.place, u)
				if err != nil {
					slog.Error("upload failed", "error", err.Error())
					e.fail(fd.name, "The file couldn’t be uploaded. Please try again.")
				}
				e.values[fd.name] = stored
			}
		}
	})
	if e.wrong(m) {
		return 0, nil
	}

	var id int64
	err = pgx.BeginFunc(ctx, r.app.DB, func(tx pgx.Tx) error {
		flag := changed
		if e.id == 0 {
			flag = added
		} else if tag, err := tx.Exec(ctx, `SELECT 1 FROM `+m.table+` WHERE id = $1 FOR UPDATE`, e.id); err != nil {
			return err
		} else if tag.RowsAffected() == 0 {
			return errNotFound
		}
		message := []map[string]detail{}
		if id, err = r.write(ctx, tx, m, e, 0, hash, &message); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
			return err
		}
		var repr string
		if err := tx.QueryRow(ctx, `SELECT `+asText(m.repr, text)+` FROM `+m.table+` x WHERE x.id = $1`, id).Scan(&repr); err != nil {
			return err
		}
		raw, err := json.Marshal(message)
		if err != nil {
			return err
		}
		b := &pgx.Batch{}
		r.record(b, m, id, repr, flag, string(raw))
		return tx.SendBatch(ctx, b).Close()
	})
	var pg *pgconn.PgError
	switch {
	case err == nil:
		return id, nil
	case errors.Is(err, errReplaced):
		e.fail("", "Somebody else changed this in the meantime. Please open the page again.")
		return 0, nil
	case core.Violates(err, "23505") && m.lists == nil, core.Violates(err, "23505") && m == pwbUnits:
		e.fail(m.fields[0].name, m.single+" with this "+m.fields[0].label+" already exists.")
		return 0, nil
	case errors.As(err, &pg) && (strings.HasPrefix(pg.Code, "22") || strings.HasPrefix(pg.Code, "23")):
		e.fail("", "The database doesn’t take this: "+pg.Message)
		return 0, nil
	}
	return 0, err
}

var errReplaced = errors.New("the row isn't there any more")

var casts = map[kind]string{boolean: "::boolean", number: "::int", day: "::date", moment: "::timestamp AT TIME ZONE 'UTC'", refers: "::bigint", texts: "::jsonb"}

// write stores one row and its lists, and notes what it did.
func (r *request) write(ctx context.Context, tx pgx.Tx, m *model, e *entry, owner int64, hash string, message *[]map[string]detail) (int64, error) {
	note := func(what int, d detail) {
		if owner != 0 {
			d.Name = m.single
		} else {
			d.Object = ""
		}
		*message = append(*message, map[string]detail{words[what]: d})
	}
	if e.remove {
		b := &pgx.Batch{}
		m.remove(b, []int64{e.id})
		note(deleted, detail{Object: e.repr})
		return e.id, tx.SendBatch(ctx, b).Close()
	}
	if m == photos && e.values["is_main"] == "true" && e.stored["is_main"] != "true" {
		if _, err := tx.Exec(ctx, `UPDATE pwb_photo SET is_main = false WHERE pwb_unit_id = $1 AND is_main`, owner); err != nil {
			return 0, err
		}
	}
	var columns, places []string
	var args []any
	set := func(name, cast string, value any) {
		args = append(args, value)
		columns, places = append(columns, quoted(name)), append(places, "$"+strconv.Itoa(len(args))+"::text"+cast)
	}
	id, adding := e.id, e.id == 0
	for i := range m.fields {
		fd := &m.fields[i]
		if fd.kind != manyOf && r.editable(m, fd, adding) && (adding || e.changed(fd)) {
			value := any(e.values[fd.name])
			if value == "" && fd.null {
				value = nil
			}
			set(fd.name, casts[fd.kind], value)
		}
	}
	if adding {
		if hash != "" {
			set("password", "", hash)
		}
		if owner != 0 {
			set(m.owner, "::bigint", strconv.FormatInt(owner, 10))
		}
		for name, value := range m.added {
			if !slices.Contains(columns, quoted(name)) {
				columns, places = append(columns, quoted(name)), append(places, value)
			}
		}
		err := tx.QueryRow(ctx, `INSERT INTO `+m.table+` AS x (`+strings.Join(columns, ", ")+`) VALUES (`+strings.Join(places, ", ")+`) RETURNING x.id, `+asText(m.repr, text), args...).Scan(&id, &e.repr)
		if err != nil {
			return 0, err
		}
		note(added, detail{Object: e.repr})
	} else if len(columns) > 0 {
		for i := range columns {
			columns[i] += " = " + places[i]
		}
		args = append(args, id)
		tag, err := tx.Exec(ctx, `UPDATE `+m.table+` SET `+strings.Join(columns, ", ")+` WHERE id = $`+strconv.Itoa(len(args)), args...)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			return 0, errReplaced
		}
	}
	for _, fd := range m.fields {
		if fd.kind == manyOf && r.editable(m, &fd, adding) && e.changed(&fd) {
			own, other, chosen := fd.many.own, fd.many.other, e.chosen[fd.name]
			if chosen == nil {
				chosen = []string{}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM `+fd.many.table+` WHERE `+own+` = $1 AND NOT `+other+`::text = ANY($2)`, id, chosen); err != nil {
				return 0, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO `+fd.many.table+` (`+own+`, `+other+`) SELECT $1, n::bigint FROM unnest($2::text[]) AS n ON CONFLICT DO NOTHING`, id, chosen); err != nil {
				return 0, err
			}
		}
	}
	if fields := e.changedFields(m); !adding && len(fields) > 0 {
		note(changed, detail{Object: e.repr, Fields: fields})
	}
	for _, list := range m.lists {
		for _, row := range e.lists[list] {
			if _, err := r.write(ctx, tx, list, row, id, "", message); err != nil {
				return 0, err
			}
		}
	}
	return id, nil
}

// --- The page -----------------------------------------------------------------------------------------------

func (r *request) showForm(m *model, e *entry) error {
	adding := e.id == 0
	title := e.repr
	if adding {
		title = "Add: " + m.single
	}
	var b builder
	b.add(`<div class="top"><h1>%s</h1>`, title)
	if !adding {
		b.add(`<a class="button" href="%s%d/history/">History</a>`, m.url(), e.id)
		if m == pwbUnits {
			b.add(`<a class="button" href="/api/v1/pwbunits/%s/">JSON</a>`, e.stored["unit_name"])
		}
	}
	b.add(`</div>%s%s<form method="post" enctype="multipart/form-data">`, when(e.wrong(m), errorBox("Please correct the errors below.")), errorBox(e.errors[""]))
	edits, err := r.fields(&b, m, e)
	if err != nil {
		return err
	}
	for _, list := range m.lists {
		if r.can("view", list) || r.can("add", list) {
			some, err := r.rows(&b, list, e, 0)
			if err != nil {
				return err
			}
			edits = edits || some
		}
	}
	b.add(`<div class="buttons">`)
	if edits {
		b.add(`<button class="primary" name="_save">Save</button><button name="_continue">Save and continue editing</button>%s`,
			when(r.can("add", m), `<button name="_addanother">Save and add another</button>`))
	} else {
		b.add(`<a class="button" href="%s">Close</a>`, m.url())
	}
	if !adding && r.can("delete", m) {
		b.add(`<span class="grow"></span><a class="button danger" href="%s%d/delete/">Delete</a>`, m.url(), e.id)
	}
	b.add(`</div></form>`)
	r.page(http.StatusOK, title, b.html(), crumb{m.plural, m.url()})
	return nil
}

// fields shows the fields of the page's own row, in groups.
func (r *request) fields(b *builder, m *model, e *entry) (edits bool, err error) {
	adding := e.id == 0
	b.add(`<fieldset class="card">`)
	for i := range m.fields {
		fd := &m.fields[i]
		edit := r.editable(m, fd, adding)
		if adding && !edit {
			continue
		}
		edits = edits || edit
		if i > 0 && fd.group != m.fields[i-1].group {
			b.add(`</fieldset><fieldset class="card"><legend>%s</legend>`, fd.group)
		}
		control, err := r.control(m, fd, e, edit)
		if err != nil {
			return false, err
		}
		label := h(`<span>%s</span>`, fd.label)
		if edit && fd.kind != manyOf {
			label = h(`<label for="%s"%s>%s</label>`, fd.name, when(fd.required, ` class="required"`), fd.label)
		}
		b.add(`<div class="row">%s<div>%s%s</div></div>`, label, control, errorBox(e.errors[fd.name]))
		if adding && m == users && fd.kind == email {
			b.add(`%s`, passwordFields(e))
		}
	}
	b.add(`</fieldset>`)
	return edits, nil
}

// rows shows a list, and a hidden empty row that the script copies. Depth 1 is a list in a list.
func (r *request) rows(b *builder, m *model, owner *entry, depth int) (edits bool, err error) {
	prefix := owner.prefix + m.key + "-"
	b.add(`<fieldset class="list depth%d"><legend>%s</legend>`, depth, m.plural)
	row := func(e *entry) error {
		edit := e.id == 0 || r.can("change", m)
		deletes := e.id == 0 || r.can("delete", m)
		edits = edits || edit || deletes
		id := ""
		if e.id != 0 {
			id = strconv.FormatInt(e.id, 10)
		}
		b.add(`<div class="item"><input type="hidden" name="%sid" value="%s">%s<div class="cells">`, e.prefix, id, errorBox(e.errors[""]))
		for i := range m.fields {
			fd := &m.fields[i]
			control, err := r.control(m, fd, e, edit)
			if err != nil {
				return err
			}
			b.add(`<div class="cell%s"><label for="%s"%s>%s</label>%s%s</div>`, when(fd.kind == area, " wide"), e.prefix+fd.name, when(fd.required, ` class="required"`), fd.label, control, errorBox(e.errors[fd.name]))
		}
		b.add(`%s</div>`, when(deletes, h(`<label class="delete"><input type="checkbox" name="%sdelete"%s> Delete</label>`, e.prefix, when(e.remove, " checked"))))
		for _, list := range m.lists {
			if r.can("view", list) || r.can("add", list) {
				if _, err := r.rows(b, list, e, depth+1); err != nil {
					return err
				}
			}
		}
		b.add(`</div>`)
		return nil
	}
	next := 0
	for _, e := range owner.lists[m] {
		if e.prefix == "" {
			e.prefix = prefix + strconv.Itoa(next) + "-"
		}
		if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(e.prefix, prefix), "-")); err == nil {
			next = max(next, n) + 1
		}
		if e.id != 0 && !r.can("view", m) {
			continue
		}
		if err := row(e); err != nil {
			return false, err
		}
	}
	if r.can("add", m) {
		b.add(`<template>`)
		if err := row(newEntry(m, fmt.Sprintf("%s__%d__-", prefix, depth))); err != nil {
			return false, err
		}
		b.add(`</template><button type="button" data-add="__%d__" data-next="%d">+ Add %s</button>`, depth, next, m.single)
	}
	b.add(`</fieldset>`)
	return edits, nil
}

func (r *request) options(query string) ([]choice, error) {
	rows, err := r.app.DB.Query(r.Context(), query)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (c choice, err error) {
		err = row.Scan(&c.value, &c.label)
		return c, err
	})
}

func (r *request) control(m *model, fd *field, e *entry, edit bool) (html, error) {
	value, name := e.values[fd.name], e.prefix+fd.name
	switch fd.kind {
	case password:
		return h(`<span class="mono">********</span> %s`, when(r.can("change", m), h(`<a class="button" href="%s%d/password/">Set a new password</a>`, m.url(), e.id))), nil
	case picture, pdf:
		return r.fileControl(fd, name, e.stored[fd.name], edit), nil
	case manyOf:
		options, err := r.options(fd.many.options)
		if err != nil {
			return "", err
		}
		var b builder
		b.add(`<div class="many">`)
		for _, c := range options {
			if on := slices.Contains(e.chosen[fd.name], c.value); on || edit {
				b.add(`<label><input type="checkbox" name="%s" value="%s"%s%s> %s</label>`, name, c.value, when(on, " checked"), when(!edit, " disabled"), c.label)
			}
		}
		b.add(`</div>`)
		return b.html(), nil
	case refers:
		to := find(fd.to)
		if !edit {
			id, _ := strconv.ParseInt(value, 10, 64)
			repr, err := r.reprOf(to, id)
			if err != nil {
				return "", err
			}
			return when(r.can("view", to), h(`<a href="%s">%s</a>`, to.page(id), repr)) + when(!r.can("view", to), h("%s", repr)), nil
		}
		options, err := r.options(`SELECT x.id::text, ` + asText(to.repr, text) + ` FROM ` + to.table + ` x ORDER BY 2, x.id`)
		if err != nil {
			return "", err
		}
		link := when(e.stored[fd.name] != "" && r.can("view", to), h(` <a href="%s%s/change/">Open</a>`, to.url(), e.stored[fd.name]))
		return selection(name, value, fd.required, options) + link, nil
	}
	if !edit {
		if fd.kind == area && value != "" {
			return h(`<pre>%s</pre>`, value), nil
		}
		return show(value, fd.kind, fd.choices), nil
	}
	required := when(fd.required, " required")
	switch fd.kind {
	case boolean:
		return h(`<input type="checkbox" id="%s" name="%s"%s>`, name, name, when(value == "true", " checked")), nil
	case oneOf:
		return selection(name, value, fd.required, fd.choices), nil
	case area, texts:
		return h("<textarea id=\"%s\" name=\"%s\" rows=\"%d\"%s>\n%s</textarea>", name, name, map[kind]int{area: 4, texts: 2}[fd.kind], required, value), nil
	}
	kindOf, more := "text", html("")
	switch fd.kind {
	case email:
		kindOf = "email"
	case address:
		more = ` inputmode="url"`
	case day:
		kindOf = "date"
	case moment:
		kindOf, more = "datetime-local", ` step="1"`
	case number:
		kindOf, more = "number", h(` min="0" max="%d"`, fd.max)
	}
	if fd.kind != number && fd.max > 0 {
		more += h(` maxlength="%d"`, fd.max)
	}
	return h(`<input type="%s" id="%s" name="%s" value="%s"%s%s>`, kindOf, name, name, value, more, required), nil
}

func selection(name, value string, required bool, options []choice) html {
	var b builder
	b.add(`<select id="%s" name="%s"%s>`, name, name, when(required, " required"))
	if !required || value == "" {
		b.add(`<option value="">–</option>`)
	}
	found := value == ""
	for _, c := range options {
		found = found || c.value == value
		b.add(`<option value="%s"%s>%s</option>`, c.value, when(c.value == value, " selected"), c.label)
	}
	if !found { // something that isn't offered any more
		b.add(`<option selected>%s</option>`, value)
	}
	b.add(`</select>`)
	return b.html()
}

func (r *request) fileControl(fd *field, name, stored string, edit bool) html {
	var b builder
	if stored != "" {
		if link := cloud.URL(r.app.Cfg.Cloud, &stored, map[kind]string{picture: "image", pdf: "raw"}[fd.kind]); link != nil {
			label := h("%s", stored)
			if fd.kind == picture {
				small := strings.Replace(cloud.Sized(r.app.Cfg.Cloud, &stored, "c_limit,h_160,w_160,f_auto,q_auto"), "http://", "https://", 1)
				label = h(`<img src="%s" alt="%s" loading="lazy">`, small, stored)
			}
			b.add(`<a class="file" href="%s" target="_blank" rel="noopener">%s</a>`, strings.Replace(*link, "http://", "https://", 1), label)
		}
	}
	if edit {
		accept := "image/*"
		if fd.kind == pdf {
			accept = "application/pdf"
		}
		b.add(`<input type="file" id="%s" name="%s" accept="%s">%s`, name, name, accept, when(stored != "", h(`<label class="clear"><input type="checkbox" name="%s-clear"> Remove</label>`, name)))
	} else if stored == "" {
		b.add("–")
	}
	return b.html()
}

// --- Passwords ------------------------------------------------------------------------------------------------

func passwordFields(e *entry) html {
	return h(`<div class="row"><label for="password1" class="required">New password</label><div><input type="password" id="password1" name="password1" autocomplete="new-password" required>%s
<small>At least 8 characters, not only digits, not a common password and not similar to the name or the email.</small></div></div>
<div class="row"><label for="password2" class="required">New password again</label><div><input type="password" id="password2" name="password2" autocomplete="new-password" required>%s</div></div>`,
		errorBox(e.errors["password1"]), errorBox(e.errors["password2"]))
}

// newPassword checks the two password fields and gives the hash.
func (r *request) newPassword(e *entry, user *core.User) (string, error) {
	first := r.post("password1")
	switch {
	case first == "":
		e.fail("password1", "This field is required.")
	case first != r.post("password2"):
		e.fail("password2", "The two password fields didn’t match.")
	default:
		if problems := accounts.Problems(first, user); problems != nil {
			e.fail("password1", strings.Join(problems, " "))
		}
	}
	if len(e.errors) > 0 {
		return "", nil
	}
	return accounts.Hash(r.Context(), first)
}

// passwordPage sets a password: one's own (the old one is asked for) or, for user admins, anybody's.
func (r *request) passwordPage(id int64, own bool) error {
	if err := r.superusersOnly(users, []int64{id}); err != nil && !own {
		return err
	}
	user, err := accounts.ByID(r.Context(), r.app.DB, id)
	if err != nil {
		return err
	}
	if user == nil {
		return errNotFound
	}
	e := newEntry(users, "")
	if r.form != nil {
		if own {
			right, _, err := accounts.Check(r.Context(), r.post("old_password"), user.Password)
			if err != nil {
				return err
			}
			if !right {
				e.fail("old_password", "Your old password was entered incorrectly. Please enter it again.")
			}
		}
		hash, err := r.newPassword(e, user)
		if err != nil {
			return err
		}
		if hash != "" {
			b := &pgx.Batch{}
			b.Queue(`UPDATE user_user SET password = $2 WHERE id = $1`, id, hash)
			r.record(b, users, id, user.Email, changed, `[{"changed": {"fields": ["Password"]}}]`)
			if err := r.app.DB.SendBatch(r.Context(), b).Close(); err != nil {
				return err
			}
			if id == r.user.ID { // the new password ended this session too
				user.Password = hash
				if err := r.start(user); err != nil {
					return err
				}
			}
			r.done("The password was changed.")
			if own {
				return r.redirect("/admin/")
			}
			return r.redirect(users.page(id))
		}
	}
	old, crumbs := html(""), []crumb{{users.plural, users.url()}, {user.Email, users.page(id)}}
	if own {
		crumbs = nil
		old = h(`<div class="row"><label for="old_password" class="required">Old password</label><div><input type="password" id="old_password" name="old_password" autocomplete="current-password" required>%s</div></div>`, errorBox(e.errors["old_password"]))
	}
	r.page(http.StatusOK, "Change password", h(`<h1>Change password: %s</h1><form method="post"><fieldset class="card">%s%s</fieldset><div class="buttons"><button class="primary">Change password</button></div></form>`,
		user.Email, old, passwordFields(e)), crumbs...)
	return nil
}
