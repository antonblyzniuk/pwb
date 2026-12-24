package admin

import (
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"pwb/internal/cloud"
	"pwb/internal/core"
	"pwb/internal/units"
)

// kind says how a value is shown, checked and written.
type kind int

const (
	text kind = iota
	area
	email
	address
	slug
	number
	boolean
	day
	moment
	oneOf    // `choices`
	refers   // to a row of the model `to`
	manyOf   // `many`
	texts    // a JSON list
	picture  // `place`
	pdf      // `place`
	password // only a link to its own page
)

type choice struct{ value, label string }

// column of a list. `value` is an SQL expression; x is the row.
type column struct {
	label, value string
	kind         kind
	choices      []choice
}

type filter struct {
	label, param, value string
	choices             []choice // nil: whatever there is
}

// field of a form. `name` is the column too.
type field struct {
	group, name, label string
	kind               kind
	required           bool
	null               bool // an empty value is stored as NULL
	max                int  // characters, or the highest number
	choices            []choice
	initial            string // in a new row
	to                 string // "app.name" of the model it refers to
	many               *many
	place              cloud.Place
	fixed              bool // never changed here
	later              bool // not asked for in a new row
	super              bool // only a superuser may change it
}

// many is a many-to-many relation: rows (own, other) in a table.
type many struct{ table, own, other, options string }

// related rows are deleted together with another one. `where` ends in the ids.
type related struct{ model, label, table, where string }

// model is one kind of row: one with pages of its own, or one that is edited on its owner's page.
type model struct {
	app, name, section, single, plural string
	table, repr, order                 string
	fields                             []field
	added                              map[string]string // columns of a new row that the form doesn't have, as SQL
	dates                              [2]string         // the second one must be later than the first
	lists                              []*model          // edited on the same page

	columns []column
	filters []filter
	search  []string
	related []related
	delete  func(b *pgx.Batch, ids []int64)

	key, owner string // in a list: its name in the form, and the column with the owner's id
}

func (m *model) url() string { return "/admin/" + m.app + "/" + m.name + "/" }

func find(name string) *model {
	for _, m := range models {
		if m.app+"."+m.name == name {
			return m
		}
	}
	return nil
}

func same(values ...string) (out []choice) {
	for _, v := range values {
		out = append(out, choice{v, v})
	}
	return out
}

var (
	yesNo       = []choice{{"true", "Yes"}, {"false", "No"}}
	plans       = []choice{{"free", "Free"}, {"pro", "Pro"}, {"pro_plus", "Pro+"}, {"owner", "Owner"}}
	templates   = []choice{{"classic", "Classic"}, {"modern", "Modern"}, {"minimal", "Minimal"}}
	schemes     = []choice{{"dark", "Dark"}, {"light", "Light"}, {"unknown", "Unknown"}}
	connections = []choice{{"4g", "4G"}, {"3g", "3G"}, {"2g", "2G"}, {"slow-2g", "Slow 2G"}, {"unknown", "Unknown"}}
	skillLevels = same("Beginner", "Intermediate", "Advanced", "Expert")
	langLevels  = same("A1 Beginner", "A2 Elementary", "B1 Intermediate", "B2 Upper-Intermediate", "C1 Advanced", "C2 Advanced Proficiency", "Native", "Bilingual")
	small       = 32767

	order   = field{name: "order", label: "Order", kind: number, required: true, max: small, initial: "0"}
	byOrder = `x."order", x.id`
)

const unitName = `(SELECT u.unit_name FROM pwb_pwbunit u WHERE u.id = x.pwb_unit_id)`

const permissions = `SELECT p.id::text, initcap(replace(t.app_label, '_', ' ')) || ' | ' || t.model || ' | ' || p.name
	FROM auth_permission p JOIN django_content_type t ON t.id = p.content_type_id ORDER BY t.app_label, t.model, p.codename`

