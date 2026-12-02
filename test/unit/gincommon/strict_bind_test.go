package gincommon_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
