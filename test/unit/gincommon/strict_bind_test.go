package gincommon_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/problem"
)

type uuidLike [16]byte

func (u *uuidLike) UnmarshalText(b []byte) error { return nil }

type strictItem struct {
	SKU string `json:"sku" binding:"required"`
}

type strictReq struct {
	Title string       `json:"title" binding:"required"`
	Ref   uuidLike     `json:"ref"`
	Items []strictItem `json:"items"`
	Meta  map[string]any
}

func strictRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/s", func(c *gin.Context) {
		var req strictReq
		if err := gincommon.StrictShouldBindJSON(c, &req); err != nil {
			gincommon.AbortWithProblem(c, err)
			return
		}
		c.Status(http.StatusCreated)
	})
	return r
}

func strictDo(r *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/s", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestStrictShouldBindJSON(t *testing.T) {
	r := strictRouter()
	if w := strictDo(r, `{"title":"x","ref":"a","items":[{"sku":"s"}],"Meta":{"any":{"thing":1}}}`); w.Code != http.StatusCreated {
		t.Fatalf("valid = %d %s", w.Code, w.Body.String())
	}

	w := strictDo(r, `{"title":"x","zeta":1,"items":[{"sku":"s","skuu":1}],"alpha":2}`)
	p := decodeProblemBody(t, w)
	want := []problem.FieldError{
		{Field: "alpha", Message: "is not a known field"},
		{Field: "items[0].skuu", Message: "is not a known field"},
		{Field: "zeta", Message: "is not a known field"},
	}
	if w.Code != 400 || len(p.ValidationErrors) != 3 {
		t.Fatalf("unknown = %d %+v", w.Code, p)
	}
	for i := range want {
		if p.ValidationErrors[i] != want[i] {
			t.Fatalf("[%d] = %+v, want %+v", i, p.ValidationErrors[i], want[i])
		}
	}

	var sb strings.Builder
	sb.WriteString(`{"title":"x"`)
	for i := 0; i < 30; i++ {
		sb.WriteString(`,"u` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `":1`)
	}
	sb.WriteString("}")
	if p := decodeProblemBody(t, strictDo(r, sb.String())); len(p.ValidationErrors) != 20 {
		t.Fatalf("cap = %d", len(p.ValidationErrors))
	}

	for body, detail := range map[string]string{
		`{"title":"x"} {}`:   "The request body has data after the JSON value.",
		`{"title":"x"} junk`: "The request body has data after the JSON value.",
		``:                   "The request body is empty.",
		`{"title":`:          "The request body is not valid JSON.",
	} {
		if p := decodeProblemBody(t, strictDo(r, body)); p.Detail != detail {
			t.Fatalf("%q detail = %q", body, p.Detail)
		}
	}

	// Validation still applies, and a number for a text-unmarshalled type is a string.
	if p := decodeProblemBody(t, strictDo(r, `{}`)); len(p.ValidationErrors) != 1 || p.ValidationErrors[0].Message != "is required" {
		t.Fatalf("validate = %+v", p)
	}
	p = decodeProblemBody(t, strictDo(r, `{"title":"x","ref":5}`))
	if len(p.ValidationErrors) != 1 || p.ValidationErrors[0] != (problem.FieldError{Field: "ref", Message: "must be a string"}) {
		t.Fatalf("ref = %+v", p.ValidationErrors)
	}
}

