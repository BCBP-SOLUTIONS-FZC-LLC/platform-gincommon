package gincommon_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/obsregistry"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/problem"
)

// G1. platform-events and platform-audit register these texts; any edit here stops
// the collector being shared until they release the same text.
func TestSharedHelpTextIsTheSiblingLibraries(t *testing.T) {
	for name, want := range map[string]string{
		"platform_dependency_request_seconds": "9d6f10b0d1d5344059919deed6f3d47ae41cb94f6d26851ac7b70f6bb37cad0b",
		"platform_library_info":               "2aacf31cf6ed6968ba84e902f6ab0e35ecdc9a3479eaaba37521ec2c37de523d",
	} {
		m, ok := obsregistry.Default().Lookup(name)
		if !ok {
			t.Fatalf("%s missing", name)
		}
		sum := sha256.Sum256([]byte(m.Help))
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s help changed (sha256 %s): change it in platform-events and platform-audit too", name, got)
		}
	}
}

// G1. A collector another library built itself, one through LabeledRegisterer, a
// different help text and a different collector type.
func TestSharedConstructorsAgainstForeignCollectors(t *testing.T) {
	gincommon.ObservabilityMiddlewares(gincommon.Config{ServiceName: "svc"})
	const name = "platform_library_info"
	entry, _ := obsregistry.Default().Lookup(name)
	opts := prometheus.GaugeOpts{Name: name, Help: entry.Help, ConstLabels: gincommon.MetricsConstLabels()}

	reg := gincommon.NewMetricsRegistry()
	foreign := prometheus.NewGaugeVec(opts, entry.Labels)
	reg.MustRegister(foreign)
	if got, err := gincommon.NewSharedGaugeVec(reg, name); err != nil || got != foreign {
		t.Errorf("foreign collector not reused: %v", err)
	}

	reg = gincommon.NewMetricsRegistry()
	bare := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: entry.Help}, entry.Labels)
	gincommon.LabeledRegisterer(reg).MustRegister(bare)
	if _, err := gincommon.NewSharedGaugeVec(reg, name); err != nil {
		t.Errorf("behind LabeledRegisterer: %v", err)
	}

	otherHelp := opts
	otherHelp.Help = "other"
	for label, c := range map[string]prometheus.Collector{
		"help": prometheus.NewGaugeVec(otherHelp, entry.Labels),
		"type": prometheus.NewCounterVec(prometheus.CounterOpts(opts), entry.Labels),
	} {
		reg = gincommon.NewMetricsRegistry()
		reg.MustRegister(c)
		if got, err := gincommon.NewSharedGaugeVec(reg, name); err == nil || got != nil {
			t.Errorf("%s clash: got %v, %v", label, got, err)
		}
	}
}

// G1. Buckets: the registry ignores them, the constructor does not. Checked on a
// vector with and without series, and the probe series must not be left behind.
func TestSharedHistogramBuckets(t *testing.T) {
	gincommon.ObservabilityMiddlewares(gincommon.Config{ServiceName: "svc"})
	const name = "platform_dependency_request_seconds"
	entry, _ := obsregistry.Default().Lookup(name)
	want := obsregistry.Default().Buckets(entry.Buckets)
	for label, buckets := range map[string][]float64{"same": want, "fewer": want[:3], "other": {1, 2}} {
		for _, observed := range []bool{false, true} {
			reg := gincommon.NewMetricsRegistry()
			first := prometheus.NewHistogramVec(prometheus.HistogramOpts{
				Name: name, Help: entry.Help, Buckets: buckets, ConstLabels: gincommon.MetricsConstLabels(),
			}, entry.Labels)
			reg.MustRegister(first)
			series := 0
			if observed {
				first.WithLabelValues("openbao", "sign", "success").Observe(100) // above every bound
				series = 1
			}
			got, err := gincommon.NewSharedHistogramVec(reg, name)
			if label == "same" && (err != nil || got != first) {
				t.Errorf("same buckets, observed=%v: %v", observed, err)
			}
			if label != "same" && (err == nil || got != nil || !strings.Contains(err.Error(), "buckets")) {
				t.Errorf("%s buckets, observed=%v: %v, %v", label, observed, got, err)
			}
			if n := testutil.CollectAndCount(first); n != series {
				t.Errorf("%s: %d series left, want %d", label, n, series)
			}
		}
	}
}