var users = &model{
	app: "user", name: "user", section: "Accounts", single: "User", plural: "Users",
	table: "user_user", repr: "x.email", order: "x.email",
	columns: []column{{label: "Email", value: "x.email"}, {label: "First name", value: "x.first_name"}, {label: "Last name", value: "x.last_name"},
		{label: "Plan", value: "x.plan", kind: oneOf, choices: plans}, {label: "Staff", value: "x.is_staff", kind: boolean}, {label: "Active", value: "x.is_active", kind: boolean}},
	filters: []filter{{"Staff", "is_staff", "x.is_staff", yesNo}, {"Superuser", "is_superuser", "x.is_superuser", yesNo}, {"Active", "is_active", "x.is_active", yesNo}},
	search:  []string{"x.email", "x.first_name", "x.last_name"},
	fields: []field{
		{name: "email", label: "Email", kind: email, required: true, max: 254},
		{name: "password", label: "Password", kind: password, later: true},
		{group: "Personal info", name: "first_name", label: "First name", required: true, max: 150},
		{group: "Personal info", name: "last_name", label: "Last name", required: true, max: 150},
		{group: "Personal info", name: "profile_picture", label: "Profile picture", kind: picture, null: true, place: cloud.Profile},
		{group: "Personal info", name: "plan", label: "Plan", kind: oneOf, required: true, choices: plans, later: true},
		{group: "Permissions", name: "is_active", label: "Active", kind: boolean, initial: "true"},
		{group: "Permissions", name: "is_staff", label: "Staff: may sign in here", kind: boolean, super: true},
		{group: "Permissions", name: "is_superuser", label: "Superuser: may do everything", kind: boolean, later: true, super: true},
		{group: "Permissions", name: "groups", label: "Groups", kind: manyOf, later: true, super: true,
			many: &many{"user_user_groups", "user_id", "group_id", `SELECT id::text, name FROM auth_group ORDER BY name`}},
		{group: "Permissions", name: "user_permissions", label: "Permissions", kind: manyOf, later: true, super: true,
			many: &many{"user_user_user_permissions", "user_id", "permission_id", permissions}},
		{group: "Important dates", name: "last_login", label: "Last login", kind: moment, null: true, later: true},
	},
	added: map[string]string{"is_superuser": "false", "is_staff": "false", "plan": "'free'", "date_joined": "now()"},
	related: []related{
		{"pwb.pwbunit", "PWB units", "pwb_pwbunit", "owner_id = ANY($1)"},
		{"pwb.pwbunitengagement", "Engagements", "pwb_pwbunitengagement", "pwb_unit_id IN (SELECT id FROM pwb_pwbunit WHERE owner_id = ANY($1))"},
		{"", "Views", "pwb_pwbunitview", "pwb_unit_id IN (SELECT id FROM pwb_pwbunit WHERE owner_id = ANY($1))"},
		{"user.passwordresetcode", "Password reset codes", "user_passwordresetcode", "user_id = ANY($1)"},
		{"", "API keys", "user_apicredential", "user_id = ANY($1)"},
		{"", "Entries in the history", "django_admin_log", "user_id = ANY($1)"},
	},
	delete: func(b *pgx.Batch, ids []int64) {
		units.Delete(b, "owner_id = ANY($1)", ids)
		for _, table := range []string{"user_passwordresetcode", "user_apicredential", "django_admin_log", "user_user_groups", "user_user_user_permissions"} {
			b.Queue(`DELETE FROM `+table+` WHERE user_id = ANY($1)`, ids)
		}
		b.Queue(`DELETE FROM user_user WHERE id = ANY($1)`, ids)
	},
}

var photos = &model{
	app: "pwb", name: "photo", single: "photo", plural: "Photos", key: "photos", owner: "pwb_unit_id",
	table: "pwb_photo", repr: "'Photo ' || x.id", order: "x.id",
	fields: []field{
		{name: "image", label: "Image", kind: picture, null: true, place: cloud.Photo},
		{name: "is_main", label: "Main", kind: boolean},
	},
}

// itemsOf is a list whose rows have lists of their own.
func itemsOf(m *model, items *model) *model {
	m.lists = []*model{items}
	return m
}

