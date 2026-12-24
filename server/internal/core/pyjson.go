package core

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseJSON reads JSON like Python's json module, with the same messages for mistakes.
func ParseJSON(data string) (any, error) {
	if message := badUTF8(data); message != "" {
		return nil, fmt.Errorf("%s", message)
	}
	p := jsonParser{s: data}
	if strings.HasPrefix(data, "\ufeff") {
		return nil, p.fail("Unexpected UTF-8 BOM (decode using utf-8-sig)", 0)
	}
	p.space()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i < len(p.s) {
		return nil, p.fail("Extra data", p.i)
	}
	return v, nil
}

type jsonParser struct {
	s     string
	i     int
	depth int
}

const maxDepth = 900 // Python gives up at about the same depth

func (p *jsonParser) fail(message string, at int) error {
	before := p.s[:at]
	line := strings.Count(before, "\n") + 1
	column := utf8.RuneCountInString(before[strings.LastIndexByte(before, '\n')+1:]) + 1
	return fmt.Errorf("%s: line %d column %d (char %d)", message, line, column, utf8.RuneCountInString(before))
}

func (p *jsonParser) space() {
	for p.i < len(p.s) && strings.IndexByte(" \t\n\r", p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *jsonParser) at(c byte) bool { return p.i < len(p.s) && p.s[p.i] == c }

func (p *jsonParser) value() (any, error) {
	rest := p.s[p.i:]
	if rest == "" {
		return nil, p.fail("Expecting value", p.i)
	}
	switch rest[0] {
	case '"':
		return p.text()
	case '{', '[':
		if p.depth++; p.depth > maxDepth {
			return nil, fmt.Errorf("too many levels")
		}
		defer func() { p.depth-- }()
		if rest[0] == '{' {
			return p.object()
		}
		return p.array()
	}
	for name, v := range map[string]any{"null": nil, "true": true, "false": false} {
		if strings.HasPrefix(rest, name) {
			p.i += len(name)
			return v, nil
		}
	}
	for _, name := range []string{"NaN", "Infinity", "-Infinity"} {
		if strings.HasPrefix(rest, name) {
			return nil, fmt.Errorf("Out of range float values are not JSON compliant: '%s'", name) //nolint:staticcheck // Python's words
		}
	}
	return p.number()
}

func (p *jsonParser) digits(i int) int {
	for i < len(p.s) && p.s[i] >= '0' && p.s[i] <= '9' {
		i++
	}
	return i
}

func (p *jsonParser) number() (any, error) {
	start, i := p.i, p.i
	if p.s[i] == '-' {
		i++
	}
	switch {
	case i < len(p.s) && p.s[i] == '0':
		i++
	case p.digits(i) > i:
		i = p.digits(i)
	default:
		return nil, p.fail("Expecting value", start)
	}
	whole := true
	if i < len(p.s) && p.s[i] == '.' {
		if end := p.digits(i + 1); end > i+1 {
			i, whole = end, false
		}
	}
	if i < len(p.s) && (p.s[i] == 'e' || p.s[i] == 'E') {
		j := i + 1
		if j < len(p.s) && (p.s[j] == '+' || p.s[j] == '-') {
			j++
		}
		if end := p.digits(j); end > j {
			i, whole = end, false
		}
	}
	p.i = i
	text := p.s[start:i]
	if whole {
		if n := len(strings.TrimPrefix(text, "-")); n > 4300 {
			return nil, fmt.Errorf("Exceeds the limit (4300 digits) for integer string conversion: value has %d digits; use sys.set_int_max_str_digits() to increase the limit", n) //nolint:staticcheck
		}
		if text == "-0" {
			text = "0"
		}
		return Int(text), nil
	}
	f, _ := strconv.ParseFloat(text, 64) // too large: infinity, as in Python
	return f, nil
}

func (p *jsonParser) array() (any, error) {
	p.i++
	list := []any{}
	p.space()
	if p.at(']') {
		p.i++
		return list, nil
	}
	for {
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		list = append(list, v)
		p.space()
		if p.at(']') {
			p.i++
			return list, nil
		}
		if !p.at(',') {
			return nil, p.fail("Expecting ',' delimiter", p.i)
		}
		p.i++
		p.space()
	}
}

func (p *jsonParser) object() (any, error) {
	p.i++
	d := &Dict{Values: map[string]any{}}
	p.space()
	if p.at('}') {
		p.i++
		return d, nil
	}
	for {
		if !p.at('"') {
			return nil, p.fail("Expecting property name enclosed in double quotes", p.i)
		}
		key, err := p.text()
		if err != nil {
			return nil, err
		}
		p.space()
		if !p.at(':') {
			return nil, p.fail("Expecting ':' delimiter", p.i)
		}
		p.i++
		p.space()
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		d.set(key, v)
		p.space()
		if p.at('}') {
			p.i++
			return d, nil
		}
		if !p.at(',') {
			return nil, p.fail("Expecting ',' delimiter", p.i)
		}
		p.i++
		p.space()
	}
}

func (p *jsonParser) hex4(at int) (rune, error) { // at: the "u"
	if at+4 >= len(p.s) {
		return 0, p.fail(`Invalid \uXXXX escape`, at)
	}
	v, err := strconv.ParseUint(p.s[at+1:at+5], 16, 16)
	if err != nil || strings.ContainsAny(p.s[at+1:at+5], "+-_") {
		return 0, p.fail(`Invalid \uXXXX escape`, at)
	}
	return rune(v), nil
}

func (p *jsonParser) text() (string, error) {
	begin := p.i
	i := p.i + 1
	from := i
	var b strings.Builder
	for {
		for i < len(p.s) && p.s[i] != '"' && p.s[i] != '\\' && p.s[i] >= 0x20 {
			i++
		}
		if i >= len(p.s) {
			return "", p.fail("Unterminated string starting at", begin)
		}
		if p.s[i] < 0x20 {
			return "", p.fail("Invalid control character at", i)
		}
		if p.s[i] == '"' {
			p.i = i + 1
			if b.Len() == 0 {
				return p.s[from:i], nil
			}
			b.WriteString(p.s[from:i])
			return b.String(), nil
		}
		b.WriteString(p.s[from:i])
		i++ // what follows the backslash
		if i >= len(p.s) {
			return "", p.fail("Unterminated string starting at", begin)
		}
		c := p.s[i]
		if c != 'u' {
			k := strings.IndexByte(`"\/bfnrt`, c)
			if k < 0 {
				return "", p.fail(`Invalid \escape`, i-1)
			}
			b.WriteByte("\"\\/\b\f\n\r\t"[k])
			i++
			from = i
			continue
		}
		r, err := p.hex4(i)
		if err != nil {
			return "", err
		}
		i += 5
		if r >= 0xd800 && r < 0xdc00 && i+5 < len(p.s) && p.s[i] == '\\' && p.s[i+1] == 'u' {
			if low, err := p.hex4(i + 1); err == nil && low >= 0xdc00 && low < 0xe000 {
				r = 0x10000 + (r-0xd800)<<10 + (low - 0xdc00)
				i += 6
			}
		}
		if r >= 0xd800 && r < 0xe000 { // half a pair: kept, so that validation can name it
			b.Write([]byte{0xe0 | byte(r>>12), 0x80 | byte(r>>6)&0x3f, 0x80 | byte(r)&0x3f})
		} else {
			b.WriteRune(r)
		}
		from = i
	}
}

// surrogate finds the first half of a surrogate pair that stands alone.
func surrogate(s string) (rune, bool) {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == 0xed && s[i+1] >= 0xa0 && s[i+1] < 0xc0 {
			return 0xd000 | rune(s[i+1]&0x3f)<<6 | rune(s[i+2]&0x3f), true
		}
	}
	return 0, false
}

