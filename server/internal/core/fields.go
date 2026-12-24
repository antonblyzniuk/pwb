package core

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Validation with the rules, the order and the texts of Django REST framework, which the first
// version of the API used: all mistakes of a request come together.

type Kind int

const (
	Text Kind = iota
	Email
	Slug
	URL
	Number
	Boolean
	Date
	Choice
	Texts // a list of texts
	Items // a list of objects with Fields
	Image // a file
)

// Field describes one value of an input.
type Field struct {
	Name     string
	Kind     Kind
	Required bool
	Null     bool // may be null
	Blank    bool // may be ""
	Max      int  // characters, or elements of a list; 0: any
	ItemMax  int  // characters of each text in Texts
	Low      int64
	High     int64 // 0: any number
	Choices  []string
	Default  any     // of an optional field, when it must have a value
	Fields   []Field // of each object in Items
	Check    func(d *Dict) *Object
	Lenient  bool                        // a wrong value counts as no value
	Then     func(value string) Messages // more checks for a text that is fine so far
}

// Object is a JSON object whose keys keep their order: {"field": ["message"]}.
type Object []Pair

type Pair struct {
	Key   string
	Value any
}

// Messages are what is wrong with one field.
type Messages []string

const (
	required = "This field is required."
	noNull   = "This field may not be null."
	noBlank  = "This field may not be blank."
	badEmail = "Enter a valid email address."
	badSlug  = `Enter a valid "slug" consisting of letters, numbers, underscores or hyphens.`
	badURL   = "Enter a valid URL."
)

type missing struct{}

// find is the raw value of a field in the input.
func (f *Field) find(in any, partial bool) any {
	if d, ok := in.(*Dict); ok {
		if v, there := d.Values[f.Name]; there {
			return v
		}
		return missing{}
	}
	form, ok := in.(*Form)
	if !ok {
		return missing{}
	}
	switch f.Kind {
	case Items:
		if list, ok := form.list(f.Name); ok {
			return list
		}
		return missing{}
	case Texts:
		if list := form.values[f.Name]; len(list) > 0 {
			return list
		}
		if list, ok := form.list(f.Name); ok && !partial {
			return list
		}
		return missing{}
	}
	v, there := form.last(f.Name)
	switch {
	case !there && f.Kind == Boolean && !partial:
		return false
	case !there:
		return missing{}
	case v == "" && f.Null && !f.Blank:
		return nil
	case v == "" && !f.Null && !f.Required && !f.Blank:
		return missing{}
	}
	return v
}

// Validate checks an input. It returns the values of the fields that were sent (or have a
// default), or what is wrong. Partial: nothing is required.
func Validate(fields []Field, in any, partial bool) (*Dict, *Object) {
	if in == nil {
		return nil, &Object{{"non_field_errors", Messages{"No data provided"}}}
	}
	return validateObject(fields, nil, in, partial)
}

func validateObject(fields []Field, check func(*Dict) *Object, in any, partial bool) (*Dict, *Object) {
	switch in.(type) {
	case *Dict, *Form:
	default:
		return nil, &Object{{"non_field_errors", Messages{"Invalid data. Expected a dictionary, but got " + typeName(in) + "."}}}
	}
	out := &Dict{Values: make(map[string]any, len(fields))}
	var wrong Object
	for i := range fields {
		f := &fields[i]
		v, problem := f.validate(f.find(in, partial), partial)
		if problem != nil {
			if !f.Lenient {
				wrong = append(wrong, Pair{f.Name, problem})
			}
		} else if v != (missing{}) {
			out.set(f.Name, v)
		}
	}
	if wrong != nil {
		return nil, &wrong
	}
	if check != nil {
		if problem := check(out); problem != nil {
			return nil, problem
		}
	}
	return out, nil
}