var pwbUnits = &model{
	app: "pwb", name: "pwbunit", section: "Profiles", single: "PWB unit", plural: "PWB units",
	table: "pwb_pwbunit", repr: "x.unit_name", order: "x.id DESC",
	columns: []column{{label: "PWB unit", value: "x.unit_name"}},
	fields: []field{
		{name: "unit_name", label: "Unit name", kind: slug, required: true, max: 50},
		{name: "owner_id", label: "Owner", kind: refers, required: true, to: "user.user"},
		{name: "first_name", label: "First name", required: true, max: 63},
		{name: "last_name", label: "Last name", required: true, max: 63},
		{name: "headline", label: "Headline", required: true, max: 120},
		{name: "email", label: "Email", kind: email, required: true, max: 254},
		{name: "phone", label: "Phone", null: true, max: 32},
		{name: "location", label: "Location", null: true, max: 120},
		{name: "about", label: "About", kind: area, null: true},
		{name: "template", label: "Template", kind: oneOf, required: true, choices: templates, initial: "classic"},
		{name: "pdf_resume", label: "PDF resume", kind: pdf, null: true, place: cloud.PDF},
	},
	lists: []*model{
		{app: "pwb", name: "skill", single: "skill", plural: "Skills", key: "skills", owner: "pwb_unit_id", table: "pwb_skill", repr: "x.name", order: byOrder, fields: []field{
			{name: "name", label: "Name", required: true, max: 100},
			{name: "category", label: "Category", null: true, max: 100},
			{name: "level", label: "Level", kind: oneOf, null: true, choices: skillLevels},
			order,
		}},
		{app: "pwb", name: "link", single: "link", plural: "Links", key: "links", owner: "pwb_unit_id", table: "pwb_link", repr: "x.name", order: "x.id", fields: []field{
			{name: "name", label: "Name", required: true, max: 100},
			{name: "url", label: "URL", kind: address, required: true, max: 200},
		}},
		{app: "pwb", name: "language", single: "language", plural: "Languages", key: "languages", owner: "pwb_unit_id", table: "pwb_language", repr: "x.name", order: "x.id", fields: []field{
			{name: "name", label: "Name", required: true, max: 100},
			{name: "level", label: "Level", kind: oneOf, required: true, choices: langLevels},
		}},
		{app: "pwb", name: "experienceunit", single: "experience unit", plural: "Experience units", key: "experience_units", owner: "pwb_unit_id", table: "pwb_experienceunit", repr: "x.title", order: byOrder,
			dates: [2]string{"from_date", "to_date"}, fields: []field{
				{name: "title", label: "Title", required: true, max: 120},
				{name: "organization", label: "Organization", null: true, max: 120},
				{name: "location", label: "Location", null: true, max: 120},
				{name: "description", label: "Description", kind: area, null: true},
				{name: "from_date", label: "From date", kind: day, required: true, null: true},
				{name: "to_date", label: "To date", kind: day, null: true},
				order,
			}},
		itemsOf(&model{app: "pwb", name: "portfolioitem", single: "portfolio item", plural: "Portfolio items", key: "portfolio_items", owner: "pwb_unit_id", table: "pwb_portfolioitem", repr: "x.title", order: byOrder, fields: []field{
			{name: "title", label: "Title", required: true, max: 150},
			{name: "category", label: "Category", null: true, max: 100},
			{name: "description", label: "Description", kind: area, null: true},
			{name: "date", label: "Date", kind: day, null: true},
			{name: "image", label: "Image", kind: picture, null: true, place: cloud.Portfolio},
			order,
		}}, &model{app: "pwb", name: "portfolioitemlink", single: "portfolio item link", plural: "Portfolio item links", key: "links", owner: "portfolio_item_id", table: "pwb_portfolioitemlink", repr: "x.name", order: "x.id", fields: []field{
			{name: "name", label: "Name", required: true, max: 100},
			{name: "url", label: "URL", kind: address, required: true, max: 200},
		}}),
		{app: "pwb", name: "educationunit", single: "education unit", plural: "Education units", key: "education_units", owner: "pwb_unit_id", table: "pwb_educationunit", repr: "x.institution", order: byOrder,
			dates: [2]string{"from_date", "to_date"}, fields: []field{
				{name: "institution", label: "Institution", required: true, max: 150},
				{name: "degree", label: "Degree", null: true, max: 120},
				{name: "field_of_study", label: "Field of study", null: true, max: 120},
				{name: "location", label: "Location", null: true, max: 120},
				{name: "from_date", label: "From date", kind: day, required: true, null: true},
				{name: "to_date", label: "To date", kind: day, null: true},
				{name: "image", label: "Image", kind: picture, null: true, place: cloud.Education},
				{name: "description", label: "Description", kind: area, null: true},
				order,
			}},
		{app: "pwb", name: "certification", single: "certification", plural: "Certifications", key: "certifications", owner: "pwb_unit_id", table: "pwb_certification", repr: "x.name", order: byOrder,
			dates: [2]string{"issue_date", "expiry_date"}, fields: []field{
				{name: "name", label: "Name", required: true, max: 150},
				{name: "issuing_organization", label: "Issuing organization", required: true, max: 150},
				{name: "issue_date", label: "Issue date", kind: day, null: true},
				{name: "expiry_date", label: "Expiry date", kind: day, null: true},
				{name: "credential_id", label: "Credential id", null: true, max: 100},
				{name: "credential_url", label: "Credential URL", kind: address, null: true, max: 200},
				{name: "image", label: "Image", kind: picture, null: true, place: cloud.Certification},
				order,
			}},
		{app: "pwb", name: "award", single: "award", plural: "Awards", key: "awards", owner: "pwb_unit_id", table: "pwb_award", repr: "x.title", order: byOrder, fields: []field{
			{name: "title", label: "Title", required: true, max: 150},
			{name: "issuer", label: "Issuer", null: true, max: 150},
			{name: "date", label: "Date", kind: day, null: true},
			{name: "description", label: "Description", kind: area, null: true},
			order,
		}},
		itemsOf(&model{app: "pwb", name: "customsection", single: "custom section", plural: "Custom sections", key: "custom_sections", owner: "pwb_unit_id", table: "pwb_customsection", repr: "x.title", order: byOrder, fields: []field{
			{name: "title", label: "Title", required: true, max: 150},
			order,
		}}, &model{app: "pwb", name: "customsectionitem", single: "custom section item", plural: "Custom section items", key: "items", owner: "section_id", table: "pwb_customsectionitem", repr: "x.title", order: byOrder,
			dates: [2]string{"from_date", "to_date"}, fields: []field{
				{name: "title", label: "Title", required: true, max: 150},
				{name: "subtitle", label: "Subtitle", null: true, max: 150},
				{name: "from_date", label: "From date", kind: day, null: true},
				{name: "to_date", label: "To date", kind: day, null: true},
				{name: "description", label: "Description", kind: area, null: true},
				{name: "url", label: "URL", kind: address, null: true, max: 200},
				order,
			}}),
		photos,
	},
	related: []related{
		{"pwb.pwbunitengagement", "Engagements", "pwb_pwbunitengagement", "pwb_unit_id = ANY($1)"},
		{"", "Views", "pwb_pwbunitview", "pwb_unit_id = ANY($1)"},
	},
	delete: func(b *pgx.Batch, ids []int64) { units.Delete(b, "id = ANY($1)", ids) },
}