// G2.
func TestPushAddMetricsContract(t *testing.T) {
	ctx := context.Background()
	if err := gincommon.PushAddMetrics(ctx, gincommon.PushConfig{}); err != nil {
		t.Errorf("empty URL must be a no-op: %v", err)
	}
	if err := gincommon.PushAddMetrics(ctx, gincommon.PushConfig{URL: "http://x"}); err == nil {
		t.Error("missing job must fail")
	}
	var method string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		w.WriteHeader(status)
	}))
	defer srv.Close()
	cfg := gincommon.PushConfig{URL: srv.URL, Job: "j"} // nil Gatherer: MetricsGatherer()
	if err := gincommon.PushAddMetrics(ctx, cfg); err != nil || method != http.MethodPost {
		t.Errorf("default gatherer: %s %v", method, err)
	}
	cfg.Gatherer = gincommon.NewMetricsRegistry()
	if err := gincommon.PushMetrics(ctx, cfg); err != nil || method != http.MethodPut {
		t.Errorf("PushMetrics with a gatherer: %s %v", method, err)
	}
	status = http.StatusInternalServerError
	if err := gincommon.PushAddMetrics(ctx, cfg); err == nil {
		t.Error("a 500 from the gateway must be an error")
	}
}

// Embedded is promoted into nestedReq.
type Embedded struct {
	Code   string `json:"code"`
	hidden string //nolint:unused // an unexported field must not count as known
}

type nestedReq struct {
	*Embedded
	Plain string
	Skip  string                   `json:"-"`
	Items []namedReq               `json:"items"`
	ByKey map[string]namedReq      `json:"byKey"`
	Count map[string]int           `json:"count"`
	Tree  *struct{ N []nestedReq } `json:"tree"`
}

func fieldsOf(t *testing.T, body string, opts gincommon.StrictOptions) (int, []problem.FieldError) {
	t.Helper()
	w := post(t, "/s", body, func(c *gin.Context) error {
		return gincommon.StrictShouldBindJSONWith(c, &nestedReq{}, opts)
	})
	if w.Code == http.StatusCreated {
		return w.Code, nil
	}
	return w.Code, decodeProblemBody(t, w).ValidationErrors
}

// G3: exact names at every depth, through embedded structs, arrays and maps.
func TestStrictExactFieldNamesNested(t *testing.T) {
	exact := gincommon.StrictOptions{ExactFieldNames: true}
	if code, got := fieldsOf(t, `{"code":"c","Plain":"p","items":[{"Name":"n"}],"byKey":{"AnyKey":{"title":"t"}}}`, exact); code != http.StatusCreated {
		t.Errorf("exact = %d %+v (map keys are not field names)", code, got)
	}
	_, got := fieldsOf(t, `{"plain":"p","Items":[],"items":[{"TITLE":"t"}],"byKey":{"k":{"name":"n"}}}`, exact)
	want := []string{"Items", "byKey.k.name", "items[0].TITLE", "plain"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].Field != want[i] {
			t.Errorf("[%d] = %q, want %q", i, got[i].Field, want[i])
		}
	}
}

// Unexported and json:"-" fields are not known names; promoted ones are.
func TestStrictHiddenFieldsAreUnknown(t *testing.T) {
	_, got := fieldsOf(t, `{"code":"c","hidden":"h","Skip":"s","-":1}`, gincommon.StrictOptions{})
	if len(got) != 3 || got[0].Field != "-" || got[1].Field != "Skip" || got[2].Field != "hidden" {
		t.Errorf("got %+v", got)
	}
}

// G5: the whole path is bounded, a negative length is the default, and a type
// mismatch under a long map key is cut too.
func TestEchoedPathsAreBounded(t *testing.T) {
	long := strings.Repeat("k", 10_000)
	deep := `{"byKey":{"` + long + `":{"` + long + `":1}}}`
	_, got := fieldsOf(t, deep, gincommon.StrictOptions{MaxFieldNameLength: -1})
	if len(got) != 1 || got[0].Field != "byKey."+strings.Repeat("k", 64)+"."+strings.Repeat("k", 64) {
		t.Errorf("negative length: %+v", got)
	}
	tree := `"zz":1`
	for range 40 {
		tree = `"tree":{"N":[{` + tree + `}]}`
	}
	if _, got := fieldsOf(t, "{"+tree+"}", gincommon.StrictOptions{}); len(got) != 1 || len(got[0].Field) != 256 {
		t.Errorf("deep path: %+v", got)
	}
	w := post(t, "/s", `{"count":{"`+long+`":"x"}}`, func(c *gin.Context) error {
		return gincommon.ShouldBindJSON(c, &nestedReq{})
	})
	if w.Code != http.StatusBadRequest || w.Body.Len() > 1024 {
		t.Errorf("type mismatch under a long key: %d, %d bytes", w.Code, w.Body.Len())
	}
}