func (f *Field) validate(v any, partial bool) (any, any) {
	if f.Kind <= URL && v != (missing{}) && Strip(Str(v)) == "" {
		if !f.Blank {
			return nil, Messages{noBlank}
		}
		return "", nil
	}
	switch v {
	case missing{}:
		switch {
		case partial:
			return v, nil
		case f.Required:
			return nil, Messages{required}
		case f.Default != nil:
			return f.Default, nil
		}
		return v, nil
	case nil:
		if !f.Null {
			return nil, Messages{noNull}
		}
		return nil, nil
	}
	switch f.Kind {
	case Number:
		return f.number(v)
	case Boolean:
		return boolean(v)
	case Date:
		if s, ok := v.(string); ok {
			if date, ok := parseDate(s); ok {
				return date, nil
			}
		}
		return nil, Messages{"Date has wrong format. Use one of these formats instead: YYYY-MM-DD."}
	case Choice:
		text := Str(v)
		if text == "" && f.Blank {
			return "", nil
		}
		for _, choice := range f.Choices {
			if choice == text {
				return text, nil
			}
		}
		return nil, Messages{fmt.Sprintf(`"%s" is not a valid choice.`, text)}
	case Texts:
		return f.texts(v, partial)
	case Items:
		return f.items(v, partial)
	case Image:
		u, ok := v.(*Upload)
		if !ok {
			return nil, Messages{"The submitted data was not a file. Check the encoding type on the form."}
		}
		if problem := checkPicture(u); problem != "" {
			return nil, Messages{problem}
		}
		return u, nil
	}
	return f.text(v)
}

func (f *Field) text(v any) (any, any) {
	switch v.(type) {
	case string, Int, float64:
	default:
		return nil, Messages{map[Kind]string{Text: "Not a valid string.", Email: badEmail, Slug: badSlug, URL: badURL}[f.Kind]}
	}
	s := Strip(Str(v))
	var wrong Messages
	if f.Max > 0 && len(s) > f.Max && utf8.RuneCountInString(s) > f.Max {
		wrong = append(wrong, fmt.Sprintf("Ensure this field has no more than %d characters.", f.Max))
	}
	if strings.ContainsRune(s, 0) {
		wrong = append(wrong, "Null characters are not allowed.")
	}
	if r, ok := surrogate(s); ok {
		wrong = append(wrong, fmt.Sprintf("Surrogate characters are not allowed: U+%04X.", r))
	}
	switch {
	case f.Kind == Email && !validEmail(s):
		wrong = append(wrong, badEmail)
	case f.Kind == Slug && !IsSlug(s):
		wrong = append(wrong, badSlug)
	case f.Kind == URL && !validURL(s):
		wrong = append(wrong, badURL)
	}
	if wrong == nil && f.Then != nil {
		wrong = f.Then(s)
	}
	if wrong != nil {
		return nil, wrong
	}
	return s, nil
}

func (f *Field) number(v any) (any, any) {
	if s, ok := v.(string); ok && utf8.RuneCountInString(s) > 1000 {
		return nil, Messages{"String value too large."}
	}
	// "3.0" and "3." count as 3.
	text := strings.TrimRightFunc(Str(v), IsSpace)
	if cut := strings.TrimRight(text, "0"); strings.HasSuffix(cut, ".") {
		text = cut[:len(cut)-1]
	}
	n, ok := parseInt(text)
	if !ok {
		return nil, Messages{"A valid integer is required."}
	}
	if f.High != 0 {
		if value := n.Int64(); value > f.High {
			return nil, Messages{fmt.Sprintf("Ensure this value is less than or equal to %d.", f.High)}
		} else if value < f.Low {
			return nil, Messages{fmt.Sprintf("Ensure this value is greater than or equal to %d.", f.Low)}
		}
	}
	return n.Int64(), nil
}

func boolean(v any) (any, any) {
	switch text := v.(type) {
	case bool:
		return text, nil
	case string:
		v = Strip(text)
	case Int, float64:
		v = strings.TrimSuffix(Str(v), ".0")
	default:
		return nil, Messages{"Must be a valid boolean."}
	}
	switch v {
	case "t", "y", "yes", "true", "on", "1", "T", "Y", "YES", "Yes", "TRUE", "True", "ON", "On":
		return true, nil
	case "f", "n", "no", "false", "off", "0", "F", "N", "NO", "No", "FALSE", "False", "OFF", "Off", "-0":
		return false, nil
	}
	return nil, Messages{"Must be a valid boolean."}
}