var models = []*model{
	users,
	{
		app: "user", name: "passwordresetcode", section: "Accounts", single: "Password reset code", plural: "Password reset codes",
		table: "user_passwordresetcode", repr: `'Code ' || x.id`, order: "x.id DESC",
		columns: []column{{label: "User", value: `(SELECT u.email FROM user_user u WHERE u.id = x.user_id)`}, {label: "Created at", value: "x.created_at", kind: moment},
			{label: "Expires at", value: "x.expires_at", kind: moment}, {label: "Used", value: "x.is_used", kind: boolean}},
		filters: []filter{{"Used", "is_used", "x.is_used", yesNo}},
		search:  []string{`(SELECT u.email FROM user_user u WHERE u.id = x.user_id)`},
		fields: []field{
			{name: "user_id", label: "User", kind: refers, required: true, to: "user.user"},
			{name: "code", label: "Code", required: true, max: 6},
			{name: "expires_at", label: "Expires at", kind: moment, required: true, null: true},
			{name: "is_used", label: "Used", kind: boolean},
		},
		added: map[string]string{"created_at": "now()"},
	},
	pwbUnits,
	{
		app: "pwb", name: "pwbunitengagement", section: "Profiles", single: "Engagement", plural: "Engagements",
		table: "pwb_pwbunitengagement", repr: unitName + ` || ' engagement [' || left(x.session_id, 8) || ']'`, order: "x.timestamp DESC, x.id DESC",
		columns: []column{{label: "PWB unit", value: unitName}, {label: "Timestamp", value: "x.timestamp", kind: moment}, {label: "Device type", value: "x.device_type"},
			{label: "Time on page", value: "x.time_on_page", kind: number}, {label: "Scroll depth", value: "x.scroll_depth", kind: number}, {label: "PDF downloaded", value: "x.pdf_downloaded", kind: boolean}},
		filters: []filter{{"Device type", "device_type", "x.device_type", nil}, {"Color scheme", "color_scheme", "x.color_scheme", schemes},
			{"PDF downloaded", "pdf_downloaded", "x.pdf_downloaded", yesNo}, {"Email clicked", "email_clicked", "x.email_clicked", yesNo}, {"Phone clicked", "phone_clicked", "x.phone_clicked", yesNo}},
		search: []string{unitName, "x.session_id", "x.referrer", "x.timezone", "x.language"},
		fields: []field{
			{name: "pwb_unit_id", label: "PWB unit", kind: refers, required: true, to: "pwb.pwbunit"},
			{name: "timestamp", label: "Timestamp", kind: moment, fixed: true, later: true},
			{name: "session_id", label: "Session id", max: 64},
			{name: "ip_hash", label: "IP hash", max: 64},
			{name: "device_type", label: "Device type", max: 10},
			{name: "referrer", label: "Referrer", max: 200},
			{name: "page_url", label: "Page URL", max: 500},
			{name: "time_on_page", label: "Time on page (seconds)", kind: number, null: true, max: 2147483647},
			{name: "scroll_depth", label: "Scroll depth (%)", kind: number, null: true, max: small},
			{name: "screen_width", label: "Screen width", kind: number, null: true, max: small},
			{name: "screen_height", label: "Screen height", kind: number, null: true, max: small},
			{name: "viewport_width", label: "Viewport width", kind: number, null: true, max: small},
			{name: "viewport_height", label: "Viewport height", kind: number, null: true, max: small},
			{name: "language", label: "Language", max: 20},
			{name: "timezone", label: "Timezone", max: 60},
			{name: "color_scheme", label: "Color scheme", kind: oneOf, choices: schemes},
			{name: "connection_type", label: "Connection type", kind: oneOf, choices: connections},
			{name: "pdf_downloaded", label: "PDF downloaded", kind: boolean},
			{name: "email_clicked", label: "Email clicked", kind: boolean},
			{name: "phone_clicked", label: "Phone clicked", kind: boolean},
			{name: "links_clicked", label: "Links clicked", kind: texts, initial: "[]"},
			{name: "sections_viewed", label: "Sections viewed", kind: texts, initial: "[]"},
		},
		added: map[string]string{"timestamp": "now()"},
	},
	{
		app: "team", name: "teammate", section: "Team", single: "Teammate", plural: "Teammates",
		table: "team_teammate", repr: "x.first_name || ' ' || x.last_name", order: "x.id DESC",
		columns: []column{{label: "First name", value: "x.first_name"}, {label: "Last name", value: "x.last_name"}},
		search:  []string{"x.first_name", "x.last_name"},
		fields: []field{
			{name: "first_name", label: "First name", required: true, max: 100},
			{name: "last_name", label: "Last name", required: true, max: 100},
			{name: "project_roles", label: "Project roles", kind: manyOf, required: true,
				many: &many{"team_teammate_project_roles", "teammate_id", "projectrole_id", `SELECT id::text, name FROM team_projectrole ORDER BY id`}},
			{name: "email", label: "Email", kind: email, required: true, max: 254},
			{name: "story", label: "Story", kind: area, null: true},
			{name: "date_of_birth", label: "Date of birth", kind: day, null: true},
			{name: "photo", label: "Photo", kind: picture, null: true, place: cloud.Teammate},
		},
		lists: []*model{{app: "team", name: "link", single: "link", plural: "Links", key: "links", owner: "teammate_id", table: "team_link", repr: "x.name", order: "x.id", fields: []field{
			{name: "name", label: "Name", required: true, max: 100},
			{name: "link", label: "Link", kind: address, null: true, max: 200},
		}}},
		related: []related{{"team.link", "Links", "team_link", "teammate_id = ANY($1)"}},
		delete: func(b *pgx.Batch, ids []int64) {
			b.Queue(`DELETE FROM team_link WHERE teammate_id = ANY($1)`, ids)
			b.Queue(`DELETE FROM team_teammate_project_roles WHERE teammate_id = ANY($1)`, ids)
			b.Queue(`DELETE FROM team_teammate WHERE id = ANY($1)`, ids)
		},
	},
	{
		app: "team", name: "projectrole", section: "Team", single: "Project role", plural: "Project roles",
		table: "team_projectrole", repr: "x.name", order: "x.id DESC",
		columns: []column{{label: "Name", value: "x.name"}},
		search:  []string{"x.name"},
		fields:  []field{{name: "name", label: "Name", required: true, max: 100}},
		related: []related{{"", "Given to teammates", "team_teammate_project_roles", "projectrole_id = ANY($1)"}},
		delete: func(b *pgx.Batch, ids []int64) {
			b.Queue(`DELETE FROM team_teammate_project_roles WHERE projectrole_id = ANY($1)`, ids)
			b.Queue(`DELETE FROM team_projectrole WHERE id = ANY($1)`, ids)
		},
	},
	{
		app: "team", name: "link", section: "Team", single: "Link", plural: "Links",
		table: "team_link", repr: `x.name || (SELECT ' (' || t.first_name || ' ' || t.last_name || ')' FROM team_teammate t WHERE t.id = x.teammate_id)`, order: "x.id DESC",
		columns: []column{{label: "Name", value: "x.name"}},
		search:  []string{"x.name"},
		fields: []field{
			{name: "name", label: "Name", required: true, max: 100},
			{name: "teammate_id", label: "Teammate", kind: refers, required: true, to: "team.teammate"},
			{name: "link", label: "Link", kind: address, null: true, max: 200},
		},
	},
}

