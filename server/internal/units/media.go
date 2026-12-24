package units

import (
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"pwb/internal/cloud"
	"pwb/internal/core"
)

const fieldRequired = "This field is required."

func wrongField(name, text string) error {
	return core.Invalid(core.Object{{Key: name, Value: text}})
}

// yes is how the first version read a flag: "true", "1" and "yes", in any case.
func yes(v any) bool {
	switch strings.ToLower(core.Str(v)) {
	case "true", "1", "yes":
		return true
	}
	return false
}

func form(r *core.Request) (*core.Form, error) {
	in, err := r.Input(core.TakesForms)
	if err != nil {
		return nil, err
	}
	return in.(*core.Form), nil
}

// pictureOf is the checked file "image" of the request.
func pictureOf(r *core.Request) (*core.Upload, *core.Form, error) {
	f, err := form(r)
	if err != nil {
		return nil, nil, err
	}
	u := f.Upload("image")
	if u == nil {
		return nil, nil, wrongField("image", fieldRequired)
	}
	switch u.Kind {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
	default:
		return nil, nil, wrongField("image", "Unsupported format. Use JPEG, PNG, WebP or GIF.")
	}
	if !u.IsPicture() {
		return nil, nil, wrongField("image", "File is not a valid image.")
	}
	return u, f, nil
}

// --- photos ---------------------------------------------------------------------------------------------

func listPhotos(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	rows, err := r.App.DB.Query(r.Ctx(), `SELECT id, image, is_main FROM pwb_photo WHERE pwb_unit_id = $1 ORDER BY id`, id)
	if err != nil {
		return err
	}
	photos, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Photo])
	if err != nil {
		return err
	}
	for i := range photos {
		photos[i].Image = cloud.URL(r.App.Cfg.Cloud, photos[i].Image, "image")
	}
	if photos == nil {
		photos = []Photo{}
	}
	return r.OK(photos)
}

// oneMain takes the flag from the other photos. The CV's row is locked: of two requests at once
// the second one wins.
func oneMain(b *pgx.Batch, unit int64, main bool) {
	if main {
		b.Queue(`SELECT 1 FROM pwb_pwbunit WHERE id = $1 FOR NO KEY UPDATE`, unit)
		b.Queue(`UPDATE pwb_photo SET is_main = false WHERE pwb_unit_id = $1 AND is_main`, unit)
	}
}

func onePhoto(r *core.Request, b *pgx.Batch) (*Photo, error) {
	before := b.Len() - 1
	results := r.App.DB.SendBatch(r.Ctx(), b)
	defer results.Close()
	for range before {
		if _, err := results.Exec(); err != nil {
			return nil, err
		}
	}
	p := &Photo{}
	if err := results.QueryRow().Scan(&p.ID, &p.Image, &p.IsMain); err != nil {
		if core.NoRows(err) {
			return nil, core.NotFound("Photo")
		}
		return nil, err
	}
	p.Image = cloud.URL(r.App.Cfg.Cloud, p.Image, "image")
	return p, results.Close()
}

func addPhoto(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	u, f, err := pictureOf(r)
	if err != nil {
		return err
	}
	main := f.Has("is_main") && yes(f.Get("is_main"))
	stored, err := cloud.Upload(r.Ctx(), r.App.Cfg.Cloud, cloud.Photo, u)
	if err != nil {
		return err
	}
	b := &pgx.Batch{}
	oneMain(b, id, main)
	b.Queue(`INSERT INTO pwb_photo (image, is_main, pwb_unit_id) VALUES ($1, $2, $3) RETURNING id, image, is_main`, stored, main, id)
	p, err := onePhoto(r, b)
	if core.Violates(err, "23503") {
		return core.NotFound("PWBUnit")
	}
	if err != nil {
		return err
	}
	return r.JSON(http.StatusCreated, p)
}