func (f *Field) texts(v any, partial bool) (any, any) {
	list, ok := v.([]any)
	if !ok {
		return nil, Messages{fmt.Sprintf(`Expected a list of items but got type "%s".`, typeName(v))}
	}
	child := Field{Max: f.ItemMax}
	out := make([]string, 0, len(list))
	var wrong Object
	for i, item := range list {
		text, problem := child.validate(item, partial)
		if problem != nil {
			wrong = append(wrong, Pair{strconv.Itoa(i), problem})
			continue
		}
		out = append(out, text.(string))
	}
	if wrong != nil {
		return nil, wrong
	}
	if len(out) > f.Max {
		return nil, Messages{fmt.Sprintf("Ensure this field has no more than %d elements.", f.Max)}
	}
	return out, nil
}

func (f *Field) items(v any, partial bool) (any, any) {
	list, ok := v.([]any)
	if !ok {
		return nil, Object{{"non_field_errors", Messages{fmt.Sprintf(`Expected a list of items but got type "%s".`, typeName(v))}}}
	}
	out := make([]*Dict, 0, len(list))
	problems := make([]any, len(list))
	wrong := false
	for i, item := range list {
		problems[i] = Object{}
		if item == nil {
			problems[i], wrong = Messages{noNull}, true
			continue
		}
		d, problem := validateObject(f.Fields, f.Check, item, partial)
		if problem != nil {
			problems[i], wrong = *problem, true
			continue
		}
		out = append(out, d)
	}
	if wrong {
		return nil, problems
	}
	return out, nil
}

// --- dates -------------------------------------------------------------------------------------------

// parseDate reads what Python's date.fromisoformat does, and 2020-1-2.
func parseDate(s string) (string, bool) {
	number := func(text string) (int, bool) {
		n := 0
		for _, r := range text {
			d, ok := digit(r)
			if !ok {
				return 0, false
			}
			n = n*10 + int(d-'0')
		}
		return n, text != ""
	}
	date := func(year, month, day int) (string, bool) {
		t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		if year < 1 || t.Year() != year || int(t.Month()) != month || t.Day() != day {
			return "", false
		}
		return t.Format(time.DateOnly), true
	}
	ascii := strings.Trim(s, "0123456789-W") == ""
	if ascii && len(s) >= 7 && (s[4] == 'W' || strings.HasPrefix(s[4:], "-W")) {
		rest := strings.TrimPrefix(s[4:], "-")[1:]
		weekday, ok3 := 1, true
		if len(rest) > 2 {
			day := rest[2:]
			if s[4] == '-' {
				if day[0] != '-' {
					return "", false
				}
				day = day[1:]
			}
			if len(day) != 1 {
				return "", false
			}
			weekday, ok3 = number(day)
		}
		year, ok1 := number(s[:4])
		if len(rest) < 2 || !ok1 || !ok3 || year < 1 || weekday < 1 || weekday > 7 {
			return "", false
		}
		week, ok2 := number(rest[:2])
		if !ok2 || week < 1 || week > 53 {
			return "", false
		}
		fourth := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC) // is always in week 1
		monday := fourth.AddDate(0, 0, -(int(fourth.Weekday())+6)%7)
		t := monday.AddDate(0, 0, (week-1)*7+weekday-1)
		if y, w := t.ISOWeek(); y != year || w != week || t.Year() < 1 || t.Year() > 9999 {
			return "", false
		}
		return t.Format(time.DateOnly), true
	}
	if ascii && len(s) == 8 && !strings.Contains(s, "-") {
		s = s[:4] + "-" + s[4:6] + "-" + s[6:]
	}
	parts := strings.Split(strings.TrimSuffix(s, "\n"), "-")
	if len(parts) != 3 || utf8.RuneCountInString(parts[0]) != 4 || utf8.RuneCountInString(parts[1]) > 2 || utf8.RuneCountInString(parts[2]) > 2 {
		return "", false
	}
	year, ok1 := number(parts[0])
	month, ok2 := number(parts[1])
	day, ok3 := number(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return "", false
	}
	return date(year, month, day)
}

// --- names, addresses --------------------------------------------------------------------------------

// IsSlug: ASCII letters, digits, "-" and "_".
func IsSlug(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; !isAlnum(rune(c)) && c != '-' && c != '_' {
			return false
		}
	}
	return s != ""
}

func isAlpha(r rune) bool { return r|0x20 >= 'a' && r|0x20 <= 'z' }
func isAlnum(r rune) bool { return isAlpha(r) || r >= '0' && r <= '9' }