// remove adds the statements that delete rows and what belongs to them.
func (m *model) remove(b *pgx.Batch, ids []int64) {
	if m.delete != nil {
		m.delete(b, ids)
		return
	}
	for _, list := range m.lists {
		b.Queue(`DELETE FROM `+list.table+` WHERE `+list.owner+` = ANY($1)`, ids)
	}
	b.Queue(`DELETE FROM `+m.table+` WHERE id = ANY($1)`, ids)
}

// asField is the rule that the API has for the same value.
func (fd *field) asField() core.Field {
	f := core.Field{Name: fd.name, Max: fd.max}
	switch fd.kind {
	case email:
		f.Kind = core.Email
	case address:
		f.Kind = core.URL
	case slug:
		f.Kind = core.Slug
	case day:
		f.Kind = core.Date
	case number:
		f.Kind, f.Max, f.High = core.Number, 0, int64(fd.max)
	case oneOf:
		f.Kind, f.Max = core.Choice, 0
		for _, c := range fd.choices {
			f.Choices = append(f.Choices, c.value)
		}
	}
	return f
}

func (fd *field) known(value string) bool {
	return slices.ContainsFunc(fd.choices, func(c choice) bool { return c.value == value })
}

// quoted is a column's name in SQL.
func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, "") + `"` }
