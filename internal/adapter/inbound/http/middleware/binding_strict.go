package middleware

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/internal/problem"
)

// MaxUnknownFields caps the unknown fields a strict binding problem names.
const MaxUnknownFields = 20

// StrictOptions tunes StrictBindJSONWith. The zero value is StrictBindJSON.
type StrictOptions struct {
	// ExactFieldNames refuses a member whose name differs from the field's JSON
	// name only in letter case, which encoding/json would otherwise accept.
	ExactFieldNames bool
	// MaxFieldNameLength is how many characters of a client-chosen name the
	// problem echoes; zero or negative is DefaultMaxFieldNameLength.
	MaxFieldNameLength int
}

// StrictBindJSON binds the JSON body into obj like c.ShouldBindJSON, but refuses
// a member name repeated within one object, unknown fields (both at any depth;
// named, sorted, at most MaxUnknownFields) and data after the JSON value. It returns nil or a BindingError-style problem error.
func StrictBindJSON(c *gin.Context, obj any) error {
	return StrictBindJSONWith(c, obj, StrictOptions{})
}

// StrictBindJSONWith is StrictBindJSON with options.
func StrictBindJSONWith(c *gin.Context, obj any, opts StrictOptions) error {
	maxName := opts.MaxFieldNameLength
	if maxName <= 0 {
		maxName = DefaultMaxFieldNameLength
	}
	if c.Request == nil || c.Request.Body == nil {
		return BindingError(io.EOF)
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return bindingError(err, maxName)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(obj); err != nil {
		return bindingErrorFor(err, obj, maxName)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return validationDetail(DetailTrailingData, err)
	}
	// Before the name check, which sees only the last of a repeated member.
	if repeated := duplicateNames(body, maxName); len(repeated) > 0 {
		return fieldsProblem(repeated, MessageDuplicateField, maxName)
	}
	// UseNumber: a number too large for float64 would fail a plain decode into any.
	var raw any
	names := json.NewDecoder(bytes.NewReader(body))
	names.UseNumber()
	if err := names.Decode(&raw); err != nil {
		return bindingError(err, maxName)
	}
	var unknown []string
	w := unknownWalk{exact: opts.ExactFieldNames, maxName: maxName}
	w.collect(reflect.TypeOf(obj), raw, "", &unknown)
	if len(unknown) > 0 {
		return fieldsProblem(unknown, MessageUnknownField, maxName)
	}
	if err := binding.Validator.ValidateStruct(obj); err != nil {
		return bindingError(err, maxName)
	}
	return nil
}

// fieldsProblem is the validation problem naming paths, sorted and at most
// MaxUnknownFields of them, each with message.
func fieldsProblem(paths []string, message string, maxName int) *problem.Error {
	sort.Strings(paths)
	if len(paths) > MaxUnknownFields {
		paths = paths[:MaxUnknownFields]
	}
	fields := make([]problem.FieldError, len(paths))
	for i, f := range paths {
		fields[i] = problem.FieldError{Field: cutName(f, fieldPathNames*maxName), Message: message}
	}
	return problem.NewValidationError(fields...)
}

// duplicateNames returns the paths of the member names repeated within one object
// of body, which must be valid JSON.
func duplicateNames(body []byte, maxName int) []string {
	d := duplicateWalk{dec: json.NewDecoder(bytes.NewReader(body)), maxName: maxName, found: map[string]bool{}}
	d.dec.UseNumber()
	d.value()
	paths := make([]string, 0, len(d.found))
	for p := range d.found {
		paths = append(paths, p)
	}
	return paths
}

// duplicateWalk reads a document token by token. The path is kept as segments
// and joined only for a duplicate, so deep nesting costs no repeated copying.
type duplicateWalk struct {
	dec     *json.Decoder
	maxName int
	path    []string
	found   map[string]bool
}

// value consumes one JSON value. It stops at a token error or once enough
// duplicates are found.
func (d *duplicateWalk) value() bool {
	tok, err := d.dec.Token()
	if err != nil {
		return false
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.dec.More() {
			key, err := d.dec.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return false
			}
			d.path = append(d.path, name)
			if seen[name] {
				d.found[d.render()] = true
			}
			seen[name] = true
			if len(d.found) >= MaxUnknownFields || !d.value() {
				return false
			}
			d.path = d.path[:len(d.path)-1]
		}
	case json.Delim('['):
		for i := 0; d.dec.More(); i++ {
			d.path = append(d.path, "["+strconv.Itoa(i)+"]")
			if !d.value() {
				return false
			}
			d.path = d.path[:len(d.path)-1]
		}
	default:
		return true
	}
	_, err = d.dec.Token() // the closing delimiter
	return err == nil
}

// render joins the current path, cutting each name and stopping once the path is
// as long as a problem echoes. Index segments start with "[".
func (d *duplicateWalk) render() string {
	var b strings.Builder
	for _, s := range d.path {
		if b.Len() > fieldPathNames*d.maxName {
			break
		}
		if !strings.HasPrefix(s, "[") {
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			s = cutName(s, d.maxName)
		}
		b.WriteString(s)
	}
	return b.String()
}

var jsonUnmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

// unknownWalk finds the members of a decoded body that its target has no field for.
type unknownWalk struct {
	exact   bool
	maxName int
}

// collect appends the paths of the members of v that t has no field for.
func (w unknownWalk) collect(t reflect.Type, v any, path string, out *[]string) {
	if t == nil || len(*out) > MaxUnknownFields*4 {
		return
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Interface &&
		(reflect.PointerTo(t).Implements(jsonUnmarshalerType) ||
			reflect.PointerTo(t).Implements(textUnmarshalerType)) {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		switch t.Kind() {
		case reflect.Struct:
			fields := jsonFields(t, !w.exact)
			for name, val := range x {
				ft, ok := fields[name]
				if !ok && !w.exact {
					ft, ok = fields[strings.ToLower(name)]
				}
				if !ok {
					*out = append(*out, join(path, cutName(name, w.maxName)))
					continue
				}
				w.collect(ft, val, join(path, cutName(name, w.maxName)), out)
			}
		case reflect.Map:
			for name, val := range x {
				w.collect(t.Elem(), val, join(path, cutName(name, w.maxName)), out)
			}
		}
	case []any:
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			for i, val := range x {
				w.collect(t.Elem(), val, path+"["+strconv.Itoa(i)+"]", out)
			}
		}
	}
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// jsonFields maps the JSON names of struct t (and, with fold, their lower-cased
// forms), with embedded structs promoted, to their types.
func jsonFields(t reflect.Type, fold bool) map[string]reflect.Type {
	m := map[string]reflect.Type{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, _, _ := strings.Cut(tag, ",")
			if f.Anonymous && name == "" {
				ft := f.Type
				for ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					walk(ft)
					continue
				}
			}
			if !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			if _, dup := m[name]; !dup {
				m[name] = f.Type
			}
			if _, dup := m[strings.ToLower(name)]; !dup && fold {
				m[strings.ToLower(name)] = f.Type
			}
		}
	}
	walk(t)
	return m
}
