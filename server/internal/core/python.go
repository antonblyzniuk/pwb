package core

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The API's texts quote values the way Python prints them, and its JSON errors are Python's. The
// input is therefore read into these types: nil, bool, Int, float64, string, []any and *Dict.

// Int is a whole number of any size, as text.
type Int string

// Dict is a JSON object that remembers the order of its keys.
type Dict struct {
	Keys   []string
	Values map[string]any
}

func (d *Dict) set(key string, value any) {
	if _, there := d.Values[key]; !there {
		d.Keys = append(d.Keys, key)
	}
	d.Values[key] = value
}

// IsSpace is Python's str.isspace for one character.
func IsSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// Strip is Python's str.strip.
func Strip(s string) string { return strings.TrimFunc(s, IsSpace) }

// Cut keeps the first n characters, like s[:n] in Python.
func Cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case Int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []any:
		return "list"
	case *Dict:
		return "dict"
	case *Form:
		return "QueryDict"
	}
	return "InMemoryUploadedFile"
}

// Str is Python's str(v).
func Str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return repr(v)
}

func repr(v any) string {
	switch v := v.(type) {
	case bool:
		if v {
			return "True"
		}
		return "False"
	case Int:
		return string(v)
	case float64:
		return floatRepr(v)
	case string:
		return stringRepr(v)
	case []any:
		parts := make([]string, len(v))
		for i := range v {
			parts[i] = repr(v[i])
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *Dict:
		parts := make([]string, len(v.Keys))
		for i, k := range v.Keys {
			parts[i] = repr(k) + ": " + repr(v.Values[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case *Upload:
		return v.Name
	}
	return "None"
}

func floatRepr(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	digits := strconv.FormatFloat(f, 'e', -1, 64)
	mantissa, exponent, _ := strings.Cut(digits, "e")
	if e, _ := strconv.Atoi(exponent); f == 0 || e >= -4 && e < 16 {
		out := strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(out, ".") {
			out += ".0"
		}
		return out
	}
	return mantissa + "e" + exponent
}

func stringRepr(s string) string {
	quote := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 && i+2 < len(s) { // half of a surrogate pair
			b.WriteString(`\u` + strconv.FormatInt(int64(s[i]&0xf)<<12|int64(s[i+1]&0x3f)<<6|int64(s[i+2]&0x3f), 16))
			i += 3
			continue
		}
		i += size
		hex := func(prefix string, width int) {
			h := strconv.FormatInt(int64(r), 16)
			b.WriteString(prefix + strings.Repeat("0", width-len(h)) + h)
		}
		switch {
		case r == rune(quote) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == ' ' || unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			hex(`\x`, 2)
		case r < 0x10000:
			hex(`\u`, 4)
		default:
			hex(`\U`, 8)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// parseInt is Python's int(str(v)) after the API has cut off ".0": any digits, single underscores
// between them, spaces around. The result is a plain decimal number.
func parseInt(text string) (Int, bool) {
	text = Strip(text)
	sign := ""
	if text != "" && (text[0] == '-' || text[0] == '+') {
		if text[0] == '-' {
			sign = "-"
		}
		text = text[1:]
	}
	digits := make([]byte, 0, len(text))
	underscore := true // not allowed at the start
	for _, r := range text {
		if r == '_' {
			if underscore {
				return "", false
			}
			underscore = true
			continue
		}
		d, ok := digit(r)
		if !ok {
			return "", false
		}
		digits = append(digits, d)
		underscore = false
	}
	if underscore {
		return "", false
	}
	out := strings.TrimLeft(string(digits), "0")
	if out == "" {
		return "0", true
	}
	return Int(sign + out), true
}

// digit reads a decimal digit of any script. Unicode keeps the ten digits of a script together.
func digit(r rune) (byte, bool) {
	if r < 0x80 {
		return byte(r), r >= '0' && r <= '9'
	}
	for _, t := range unicode.Nd.R16 {
		if r >= rune(t.Lo) && r <= rune(t.Hi) {
			return '0' + byte((r-rune(t.Lo))%10), true
		}
	}
	for _, t := range unicode.Nd.R32 {
		if r >= rune(t.Lo) && r <= rune(t.Hi) {
			return '0' + byte((r-rune(t.Lo))%10), true
		}
	}
	return 0, false
}

// IsDigit is Python's str.isdigit for one character.
func IsDigit(r rune) bool {
	_, ok := digit(r)
	return ok || strings.ContainsRune("¹²³⁰⁴⁵⁶⁷⁸⁹₀₁₂₃₄₅₆₇₈₉", r)
}

// Int64 is the number, or the nearest one that fits.
func (n Int) Int64() int64 {
	v, _ := strconv.ParseInt(string(n), 10, 64) // out of range: the largest or smallest
	return v
}

// WholeNumber is Python's int(text), as far as it fits.
func WholeNumber(text string) (int64, bool) {
	n, ok := parseInt(text)
	return n.Int64(), ok
}

// IsID: the text is a number that a row can have.
func IsID(text string) bool {
	return text != "" && len(text) < 19 && strings.Trim(text, "0123456789") == ""
}