func TestFieldErrorCodeOmittedWhenEmpty(t *testing.T) {
	r := gin.New()
	r.GET("/e", func(c *gin.Context) {
		gincommon.AbortWithProblem(c, problem.NewValidationError(
			problem.FieldError{Field: "a", Message: "m", Code: "DUPLICATE_SEQUENCE_FLOW"},
			problem.FieldError{Field: "b", Message: "m"}))
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/e", nil))
	b := w.Body.String()
	if !strings.Contains(b, `"code":"DUPLICATE_SEQUENCE_FLOW"`) || strings.Count(b, `"code"`) != 1 {
		t.Fatalf("body = %s", b)
	}
}

func decodeProblemBody(t *testing.T, w *httptest.ResponseRecorder) problem.Problem {
	t.Helper()
	var p problem.Problem
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return p
}

// A number that overflows float64 must not switch the field name check off.
func TestStrictShouldBindJSONHugeNumberKeepsNameCheck(t *testing.T) {
	r := strictRouter()
	for body, field := range map[string]string{
		`{"title":"x","zeta":1e400}`:                        "zeta",
		`{"title":"x","items":[{"sku":"s","skuu":-1e400}]}`: "items[0].skuu",
	} {
		w := strictDo(r, body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s", body, w.Code, w.Body.String())
		}
		p := decodeProblemBody(t, w)
		want := problem.FieldError{Field: field, Message: "is not a known field"}
		if len(p.ValidationErrors) != 1 || p.ValidationErrors[0] != want {
			t.Fatalf("%s: %+v", body, p.ValidationErrors)
		}
	}
}

// A repeated member name is refused: encoding/json applies every occurrence, so
// a name check over the last one alone would miss what the earlier ones set.
func TestStrictShouldBindJSONRefusesDuplicateNames(t *testing.T) {
	r := strictRouter()
	for body, fields := range map[string][]string{
		`{"title":"x","title":"y"}`:                                        {"title"},
		`{"title":"x","title":"y","title":"z"}`:                            {"title"},
		`{"title":"x","items":[{"sku":"s","bad":1}],"items":[]}`:           {"items"},
		`{"title":"x","items":[{"sku":"a"},{"sku":"b","sku":"c"}]}`:        {"items[1].sku"},
		`{"title":"x","Meta":{"a":[[{"k":1,"k":2}]]},"ref":"a","ref":"b"}`: {"Meta.a[0][0].k", "ref"},
		`{"title":"x","a":1,"\u0061":2}`:                                   {"a"},
	} {
		w := strictDo(r, body)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s", body, w.Code, w.Body.String())
		}
		p := decodeProblemBody(t, w)
		if len(p.ValidationErrors) != len(fields) {
			t.Fatalf("%s: %+v", body, p.ValidationErrors)
		}
		for i, f := range fields {
			want := problem.FieldError{Field: f, Message: "appears more than once"}
			if p.ValidationErrors[i] != want {
				t.Fatalf("%s: %+v, want %+v", body, p.ValidationErrors[i], want)
			}
		}
	}
	// The same name in different objects is not a duplicate.
	if w := strictDo(r, `{"title":"x","items":[{"sku":"a"},{"sku":"b"}],"Meta":{"title":{"title":1}}}`); w.Code != http.StatusCreated {
		t.Fatalf("distinct objects = %d %s", w.Code, w.Body.String())
	}
}

func TestStrictShouldBindJSONNameCheckEdges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	bind := func(body string, obj any, opts gincommon.StrictOptions) ([]problem.FieldError, error) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		err := gincommon.StrictShouldBindJSONWith(c, obj, opts)
		var pe *problem.Error
		if errors.As(err, &pe) {
			return pe.ValidationErrors, err
		}
		return nil, err
	}
	dup := func(f string) problem.FieldError {
		return problem.FieldError{Field: f, Message: "appears more than once"}
	}
	unknown := func(f string) problem.FieldError {
		return problem.FieldError{Field: f, Message: "is not a known field"}
	}
	exact := gincommon.StrictOptions{ExactFieldNames: true}
	long := strings.Repeat("k", 100)

	var many, capped []string
	var wantCapped []problem.FieldError
	for i := range 25 {
		name := fmt.Sprintf("f%02d", i)
		many = append(many, fmt.Sprintf(`"%s":1,"%s":2`, name, name))
		capped = append(capped, name)
	}
	for _, name := range capped[:20] {
		wantCapped = append(wantCapped, dup(name))
	}
	deep := strings.Repeat(`{"`+long+`":`, 6) + `{"a":1,"a":2}` + strings.Repeat("}", 6)
	deepPath := strings.Repeat(strings.Repeat("k", 8)+".", 6)[:32]

	for name, tc := range map[string]struct {
		body string
		obj  any
		opts gincommon.StrictOptions
		want []problem.FieldError
	}{
		"letter case beside a huge number":     {`{"TITLE":"x","n":1e400}`, &strictReq{}, exact, []problem.FieldError{unknown("TITLE"), unknown("n")}},
		"the reported bypass":                  {`{"title":"x","items":[{"SKU":"s"}],"items":[]}`, &strictReq{}, exact, []problem.FieldError{dup("items")}},
		"duplicates before unknown names":      {`{"zeta":1,"title":"a","title":"b"}`, &strictReq{}, gincommon.StrictOptions{}, []problem.FieldError{dup("title")}},
		"names differing in case are distinct": {`{"title":"a","Title":"b"}`, &strictReq{}, exact, []problem.FieldError{unknown("Title")}},
		"top-level array":                      {`[{"sku":"a","sku":"b"}]`, &[]strictItem{}, exact, []problem.FieldError{dup("[0].sku")}},
		"at most twenty":                       {`{` + strings.Join(many, ",") + `}`, &strictReq{}, exact, wantCapped},
		"names are cut":                        {`{"` + long + `":1,"` + long + `":2}`, &strictReq{}, gincommon.StrictOptions{MaxFieldNameLength: 8}, []problem.FieldError{dup(long[:8])}},
		"deep paths are cut":                   {deep, &strictReq{}, gincommon.StrictOptions{MaxFieldNameLength: 8}, []problem.FieldError{dup(deepPath)}},
	} {
		got, err := bind(tc.body, tc.obj, tc.opts)
		if err == nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: err=%v got %+v, want %+v", name, err, got, tc.want)
		}
	}
}
