package cloud

import (
	"testing"

	"pwb/internal/core"
)

func TestSign(t *testing.T) {
	got := Sign([]string{"folder=PWBUnit_photos_pwb", "timestamp=1798114366", "transformation=c_limit,f_auto,h_1200,q_auto,w_1200", "type=upload"}, "1")
	if want := "39bdd6d3a176990b0dd2e97ebe06050bd8905999"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The addresses that the first version gave for the same texts in the database.
func TestURL(t *testing.T) {
	c := core.Cloud{Name: "demo"}
	for stored, want := range map[string]string{
		"image/upload/v1700000000/PWBUnit_photos_pwb/abc123.jpg": "http://res.cloudinary.com/demo/image/upload/v1700000000/PWBUnit_photos_pwb/abc123.jpg",
		"teammates/a.jpg":                "http://res.cloudinary.com/demo/image/upload/v1/teammates/a.jpg",
		"a.jpg":                          "http://res.cloudinary.com/demo/image/upload/a.jpg",
		"v12/a b/ü%20.png":               "http://res.cloudinary.com/demo/image/upload/v12/a%20b/%C3%BC%20.png",
		"image/upload/v1/x/no-format":    "http://res.cloudinary.com/demo/image/upload/v1/x/no-format",
		"https://example.com/b/pic.jpeg": "https://example.com/b/pic",
	} {
		if got := URL(c, &stored, "image"); *got != want {
			t.Errorf("%s: got %s, want %s", stored, *got, want)
		}
	}
	empty := ""
	if URL(c, &empty, "image") != nil {
		t.Error("an empty text is no file")
	}
}
