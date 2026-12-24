package core

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
)

// Form is what a browser's form sends: names with one or more values (string or *Upload).
type Form struct {
	keys   []string
	values map[string][]any
}

func newForm() *Form { return &Form{values: map[string][]any{}} }

func (f *Form) add(name string, value any) {
	if _, there := f.values[name]; !there {
		f.keys = append(f.keys, name)
	}
	f.values[name] = append(f.values[name], value)
}

// last is the value of a name; when there are several, the last one counts.
func (f *Form) last(name string) (any, bool) {
	list := f.values[name]
	if len(list) == 0 {
		return nil, false
	}
	return list[len(list)-1], true
}

// list reads "skills[0]name=Go", "skills[1]name=C": a form's way to send a list.
func (f *Form) list(prefix string) ([]any, bool) {
	found := map[int64]any{}
	for _, name := range f.keys {
		rest, ok := strings.CutPrefix(name, prefix+"[")
		if !ok {
			continue
		}
		number, key, ok := strings.Cut(rest, "]")
		index, valid := parseInt(number)
		if !ok || !valid || strings.Trim(number, "0123456789") != "" {
			continue
		}
		i := index.Int64()
		value, _ := f.last(name)
		if key == "" {
			found[i] = value
			continue
		}
		item, ok := found[i].(*Form)
		if !ok {
			item = newForm()
			found[i] = item
		}
		item.add(key, value)
	}
	if len(found) == 0 {
		return nil, false
	}
	order := make([]int64, 0, len(found))
	for i := range found {
		order = append(order, i)
	}
	sort.Slice(order, func(a, b int) bool { return order[a] < order[b] })
	out := make([]any, len(order))
	for i, n := range order {
		out[i] = found[n]
	}
	return out, true
}

// Upload is a file of a form: in memory while it is small, otherwise in a temporary file.
type Upload struct {
	Name string
	Kind string // as the browser declared it
	Size int64
	data []byte
	file *os.File
}

// Open starts reading at the beginning.
func (u *Upload) Open() io.ReadSeeker {
	if u.file != nil {
		_, _ = u.file.Seek(0, io.SeekStart)
		return u.file
	}
	return strings.NewReader(string(u.data))
}

func (u *Upload) discard() {
	if u.file != nil {
		_ = u.file.Close()
		_ = os.Remove(u.file.Name())
	}
}

const (
	maxFields = 10 << 20  // bytes of a body, files not counted
	inMemory  = 512 << 10 // of one file
	maxParts  = 1000
)

