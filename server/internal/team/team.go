// Package team: the people behind the website. They are edited in the admin.
package team

import (
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"pwb/internal/cloud"
	"pwb/internal/core"
)

func Register(a *core.App) {
	a.Handle(core.Route{Path: "teammates/", Get: list, StaffWrites: true})
	a.Handle(core.Route{Path: "teammates/{id}/", Get: one, StaffWrites: true})
}

type role struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type link struct {
	ID   int64   `json:"id"`
	Name string  `json:"name"`
	Link *string `json:"link"`
}

const columns = `SELECT t.id, t.first_name, t.last_name, t.photo, t.story,
	coalesce((SELECT json_agg(json_build_object('id', p.id, 'name', p.name) ORDER BY p.id) FROM team_teammate_project_roles r JOIN team_projectrole p ON p.id = r.projectrole_id WHERE r.teammate_id = t.id), '[]')::text,
	coalesce((SELECT json_agg(json_build_object('id', l.id, 'name', l.name, 'link', l.link) ORDER BY l.id) FROM team_link l WHERE l.teammate_id = t.id), '[]')::text
	FROM team_teammate t`

func scan(r *core.Request, row pgx.Row, withStory bool) (core.Object, error) {
	var id int64
	var first, last, rolesText, linksText string
	var photo, story *string
	if err := row.Scan(&id, &first, &last, &photo, &story, &rolesText, &linksText); err != nil {
		return nil, err
	}
	var roles []role
	var links []link
	if err := json.Unmarshal([]byte(rolesText), &roles); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(linksText), &links); err != nil {
		return nil, err
	}
	out := core.Object{{Key: "id", Value: id}, {Key: "first_name", Value: first}, {Key: "last_name", Value: last}, {Key: "photo", Value: cloud.URL(r.App.Cfg.Cloud, photo, "image")}}
	if withStory {
		out = append(out, core.Pair{Key: "story", Value: story})
	}
	return append(out, core.Pair{Key: "project_roles", Value: roles}, core.Pair{Key: "links", Value: links}), nil
}

func list(r *core.Request) error {
	rows, err := r.App.DB.Query(r.Ctx(), columns+` ORDER BY t.id`)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (core.Object, error) { return scan(r, row, false) })
	if err != nil {
		return err
	}
	if people == nil {
		people = []core.Object{}
	}
	return r.OK(people)
}

func one(r *core.Request) error {
	id, ok := core.WholeNumber(r.Param(0))
	if !ok {
		return &core.Error{Status: 404, Body: core.Detail("Not found.")}
	}
	person, err := scan(r, r.App.DB.QueryRow(r.Ctx(), columns+` WHERE t.id = $1`, id), true)
	if core.NoRows(err) {
		return core.NotFound("Teammate")
	}
	if err != nil {
		return err
	}
	return r.OK(person)
}
