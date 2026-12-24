package units

import "pwb/internal/core"

const smallint = 32767

var order = core.Field{Name: "order", Kind: core.Number, High: smallint}

func text(name string, max int) core.Field { return core.Field{Name: name, Required: true, Max: max} }

// optional is a text that may be missing, null or empty.
func optional(name string, max int) core.Field {
	return core.Field{Name: name, Null: true, Blank: true, Max: max}
}

func date(name string) core.Field { return core.Field{Name: name, Kind: core.Date, Null: true} }

func address(name string) core.Field {
	return core.Field{Name: name, Kind: core.URL, Required: true, Max: 200}
}

var (
	links     = []core.Field{text("name", 100), address("url")}
	firstDate = core.Field{Name: "from_date", Kind: core.Date, Required: true}
)

// later: a date that is not after another one is a mistake.
func later(end, start string) func(d *core.Dict) *core.Object {
	return func(d *core.Dict) *core.Object {
		a, _ := d.Values[end].(string)
		b, _ := d.Values[start].(string)
		if a != "" && b != "" && a <= b {
			return &core.Object{{Key: end, Value: core.Messages{end + " must be later than " + start}}}
		}
		return nil
	}
}

func list(name string, check func(*core.Dict) *core.Object, fields ...core.Field) core.Field {
	return core.Field{Name: name, Kind: core.Items, Fields: fields, Check: check}
}

// contents are the fields of a CV except its name.
var contents = []core.Field{
	text("first_name", 63), text("last_name", 63), text("headline", 120),
	{Name: "email", Kind: core.Email, Required: true, Max: 254},
	optional("phone", 32), optional("location", 120), optional("about", 0),
	{Name: "template", Kind: core.Choice, Choices: []string{"classic", "modern", "minimal"}},
	list("skills", nil, text("name", 100), optional("category", 100),
		core.Field{Name: "level", Kind: core.Choice, Null: true, Blank: true, Choices: []string{"Beginner", "Intermediate", "Advanced", "Expert"}}, order),
	list("links", nil, links...),
	list("languages", nil, text("name", 100), core.Field{Name: "level", Kind: core.Choice, Required: true, Choices: []string{
		"A1 Beginner", "A2 Elementary", "B1 Intermediate", "B2 Upper-Intermediate", "C1 Advanced", "C2 Advanced Proficiency", "Native", "Bilingual"}}),
	list("experience_units", later("to_date", "from_date"), text("title", 120), optional("organization", 120), optional("location", 120),
		optional("description", 0), firstDate, date("to_date"), order),
	list("education_units", later("to_date", "from_date"), core.Field{Name: "id", Kind: core.Number, Lenient: true}, text("institution", 150), optional("degree", 120),
		optional("field_of_study", 120), optional("location", 120), firstDate, date("to_date"), optional("description", 0), order),
	list("portfolio_items", nil, core.Field{Name: "id", Kind: core.Number}, text("title", 150), optional("category", 100), optional("description", 0),
		date("date"), order, list("links", nil, links...)),
	list("certifications", later("expiry_date", "issue_date"), core.Field{Name: "id", Kind: core.Number}, text("name", 150), text("issuing_organization", 150),
		date("issue_date"), date("expiry_date"), optional("credential_id", 100),
		core.Field{Name: "credential_url", Kind: core.URL, Null: true, Blank: true, Max: 200}, order),
	list("awards", nil, text("title", 150), optional("issuer", 150), date("date"), optional("description", 0), order),
	list("custom_sections", nil, text("title", 150), order, list("items", later("to_date", "from_date"), text("title", 150), optional("subtitle", 150),
		date("from_date"), date("to_date"), optional("description", 0), core.Field{Name: "url", Kind: core.URL, Null: true, Blank: true, Max: 200}, order)),
}