func queryUnescape(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	if out, err := url.PathUnescape(s); err == nil {
		return strings.ToValidUTF8(out, "\ufffd")
	}
	var b strings.Builder // broken escapes stay as they are
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if part, err := url.PathUnescape(s[i : i+3]); err == nil {
				b.WriteString(part)
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return strings.ToValidUTF8(b.String(), "\ufffd")
}

// ParseQuery never fails: what can't be decoded stays as it is.
func ParseQuery(query string) *Form {
	f := newForm()
	for pair := range strings.SplitSeq(query, "&") {
		if pair != "" {
			name, value, _ := strings.Cut(pair, "=")
			f.add(queryUnescape(name), queryUnescape(value))
		}
	}
	return f
}

// Get is the last value of a name, or "".
func (f *Form) Get(name string) string {
	v, _ := f.last(name)
	s, _ := v.(string)
	return s
}

func (f *Form) Has(name string) bool { _, ok := f.last(name); return ok }

var errTooLarge = &Error{Status: http.StatusRequestEntityTooLarge, Body: Detail("The request is too large.")}

func readLimited(in io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return nil, badRequest("The request ended too early.")
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

func (r *Request) multipart(header string, params map[string]string) (*Form, error) {
	boundary := params["boundary"]
	if boundary == "" || len(boundary) > 200 {
		shown := "None"
		if boundary != "" {
			shown = boundary
		}
		return nil, badRequest("Multipart form parse error - Invalid boundary in multipart: " + shown)
	}
	f, files := newForm(), newForm()
	reader := multipart.NewReader(r.Body, boundary)
	left, most := int64(maxFields), max(r.parts, maxParts)
	for n := 0; ; n++ {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			break // a cut-off or empty form: what arrived counts, as before
		}
		if n >= most {
			return nil, badRequest("Too many parts in the form.")
		}
		_, about, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name, named := about["name"]
		if err != nil || !named {
			continue
		}
		filename, isFile := about["filename"]
		if !isFile {
			data, err := readLimited(part, left)
			if err != nil {
				return nil, err
			}
			left -= int64(len(data))
			f.add(name, strings.ToValidUTF8(string(data), "\ufffd"))
			continue
		}
		filename = filename[strings.LastIndexAny(filename, `/\`)+1:]
		if filename == "" || filename == "." || filename == ".." {
			continue
		}
		upload, err := r.receive(part)
		if err != nil {
			return nil, err
		}
		upload.Name = filename
		upload.Kind, _, _ = strings.Cut(part.Header.Get("Content-Type"), ";")
		upload.Kind = strings.TrimSpace(upload.Kind)
		files.add(name, upload)
	}
	for _, name := range files.keys {
		for _, u := range files.values[name] {
			f.add(name, u)
		}
	}
	return f, nil
}

func (r *Request) receive(in io.Reader) (*Upload, error) {
	u := &Upload{}
	r.uploads = append(r.uploads, u)
	var err error
	if u.data, err = io.ReadAll(io.LimitReader(in, inMemory)); err != nil {
		return nil, badRequest("The request ended too early.")
	}
	u.Size = int64(len(u.data))
	if u.Size < inMemory {
		return u, nil
	}
	if u.file, err = os.CreateTemp("", "upload-"); err != nil {
		return nil, fmt.Errorf("a place for the upload: %w", err)
	}
	if _, err = u.file.Write(u.data); err != nil {
		return nil, err
	}
	u.data = nil
	n, err := io.Copy(u.file, in)
	if err != nil {
		return nil, badRequest("The request ended too early.")
	}
	u.Size += n
	return u, nil
}

// Kinds of bodies that an address takes.
const (
	TakesAll = iota
	TakesForms
	TakesText // all, and text/plain is read as JSON
)

// Input reads the body: a *Dict or other JSON value, or a *Form. No body is an empty form.
func (r *Request) Input(takes int) (any, error) {
	header := r.Header.Get("Content-Type")
	if r.ContentLength == 0 {
		return newForm(), nil
	}
	kind, params, _ := mime.ParseMediaType(header)
	if kind == "" {
		kind, _, _ = strings.Cut(strings.ToLower(header), ";")
		kind = strings.TrimSpace(kind)
	}
	switch {
	case kind == "application/json" && takes != TakesForms, kind == "text/plain" && takes == TakesText:
		data, err := readLimited(r.Body, maxFields)
		if err != nil {
			return nil, err
		}
		v, err := ParseJSON(string(data))
		if err != nil {
			return nil, badRequest("JSON parse error - " + err.Error())
		}
		return v, nil
	case kind == "application/x-www-form-urlencoded":
		data, err := readLimited(r.Body, maxFields)
		if err != nil {
			return nil, err
		}
		return ParseQuery(string(data)), nil
	case kind == "multipart/form-data":
		return r.multipart(header, params)
	}
	return nil, &Error{Status: http.StatusUnsupportedMediaType, Body: Detail(fmt.Sprintf(`Unsupported media type "%s" in request.`, header))}
}

// Strings are all values of the form; files are left out.
func (f *Form) Strings() map[string][]string {
	out := map[string][]string{}
	for _, name := range f.keys {
		for _, v := range f.values[name] {
			if s, ok := v.(string); ok {
				out[name] = append(out[name], s)
			}
		}
	}
	return out
}

// Upload is a file of the form, or nil. An empty one counts as a file.
func (f *Form) Upload(name string) *Upload {
	v, _ := f.last(name)
	u, _ := v.(*Upload)
	return u
}

// ReadForm reads the form of a page outside the API. Call done when its files aren't needed any more.
func ReadForm(req *http.Request, parts int) (f *Form, done func(), err error) {
	r := &Request{Request: req, parts: parts}
	in, err := r.Input(TakesForms)
	f, _ = in.(*Form)
	return f, func() {
		for _, u := range r.uploads {
			u.discard()
		}
	}, err
}
