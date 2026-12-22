package gincommon_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/obsregistry"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/problem"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/test/fixtures"
)

type namedReq struct {
	Name   string            `json:"Name"`
	Title  string            `json:"title"`
	Labels map[string]string `json:"labels" binding:"dive,max=1"`
}

// post serves one JSON POST through a handler that binds with bind.
func post(t *testing.T, path, body string, bind func(*gin.Context) error) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/*p", func(c *gin.Context) {
		if err := bind(c); err != nil {
			gincommon.AbortWithProblem(c, err)
			return
		}
		c.Status(http.StatusCreated)
	})
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestStrictExactFieldNames(t *testing.T) {
	exact := func(c *gin.Context) error {
		return gincommon.StrictShouldBindJSONWith(c, &namedReq{}, gincommon.StrictOptions{ExactFieldNames: true})
	}
	if w := post(t, "/s", `{"Name":"a","title":"b"}`, exact); w.Code != http.StatusCreated {
		t.Fatalf("exact names = %d %s", w.Code, w.Body)
	}
	p := decodeProblemBody(t, post(t, "/s", `{"name":"a","Title":"b"}`, exact))
	if len(p.ValidationErrors) != 2 || p.ValidationErrors[0].Field != "Title" || p.ValidationErrors[1].Field != "name" {
		t.Fatalf("validationErrors = %+v", p.ValidationErrors)
	}
	loose := func(c *gin.Context) error { return gincommon.StrictShouldBindJSON(c, &namedReq{}) }
	if w := post(t, "/s", `{"name":"a","Title":"b"}`, loose); w.Code != http.StatusCreated {
		t.Fatalf("default must still ignore case: %d %s", w.Code, w.Body)
	}
}

func TestEchoedNamesAreCut(t *testing.T) {
	long := strings.Repeat("é", 100_000)
	for name, tc := range map[string]struct {
		body string
		opts gincommon.StrictOptions
		want string
	}{
		"unknown":        {`{"` + long + `":1}`, gincommon.StrictOptions{}, strings.Repeat("é", 64)},
		"chosen length":  {`{"` + long + `":1}`, gincommon.StrictOptions{MaxFieldNameLength: 3}, "ééé"},
		"map key":        {`{"labels":{"` + long + `":"xx"}}`, gincommon.StrictOptions{}, "labels[" + strings.Repeat("é", 64) + "]"},
		"key with a ']'": {`{"labels":{"]` + long + `":"xx"}}`, gincommon.StrictOptions{MaxFieldNameLength: 8}, ""},
	} {
		w := post(t, "/s", tc.body, func(c *gin.Context) error {
			return gincommon.StrictShouldBindJSONWith(c, &namedReq{}, tc.opts)
		})
		p := decodeProblemBody(t, w)
		if len(p.ValidationErrors) != 1 || w.Body.Len() > 1024 {
			t.Fatalf("%s: %d bytes %+v", name, w.Body.Len(), p)
		}
		if got := p.ValidationErrors[0].Field; tc.want != "" && got != tc.want {
			t.Errorf("%s: field = %q, want %q", name, got, tc.want)
		}
	}
}

func TestBodyOfTheWrongTopLevelType(t *testing.T) {
	object := func(c *gin.Context) error { return gincommon.ShouldBindJSON(c, &namedReq{}) }
	array := func(c *gin.Context) error { return gincommon.StrictShouldBindJSON(c, &[]namedReq{}) }
	generic := func(c *gin.Context) error { return gincommon.ShouldBind(c, &namedReq{}) }
	for _, tc := range []struct {
		bind         func(*gin.Context) error
		body, detail string
	}{
		{object, `[]`, "The request body must be an object."},
		{object, `"s"`, "The request body must be an object."},
		{generic, `7`, "The request body must be an object."},
		{array, `{}`, "The request body must be an array."},
		{object, `{`, "The request body is not valid JSON."},
	} {
		if p := decodeProblemBody(t, post(t, "/s", tc.body, tc.bind)); p.Detail != tc.detail {
			t.Errorf("%s: detail = %q, want %q", tc.body, p.Detail, tc.detail)
		}
	}
	// A wrong element is not a wrong body, whichever way the Go version reports it.
	if p := decodeProblemBody(t, post(t, "/s", `["s"]`, array)); p.Detail == "The request body must be an object." {
		t.Errorf("element mismatch reported as the body: %+v", p)
	}
}

func TestInstanceIsTheEscapedPath(t *testing.T) {
	fail := func(*gin.Context) error { return problem.NewNotFoundError("x") }
	for _, path := range []string{"/obj/a%2Fb%20c", "/obj/plain"} {
		if p := decodeProblemBody(t, post(t, path, `{}`, fail)); p.Instance != path {
			t.Errorf("instance = %q, want %q", p.Instance, path)
		}
	}
}

func TestProblemLogCarriesCauseTypes(t *testing.T) {
	log := &entryLogger{}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gincommon.ObservabilityMiddlewares(gincommon.Config{ServiceName: "svc", Logger: log})...)
	cause := errors.New("secret dsn postgres://u:p@h")
	r.GET("/e/:status", func(c *gin.Context) {
		e := problem.NewNotFoundError("x").WithCause(cause)
		if c.Param("status") == "503" {
			e = problem.NewServiceUnavailableError("x").WithCause(cause)
		}
		_ = c.Error(e)
	})
	for status, want := range map[string]bool{"503": true, "404": false} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/e/"+status, http.NoBody))
		got := log.entry("problem response")
		if _, ok := got["error_type"]; ok != want {
			t.Errorf("%s: fields = %v", status, got)
		}
		for _, v := range got {
			if s, ok := v.(string); ok && strings.Contains(s, "secret") {
				t.Errorf("%s: cause text logged: %v", status, got)
			}
		}
		if strings.Contains(w.Body.String(), "errorString") {
			t.Errorf("%s: cause type in the answer", status)
		}
	}
}

func TestSharedConstructorsReuseTheCollector(t *testing.T) {
	gincommon.ObservabilityMiddlewares(gincommon.Config{ServiceName: "svc"})
	reg := gincommon.NewMetricsRegistry()
	const name = "platform_dependency_request_seconds"
	first, err := gincommon.NewSharedHistogramVec(reg, name)
	if err != nil {
		t.Fatal(err)
	}
	second, err := gincommon.NewSharedHistogramVec(reg, name)
	if err != nil || second != first {
		t.Fatalf("second = %p (%v), want %p", second, err, first)
	}
	gauge, err := gincommon.NewSharedGaugeVec(reg, "platform_library_info")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := gincommon.NewSharedGaugeVec(reg, "platform_library_info"); err != nil || again != gauge {
		t.Fatalf("gauge not reused: %v", err)
	}
}

func TestSharedConstructorsRefuseAnotherDefinition(t *testing.T) {
	gincommon.ObservabilityMiddlewares(gincommon.Config{ServiceName: "svc"})
	const name = "platform_library_info"
	entry, _ := obsregistry.Default().Lookup(name)
	help := entry.Help
	reg := gincommon.NewMetricsRegistry()
	reg.MustRegister(prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: help, ConstLabels: gincommon.MetricsConstLabels()},
		[]string{"library_version", "library"}))
	if got, err := gincommon.NewSharedGaugeVec(reg, name); err == nil || got != nil {
		t.Fatalf("another label order must be refused, got %v", got)
	}
}

// entryLogger keeps every warn entry by message (MockLogger keeps only the last).
type entryLogger struct {
	fixtures.MockLogger
	warns map[string]map[string]any
}

func (l *entryLogger) Warn(msg string, fields map[string]any) {
	if l.warns == nil {
		l.warns = map[string]map[string]any{}
	}
	l.warns[msg] = fields
}

func (l *entryLogger) entry(msg string) map[string]any {
	got := l.warns[msg]
	delete(l.warns, msg)
	return got
}