// G4: what is deliberately unchanged, and pointer targets.
func TestBodyTopLevelTypeLimits(t *testing.T) {
	p := decodeProblemBody(t, post(t, "/s", `[]`, func(c *gin.Context) error {
		target := &namedReq{}
		return gincommon.ShouldBindJSON(c, &target)
	}))
	if p.Detail != "The request body must be an object." {
		t.Errorf("pointer target: %q", p.Detail)
	}
	p = decodeProblemBody(t, post(t, "/s", `[]`, func(c *gin.Context) error {
		return gincommon.BindingError(c.ShouldBindWith(&namedReq{}, binding.JSON))
	}))
	if p.Detail != "The request body is not valid JSON." {
		t.Errorf("BindingError has no target type: %q", p.Detail)
	}
	if w := post(t, "/s", `null`, func(c *gin.Context) error { return gincommon.ShouldBindJSON(c, &namedReq{}) }); w.Code != http.StatusCreated {
		t.Errorf("null body = %d", w.Code)
	}
}

// G6: non-ASCII and spaces are encoded, the query is left out.
func TestInstanceEncoding(t *testing.T) {
	fail := func(*gin.Context) error { return problem.NewNotFoundError("x") }
	for in, want := range map[string]string{
		"/obj/%C3%A9?token=s": "/obj/%C3%A9",
		"/obj/a%20b":          "/obj/a%20b",
	} {
		if p := decodeProblemBody(t, post(t, in, `{}`, fail)); p.Instance != want {
			t.Errorf("%s: instance = %q, want %q", in, p.Instance, want)
		}
	}
}

// G7: no cause adds nothing, an unclassified 500 is not logged twice, and a nil
// logger is safe.
func TestProblemLogCauseEdges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	log := &entryLogger{}
	for _, cfg := range []gincommon.Config{{ServiceName: "svc", Logger: log}, {ServiceName: "svc"}} {
		r := gin.New()
		r.Use(gincommon.ObservabilityMiddlewares(cfg)...)
		r.GET("/nocause", func(c *gin.Context) { _ = c.Error(problem.NewServiceUnavailableError("x")) })
		r.GET("/plain", func(c *gin.Context) { _ = c.Error(errors.New("x")) })
		for _, path := range []string{"/nocause", "/plain"} {
			r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, http.NoBody))
			if got := log.entry("problem response"); cfg.Logger != nil {
				if _, ok := got["error_type"]; ok || got == nil {
					t.Errorf("%s: fields = %v", path, got)
				}
			}
		}
	}
}

// A strict bind without a body, one whose body cannot be read, and a multibyte map
// key that is over 8 bytes but within 8 characters.
func TestStrictBindBodyEdges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for label, tc := range map[string]struct {
		body   io.ReadCloser
		status int
	}{
		"no body":   {nil, http.StatusBadRequest},
		"too large": {http.MaxBytesReader(nil, io.NopCloser(strings.NewReader(`{"title":"long"}`)), 3), http.StatusRequestEntityTooLarge},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		c.Request.Body = tc.body
		var pe *problem.Error
		if err := gincommon.StrictShouldBindJSON(c, &namedReq{}); !errors.As(err, &pe) || pe.Type.Status != tc.status {
			t.Errorf("%s: %v", label, err)
		}
	}
	w := post(t, "/s", `{"labels":{"ééééé":"xx"}}`, func(c *gin.Context) error {
		return gincommon.StrictShouldBindJSONWith(c, &namedReq{}, gincommon.StrictOptions{MaxFieldNameLength: 8})
	})
	if got := decodeProblemBody(t, w).ValidationErrors; len(got) != 1 || got[0].Field != "labels[ééééé]" {
		t.Errorf("short multibyte key: %+v", got)
	}
}
