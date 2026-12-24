// Package cloud talks to Cloudinary, where pictures and PDFs are kept.
package cloud

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pwb/internal/core"
)

// Place says where a kind of file goes and what Cloudinary does to it on arrival.
type Place struct {
	Folder    string
	Transform string
	Kind      string // "" is "image"
}

var (
	Photo         = Place{Folder: "PWBUnit_photos_pwb", Transform: "c_limit,f_auto,h_1200,q_auto,w_1200"}
	Education     = Place{Folder: "pwb_education_unit_images", Transform: "c_limit,f_auto,h_1200,q_auto,w_1200"}
	Portfolio     = Place{Folder: "pwb_project_images", Transform: "f_auto,q_auto:best"}
	Certification = Place{Folder: "pwb_certification_images", Transform: "f_auto,q_auto:best"}
	Profile       = Place{Folder: "profile_pictures"}
	Teammate      = Place{Folder: "teammates"}
	PDF           = Place{Folder: "PWBUnit_pdf_resumes", Kind: "raw"}
)

var client = &http.Client{Timeout: 5 * time.Minute}

// Upload sends a file and returns the text that the database keeps for it, like
// "image/upload/v1700000000/PWBUnit_photos_pwb/abc123.jpg".
func Upload(ctx context.Context, c core.Cloud, place Place, u *core.Upload) (string, error) {
	kind := place.Kind
	if kind == "" {
		kind = "image"
	}
	signed := []string{"folder=" + place.Folder, "timestamp=" + strconv.FormatInt(time.Now().Unix(), 10)} // sorted by name
	if place.Transform != "" {
		signed = append(signed, "transformation="+place.Transform)
	}
	signed = append(signed, "type=upload")

	var head, tail strings.Builder
	form := multipart.NewWriter(&head)
	for _, field := range append(signed, "api_key="+c.Key, "signature="+Sign(signed, c.Secret)) {
		name, value, _ := strings.Cut(field, "=")
		_ = form.WriteField(name, value)
	}
	name := strings.NewReplacer("\\", "\\\\", `"`, "%22", "\r", "%0D", "\n", "%0A").Replace(u.Name)
	_, _ = form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="` + name + `"`},
		"Content-Type":        {"application/octet-stream"},
	})
	end := multipart.NewWriter(&tail)
	_ = end.SetBoundary(form.Boundary())
	_ = end.Close()
	closing := "\r\n" + strings.TrimPrefix(tail.String(), "\r\n")

	address := c.UploadPrefix + "/v1_1/" + url.PathEscape(c.Name) + "/" + kind + "/upload"
	body := io.MultiReader(strings.NewReader(head.String()), u.Open(), strings.NewReader(closing))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(head.Len()) + u.Size + int64(len(closing))
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("cloudinary: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("cloudinary: %w", err)
	}
	var got struct {
		PublicID     string `json:"public_id"`
		Version      int64  `json:"version"`
		Format       string `json:"format"`
		ResourceType string `json:"resource_type"`
		Type         string `json:"type"`
		Error        struct{ Message string }
	}
	if err := json.Unmarshal(data, &got); err != nil || res.StatusCode != http.StatusOK || got.PublicID == "" {
		return "", fmt.Errorf("cloudinary answered %d: %s", res.StatusCode, got.Error.Message)
	}
	stored := fmt.Sprintf("%s/%s/v%d/%s", got.ResourceType, got.Type, got.Version, got.PublicID)
	if got.Format != "" {
		stored += "." + got.Format
	}
	return stored, nil
}

// Sign is Cloudinary's signature: SHA-1 of the sorted parameters followed by the secret.
func Sign(sorted []string, secret string) string {
	slices.Sort(sorted)
	sum := sha1.Sum([]byte(strings.Join(sorted, "&") + secret))
	return hex.EncodeToString(sum[:])
}

var (
	storedText = regexp.MustCompile(`^(?:(image|raw|video)/(upload|private|authenticated)/)?(?:v(\d+)/)?(.*?)(?:\.([^.]+))?$`)
	slashes    = regexp.MustCompile(`([^:])/+`)
	isAddress  = regexp.MustCompile(`^https?:`)
	hasVersion = regexp.MustCompile(`^v[0-9]+`)
)

// URL is the address of a stored file, or nil when there is none.
func URL(c core.Cloud, stored *string, kind string) *string {
	if stored == nil {
		return nil
	}
	out := address(c, *stored, kind, "")
	if out == "" {
		return nil
	}
	return &out
}

// Sized is the address of a picture made smaller by Cloudinary, for showing it.
func Sized(c core.Cloud, stored *string, transform string) string {
	if stored == nil {
		return ""
	}
	return address(c, *stored, "image", transform)
}

func address(c core.Cloud, stored, kind, transform string) string {
	m := storedText.FindStringSubmatch(stored)
	if m == nil || m[4] == "" {
		return ""
	}
	delivery, version, id, format := m[2], m[3], m[4], m[5]
	if m[1] != "" {
		kind = m[1]
	}
	if delivery == "" {
		delivery = "upload"
	}
	if delivery == "upload" && isAddress.MatchString(id) {
		return id
	}
	id = slashes.ReplaceAllString(id, "$1/")
	if plain, err := url.PathUnescape(id); err == nil {
		id = plain
	}
	id = escape(id)
	if format != "" {
		id += "." + format
	}
	if version == "" && strings.Contains(id, "/") && !hasVersion.MatchString(id) {
		version = "1"
	}
	parts := []string{"http://res.cloudinary.com/" + c.Name, kind, delivery}
	if transform != "" {
		parts = append(parts, transform)
	}
	if version != "" {
		parts = append(parts, "v"+version)
	}
	return strings.Join(append(parts, id), "/")
}

func escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-/:", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Download is the address that makes the browser save a PDF.
func Download(c core.Cloud, stored *string) *string {
	u := URL(c, stored, "raw")
	if u != nil {
		*u = strings.ReplaceAll(strings.ReplaceAll(*u, "/upload/", "/upload/fl_attachment/"), "http://", "https://")
	}
	return u
}
