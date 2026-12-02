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

// StrictBindJSON binds the JSON body into obj like c.ShouldBindJSON, but refuses
// unknown fields (at any depth; named, sorted, at most MaxUnknownFields) and data
// after the JSON value. It returns nil or a BindingError-style problem error.
func StrictBindJSON(c *gin.Context, obj any) error {
	if c.Request == nil || c.Request.Body == nil {
		return BindingError(io.EOF)
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return BindingError(err)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(obj); err != nil {
		return BindingError(err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return validationDetail(DetailTrailingData, err)
	}
	var raw any
	if err := json.Unmarshal(body, &raw); err == nil {
		var unknown []string
		collectUnknown(reflect.TypeOf(obj), raw, "", &unknown)
		if len(unknown) > 0 {
			sort.Strings(unknown)
			if len(unknown) > MaxUnknownFields {
				unknown = unknown[:MaxUnknownFields]
			}
			fields := make([]problem.FieldError, len(unknown))
			for i, f := range unknown {
				fields[i] = problem.FieldError{Field: f, Message: MessageUnknownField}
			}
			return problem.NewValidationError(fields...)
		}
	}
	if err := binding.Validator.ValidateStruct(obj); err != nil {
		return BindingError(err)
	}
	return nil
}

var jsonUnmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

// collectUnknown appends the paths of the members of v that t has no field for.
func collectUnknown(t reflect.Type, v any, path string, out *[]string) {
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
			fields := jsonFields(t)
			for name, val := range x {
				ft, ok := fields[name]
				if !ok {
					ft, ok = fields[strings.ToLower(name)]
				}
				if !ok {
					*out = append(*out, join(path, name))
					continue
				}
				collectUnknown(ft, val, join(path, name), out)
			}
		case reflect.Map:
			for name, val := range x {
				collectUnknown(t.Elem(), val, join(path, name), out)
			}
		}
	case []any:
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			for i, val := range x {
				collectUnknown(t.Elem(), val, path+"["+strconv.Itoa(i)+"]", out)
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

// jsonFields maps the (exact and lower-cased) JSON names of struct t, with embedded
// structs promoted, to their types.
func jsonFields(t reflect.Type) map[string]reflect.Type {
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
			if _, dup := m[strings.ToLower(name)]; !dup {
				m[strings.ToLower(name)] = f.Type
			}
		}
	}
	walk(t)
	return m
}