// label checks one part of a domain name: 1 to 63 letters (of any language), digits and "-", which
// is not first or last.
func label(s string, letter func(rune) bool) bool {
	n := 0
	for _, r := range s {
		if !letter(r) && r != '-' && (r < 0xa1 || r > 0xffff) {
			return false
		}
		n++
	}
	return n >= 1 && n <= 63 && s[0] != '-' && s[len(s)-1] != '-'
}

func validDomain(s string, dotAtEnd bool) bool {
	if dotAtEnd {
		s = strings.TrimSuffix(s, ".")
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return false
	}
	last := parts[len(parts)-1]
	for _, part := range parts[:len(parts)-1] {
		if !label(part, isAlnum) {
			return false
		}
	}
	if label(last, isAlpha) && utf8.RuneCountInString(last) >= 2 {
		return true
	}
	return len(last) > 4 && strings.EqualFold(last[:4], "xn--") && label(last, isAlnum) && isASCII(last)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func validEmail(s string) bool {
	at := strings.LastIndexByte(s, '@')
	if at < 0 || utf8.RuneCountInString(s) > 320 {
		return false
	}
	name, domain := s[:at], s[at+1:]
	if !dotAtom(name) && !quoted(name) {
		return false
	}
	if domain == "localhost" || validDomain(domain, false) {
		return true
	}
	if inner, ok := strings.CutPrefix(domain, "["); ok {
		if inner, ok = strings.CutSuffix(inner, "]"); ok {
			ip, err := netip.ParseAddr(inner)
			return err == nil && ip.Zone() == ""
		}
	}
	return false
}

func dotAtom(s string) bool {
	for part := range strings.SplitSeq(s, ".") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !isAlnum(r) && !strings.ContainsRune("-!#$%&'*+/=?^_`{}|~", r) && !strings.ContainsRune("ſ\u212aİı", r) { // (Python's regexes take the last ones for s, k and i)
				return false
			}
		}
	}
	return true
}

func quoted(s string) bool {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return false
	}
	s = s[1 : len(s)-1]
	for i := 0; i < len(s); i++ {
		c := s[i]
		plain := c >= 1 && c <= 8 || c == 0x0b || c == 0x0c || c >= 0x0e && c <= 0x1f || c == '!' || c >= '#' && c <= '[' || c >= ']' && c <= 0x7f
		if c == '\\' {
			if i++; i >= len(s) {
				return false
			}
			c = s[i]
			plain = c >= 1 && c <= 9 || c == 0x0b || c == 0x0c || c >= 0x0e && c <= 0x7f
		}
		if !plain {
			return false
		}
	}
	return true
}

func validURL(s string) bool {
	if strings.ContainsAny(s, "\t\r\n") || utf8.RuneCountInString(s) > 2048 {
		return false
	}
	scheme, rest, ok := strings.Cut(s, "://")
	switch strings.ToLower(scheme) {
	case "http", "https", "ftp", "ftps":
	default:
		return false
	}
	if !ok || strings.IndexFunc(rest, IsSpace) >= 0 {
		return false
	}
	// "user:password@" may come first. The first version took "?" and "#" as a part of it, if there
	// was a name before them.
	if user, after, ok := strings.Cut(rest, "@"); ok && user != "" && !strings.ContainsAny(user, "/[]") && strings.IndexAny(user, "?#:") != 0 && strings.Count(user, ":") < 2 && validHost(after) {
		return true
	}
	return validHost(rest)
}

// validHost checks the text up to the path: a name or address, and maybe a port.
func validHost(rest string) bool {
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	if i := strings.LastIndexByte(host, ':'); i > strings.LastIndexByte(host, ']') {
		port := host[i+1:]
		if port == "" || len(port) > 5 || strings.Trim(port, "0123456789") != "" {
			return false
		}
		host = host[:i]
	}
	if utf8.RuneCountInString(host) > 253 {
		return false
	}
	if inner, ok := strings.CutPrefix(host, "["); ok {
		inner, ok = strings.CutSuffix(inner, "]")
		ip, err := netip.ParseAddr(inner)
		return ok && err == nil && ip.Is6() && ip.Zone() == ""
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() {
		return true
	}
	return strings.EqualFold(host, "localhost") || validDomain(host, true)
}
