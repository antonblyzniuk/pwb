package core

import "testing"

func TestPythonText(t *testing.T) {
	for in, want := range map[string]string{
		`1e22`: "1e+22", `1.50`: "1.5", `1e400`: "inf", `-0.0`: "-0.0", `1E-7`: "1e-07", `123456789012345680000.0`: "1.2345678901234568e+20", `0.0001`: "0.0001",
		`["a'b", null, true, {"k": [1.0]}]`: `["a'b", None, True, {'k': [1.0]}]`, `["\n\u0001\ud800é"]`: `['\n\x01\ud800é']`,
	} {
		v, err := ParseJSON(in)
		if err != nil {
			t.Fatal(in, err)
		}
		if got := Str(v); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestDates(t *testing.T) {
	for in, want := range map[string]string{
		"2020-01-02": "2020-01-02", "2020-1-2": "2020-01-02", "20200102": "2020-01-02", "2020-W01-1": "2019-12-30", "2020W011": "2019-12-30", "2020-W01": "2019-12-30",
		"2020-W53-7": "2021-01-03", "2021-W53-1": "", "2020-02-30": "", "0000-01-01": "", "2020-01-02\n": "2020-01-02", "2020-01": "", "": "", "2020-W": "", "2020W01-1": "", "٢٠٢٠-٠١-٠٢": "2020-01-02",
	} {
		if got, _ := parseDate(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func FuzzInput(f *testing.F) {
	f.Add(`{"a": ["\ud83d\ude00", 1.5e3, -0, null]}`)
	f.Fuzz(func(t *testing.T, s string) {
		if v, err := ParseJSON(s); err == nil {
			_ = Str(v)
		}
		parseDate(s)
		validURL(s)
		validEmail(s)
		parseInt(s)
		ParseQuery(s)
	})
}

// Python counts four control characters as white space, Go doesn't.
func TestStrip(t *testing.T) {
	if got := Strip("\x1c\u00a0 a b \x1f\u3000"); got != "a b" {
		t.Errorf("%q", got)
	}
}