// badUTF8 is Python's description of the first broken character. One that is cut off at the end is
// not reported.
func badUTF8(s string) string {
	for i := 0; i < len(s); {
		if s[i] < 0x80 {
			i++
			continue
		}
		if r, size := utf8.DecodeRuneInString(s[i:]); r != utf8.RuneError || size > 1 {
			i += size
			continue
		}
		c, need, low, high := s[i], 0, byte(0x80), byte(0xbf)
		switch {
		case c >= 0xc2 && c <= 0xdf:
			need = 1
		case c >= 0xe0 && c <= 0xef:
			need = 2
		case c >= 0xf0 && c <= 0xf4:
			need = 3
		default:
			return fmt.Sprintf("'utf-8' codec can't decode byte 0x%02x in position %d: invalid start byte", c, i)
		}
		switch c {
		case 0xe0:
			low = 0xa0
		case 0xed:
			high = 0x9f
		case 0xf0:
			low = 0x90
		case 0xf4:
			high = 0x8f
		}
		good := 1
		for ; good <= need && i+good < len(s) && s[i+good] >= low && s[i+good] <= high; good++ {
			low, high = 0x80, 0xbf
		}
		reason := "invalid continuation byte"
		if i+good >= len(s) { // Python reads on and complains about the text without its end
			return ""
		}
		if good == 1 {
			return fmt.Sprintf("'utf-8' codec can't decode byte 0x%02x in position %d: %s", c, i, reason)
		}
		return fmt.Sprintf("'utf-8' codec can't decode bytes in position %d-%d: %s", i, i+good-1, reason)
	}
	return ""
}
