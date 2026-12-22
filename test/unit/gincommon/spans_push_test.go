package gincommon_test

import (
	"context"
	"errors"
	"github.com/prometheus/client_golang/prometheus"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
)

func TestSpanRefFromContext(t *testing.T) {
	if _, ok := gincommon.SpanRefFromContext(context.Background()); ok {
		t.Fatal("ref from a context without a span")
	}
	installRecorder(t)
	ctx, span := gincommon.NewTracer("svc").Start(context.Background(), "op")
	defer span.End()
	ref, ok := gincommon.SpanRefFromContext(ctx)
	sc := span.SpanContext()
	if !ok || ref.TraceID != sc.TraceID().String() || ref.SpanID != sc.SpanID().String() {
		t.Fatalf("ref = %+v ok=%v, want %s/%s", ref, ok, sc.TraceID(), sc.SpanID())
	}
}

func TestStartSpan_ConsumerWithLinkAndAttribute(t *testing.T) {
	sr := installRecorder(t)
	producer := gincommon.SpanRef{TraceID: "4bf92f3577b34da6a3ce929d0e0e4736", SpanID: "00f067aa0ba902b7"}
	ctx, end := gincommon.StartSpan(context.Background(), "svc", "sqs.consume",
		gincommon.WithSpanKind(gincommon.SpanKindConsumer),
		gincommon.WithSpanLink(producer),
		gincommon.WithSpanLink(gincommon.SpanRef{TraceID: "zz", SpanID: "zz"}), // ignored
		gincommon.WithSpanAttribute("messaging.destination.name", "queue-a"))
	if _, ok := gincommon.SpanRefFromContext(ctx); !ok {
		t.Fatal("derived context has no span")
	}
	end(nil)
	got := sr.Ended()
	if len(got) != 1 {
		t.Fatalf("spans = %d", len(got))
	}
	s := got[0]
	if s.SpanKind() != trace.SpanKindConsumer || s.InstrumentationScope().Name != "svc" {
		t.Errorf("kind=%v scope=%q", s.SpanKind(), s.InstrumentationScope().Name)
	}
	if len(s.Links()) != 1 || s.Links()[0].SpanContext.TraceID().String() != producer.TraceID ||
		s.Links()[0].SpanContext.SpanID().String() != producer.SpanID {
		t.Errorf("links = %+v", s.Links())
	}
	if len(s.Attributes()) != 1 || s.Attributes()[0].Value.AsString() != "queue-a" {
		t.Errorf("attributes = %+v", s.Attributes())
	}
	if s.Status().Code == codes.Error {
		t.Error("span failed without an error")
	}
}

func TestStartSpan_EndRecordsErrorAndDefaults(t *testing.T) {
	sr := installRecorder(t)
	kinds := []gincommon.SpanKind{gincommon.SpanKindInternal, gincommon.SpanKindServer, gincommon.SpanKindClient, gincommon.SpanKindProducer}
	want := []trace.SpanKind{trace.SpanKindInternal, trace.SpanKindServer, trace.SpanKindClient, trace.SpanKindProducer}
	for i, k := range kinds {
		_, end := gincommon.StartSpan(context.Background(), "", "op", gincommon.WithSpanKind(k))
		end(nil)
		if got := sr.Ended()[i]; got.SpanKind() != want[i] || got.InstrumentationScope().Name != "platform-gincommon" {
			t.Errorf("kind %d: %v scope %q", k, got.SpanKind(), got.InstrumentationScope().Name)
		}
	}
	_, end := gincommon.StartSpan(context.Background(), "svc", "fail")
	end(errors.New("boom"))
	s := sr.Ended()[len(kinds)]
	if s.Status().Code != codes.Error || len(s.Events()) != 1 {
		t.Errorf("status=%+v events=%d", s.Status(), len(s.Events()))
	}
}

func TestPushMetrics(t *testing.T) {
	if err := gincommon.PushMetrics(context.Background(), gincommon.PushConfig{}); err != nil {
		t.Fatalf("empty URL must be a no-op: %v", err)
	}
	if err := gincommon.PushMetrics(context.Background(), gincommon.PushConfig{URL: "http://x"}); err == nil {
		t.Fatal("missing job must fail")
	}

	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	err := gincommon.PushMetrics(context.Background(), gincommon.PushConfig{
		URL: srv.URL, Job: "reconciler", Grouping: map[string]string{"cronjob": "addon-expiry"}, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPut || path != "/metrics/job/reconciler/cronjob/addon-expiry" {
		t.Errorf("%s %s", method, path)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer bad.Close()
	if err := gincommon.PushMetrics(context.Background(), gincommon.PushConfig{URL: bad.URL, Job: "j"}); err == nil {
		t.Fatal("a 500 from the gateway must be an error")
	}
}

func TestPushAddMetrics(t *testing.T) {
	var method, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, body = r.Method, string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	reg := gincommon.NewMetricsRegistry()
	reg.MustRegister(prometheus.NewCounter(prometheus.CounterOpts{Name: "only_this_total", Help: "h"}))
	cfg := gincommon.PushConfig{URL: srv.URL, Job: "j", Gatherer: reg}
	if err := gincommon.PushAddMetrics(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || !strings.Contains(body, "only_this_total") || strings.Contains(body, "go_goroutines") {
		t.Errorf("%s %q", method, body)
	}
}

func TestSetSpanAttribute(t *testing.T) {
	// No span in ctx: a no-op, no panic.
	gincommon.SetSpanAttribute(context.Background(), "k", "v")

	sr := installRecorder(t)
	ctx, end := gincommon.StartSpan(context.Background(), "svc", "sealing.record")
	gincommon.SetSpanAttribute(ctx, "key_version", "3")
	gincommon.SetSpanAttribute(ctx, "outcome", "ok")
	end(nil)
	gincommon.SetSpanAttribute(ctx, "late", "x") // after End: ignored

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(spans))
	}
	got := map[string]string{}
	for _, a := range spans[0].Attributes() {
		got[string(a.Key)] = a.Value.AsString()
	}
	if got["key_version"] != "3" || got["outcome"] != "ok" || got["late"] != "" {
		t.Fatalf("attributes = %v", got)
	}
}