func changePhoto(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	photo := r.ID(1)
	var there bool
	if err := r.App.DB.QueryRow(r.Ctx(), `SELECT EXISTS (SELECT 1 FROM pwb_photo WHERE id = $1 AND pwb_unit_id = $2)`, photo, id).Scan(&there); err != nil {
		return err
	}
	if !there {
		return core.NotFound("Photo")
	}
	in, err := r.Input(core.TakesAll)
	if err != nil {
		return err
	}
	var value any
	switch in := in.(type) {
	case *core.Dict:
		value = in.Values["is_main"]
	case *core.Form:
		if in.Has("is_main") {
			value = in.Get("is_main")
		}
	default:
		_, wrong := core.Validate(nil, in, true)
		return core.Invalid(*wrong)
	}
	if value == nil {
		return wrongField("is_main", fieldRequired)
	}
	main := yes(value)
	b := &pgx.Batch{}
	oneMain(b, id, main)
	b.Queue(`UPDATE pwb_photo SET is_main = $3 WHERE id = $1 AND pwb_unit_id = $2 RETURNING id, image, is_main`, photo, id, main)
	p, err := onePhoto(r, b)
	if err != nil {
		return err
	}
	return r.OK(p)
}

func removePhoto(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	done, err := r.App.DB.Exec(r.Ctx(), `DELETE FROM pwb_photo WHERE id = $1 AND pwb_unit_id = $2`, r.ID(1), id)
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return core.NotFound("Photo")
	}
	return r.NoContent()
}

// --- pictures of rows ---------------------------------------------------------------------------------------

type rowPicture struct {
	path, table, name string
	place             cloud.Place
}

var pictures = []rowPicture{
	{"education-units", "pwb_educationunit", "EducationUnit", cloud.Education},
	{"portfolio-items", "pwb_portfolioitem", "PortfolioItem", cloud.Portfolio},
	{"certifications", "pwb_certification", "Certification", cloud.Certification},
}

func (p rowPicture) add(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	var there bool
	if err := r.App.DB.QueryRow(r.Ctx(), `SELECT EXISTS (SELECT 1 FROM `+p.table+` WHERE id = $1 AND pwb_unit_id = $2)`, r.ID(1), id).Scan(&there); err != nil {
		return err
	}
	if !there {
		return core.NotFound(p.name)
	}
	u, _, err := pictureOf(r)
	if err != nil {
		return err
	}
	stored, err := cloud.Upload(r.Ctx(), r.App.Cfg.Cloud, p.place, u)
	if err != nil {
		return err
	}
	if err := p.set(r, id, &stored); err != nil {
		return err
	}
	return r.OK(core.Object{{Key: "image", Value: cloud.URL(r.App.Cfg.Cloud, &stored, "image")}})
}

func (p rowPicture) set(r *core.Request, unit int64, stored *string) error {
	done, err := r.App.DB.Exec(r.Ctx(), `UPDATE `+p.table+` SET image = $3 WHERE id = $1 AND pwb_unit_id = $2`, r.ID(1), unit, stored)
	if err == nil && done.RowsAffected() == 0 {
		err = core.NotFound(p.name)
	}
	return err
}

func (p rowPicture) remove(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	if err := p.set(r, id, nil); err != nil {
		return err
	}
	return r.NoContent()
}

// --- the PDF -----------------------------------------------------------------------------------------------

func addPDF(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	f, err := form(r)
	if err != nil {
		return err
	}
	u := f.Upload("file")
	if u == nil {
		return wrongField("file", fieldRequired)
	}
	if u.Kind != "application/pdf" {
		return wrongField("file", "Only PDF files are accepted.")
	}
	var start [4]byte
	if _, err := io.ReadFull(u.Open(), start[:]); err != nil || string(start[:]) != "%PDF" {
		return wrongField("file", "File is not a valid PDF.")
	}
	stored, err := cloud.Upload(r.Ctx(), r.App.Cfg.Cloud, cloud.PDF, u)
	if err != nil {
		return err
	}
	if _, err := r.App.DB.Exec(r.Ctx(), `UPDATE pwb_pwbunit SET pdf_resume = $2 WHERE id = $1`, id, stored); err != nil {
		return err
	}
	return r.OK(core.Object{{Key: "pdf_resume", Value: cloud.Download(r.App.Cfg.Cloud, &stored)}})
}

func removePDF(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	if _, err := r.App.DB.Exec(r.Ctx(), `UPDATE pwb_pwbunit SET pdf_resume = NULL WHERE id = $1`, id); err != nil {
		return err
	}
	return r.NoContent()
}
