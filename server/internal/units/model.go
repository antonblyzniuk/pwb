// Package units: the CVs ("PWBUnits"), their pictures, their visitors and the statistics.
package units

import (
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"pwb/internal/cloud"
	"pwb/internal/core"
)

// Unit is a CV with everything in it, in the order of the API's answer.
type Unit struct {
	UnitName       string          `json:"unit_name"`
	FirstName      string          `json:"first_name"`
	LastName       string          `json:"last_name"`
	Headline       string          `json:"headline"`
	Email          string          `json:"email"`
	Phone          *string         `json:"phone"`
	Location       *string         `json:"location"`
	About          *string         `json:"about"`
	Template       string          `json:"template"`
	PDF            *string         `json:"pdf_resume"`
	Skills         []Skill         `json:"skills"`
	Links          []Link          `json:"links"`
	Languages      []Language      `json:"languages"`
	Experience     []Experience    `json:"experience_units"`
	Education      []Education     `json:"education_units"`
	Portfolio      []Project       `json:"portfolio_items"`
	Certifications []Certification `json:"certifications"`
	Awards         []Award         `json:"awards"`
	Sections       []Section       `json:"custom_sections"`
	Photos         []Photo         `json:"photos"`

	ID    int64 `json:"-"`
	Owner int64 `json:"-"`
}

type Skill struct {
	Name     string  `json:"name"`
	Category *string `json:"category"`
	Level    *string `json:"level"`
	Order    int     `json:"order"`
}

type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type Language struct {
	Name  string `json:"name"`
	Level string `json:"level"`
}

type Experience struct {
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	Organization *string `json:"organization"`
	Location     *string `json:"location"`
	Description  *string `json:"description"`
	From         string  `json:"from_date"`
	To           *string `json:"to_date"`
	Order        int     `json:"order"`
}

type Education struct {
	ID           int64   `json:"id"`
	Institution  string  `json:"institution"`
	Degree       *string `json:"degree"`
	FieldOfStudy *string `json:"field_of_study"`
	Location     *string `json:"location"`
	From         string  `json:"from_date"`
	To           *string `json:"to_date"`
	Description  *string `json:"description"`
	Image        *string `json:"image"`
	Order        int     `json:"order"`
}

type Project struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	Category    *string `json:"category"`
	Description *string `json:"description"`
	Date        *string `json:"date"`
	Image       *string `json:"image"`
	Links       []Link  `json:"links"`
	Order       int     `json:"order"`
}

type Certification struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Organization string  `json:"issuing_organization"`
	Issued       *string `json:"issue_date"`
	Expires      *string `json:"expiry_date"`
	CredentialID *string `json:"credential_id"`
	URL          *string `json:"credential_url"`
	Image        *string `json:"image"`
	Order        int     `json:"order"`
}

type Award struct {
	Title       string  `json:"title"`
	Issuer      *string `json:"issuer"`
	Date        *string `json:"date"`
	Description *string `json:"description"`
	Order       int     `json:"order"`
}

type Section struct {
	Title string `json:"title"`
	Order int    `json:"order"`
	Items []Item `json:"items"`
}

type Item struct {
	Title       string  `json:"title"`
	Subtitle    *string `json:"subtitle"`
	From        *string `json:"from_date"`
	To          *string `json:"to_date"`
	Description *string `json:"description"`
	URL         *string `json:"url"`
	Order       int     `json:"order"`
}

type Photo struct {
	ID     int64   `json:"id"`
	Image  *string `json:"image"`
	IsMain bool    `json:"is_main"`
}

// selectUnit reads a whole CV with one statement. The lists come as JSON; what is in no order of
// its own comes in the order in which it was added.
const selectUnit = `SELECT u.id, u.owner_id, u.unit_name, u.first_name, u.last_name, u.headline, u.email, u.phone, u.location, u.about, u.template, u.pdf_resume,
 (SELECT json_agg(x ORDER BY x."order", x.id) FROM (SELECT id, name, category, level, "order" FROM pwb_skill WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x.id) FROM (SELECT id, name, url FROM pwb_link WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x.id) FROM (SELECT id, name, level FROM pwb_language WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x."order", x.id) FROM (SELECT id, title, organization, location, description, from_date, to_date, "order" FROM pwb_experienceunit WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x."order", x.id) FROM (SELECT id, institution, degree, field_of_study, location, from_date, to_date, description, image, "order" FROM pwb_educationunit WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x."order", x.id) FROM (SELECT p.id, title, category, description, date, image, "order",
   (SELECT json_agg(l ORDER BY l.id) FROM (SELECT id, name, url FROM pwb_portfolioitemlink WHERE portfolio_item_id = p.id) l) AS links FROM pwb_portfolioitem p WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x."order", x.id) FROM (SELECT id, name, issuing_organization, issue_date, expiry_date, credential_id, credential_url, image, "order" FROM pwb_certification WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x."order", x.id) FROM (SELECT id, title, issuer, date, description, "order" FROM pwb_award WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x."order", x.id) FROM (SELECT s.id, title, "order",
   (SELECT json_agg(i ORDER BY i."order", i.id) FROM (SELECT id, title, subtitle, from_date, to_date, description, url, "order" FROM pwb_customsectionitem WHERE section_id = s.id) i) AS items FROM pwb_customsection s WHERE pwb_unit_id = u.id) x),
 (SELECT json_agg(x ORDER BY x.id) FROM (SELECT id, image, is_main FROM pwb_photo WHERE pwb_unit_id = u.id) x)
 FROM pwb_pwbunit u WHERE `

// asList reads a JSON column; an empty list is null there.
func asList[T any](into *[]T) *jsonList[T] { return &jsonList[T]{into} }

type jsonList[T any] struct{ into *[]T }

func (l *jsonList[T]) Scan(v any) error {
	*l.into = []T{}
	switch data := v.(type) {
	case string:
		return json.Unmarshal([]byte(data), l.into)
	case []byte:
		return json.Unmarshal(data, l.into)
	}
	return nil
}

// ScanUnit reads the row of selectUnit; pictures become addresses.
func scanUnit(row pgx.Row, c core.Cloud) (*Unit, error) {
	u := &Unit{}
	err := row.Scan(&u.ID, &u.Owner, &u.UnitName, &u.FirstName, &u.LastName, &u.Headline, &u.Email, &u.Phone, &u.Location, &u.About, &u.Template, &u.PDF,
		asList(&u.Skills), asList(&u.Links), asList(&u.Languages), asList(&u.Experience), asList(&u.Education), asList(&u.Portfolio),
		asList(&u.Certifications), asList(&u.Awards), asList(&u.Sections), asList(&u.Photos))
	if core.NoRows(err) {
		return nil, core.NotFound("PWBUnit")
	}
	if err != nil {
		return nil, err
	}
	u.PDF = cloud.Download(c, u.PDF)
	picture := func(p **string) { *p = cloud.URL(c, *p, "image") }
	for i := range u.Education {
		picture(&u.Education[i].Image)
	}
	for i := range u.Portfolio {
		picture(&u.Portfolio[i].Image)
		if u.Portfolio[i].Links == nil {
			u.Portfolio[i].Links = []Link{}
		}
	}
	for i := range u.Certifications {
		picture(&u.Certifications[i].Image)
	}
	for i := range u.Sections {
		if u.Sections[i].Items == nil {
			u.Sections[i].Items = []Item{}
		}
	}
	for i := range u.Photos {
		picture(&u.Photos[i].Image)
	}
	return u, nil
}
