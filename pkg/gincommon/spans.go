package gincommon

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// SpanRef identifies a span across process boundaries by its W3C hex ids (for
// example in an event envelope, so a consumer can link back to the producer).
type SpanRef struct {
	TraceID string
	SpanID  string
}

// SpanRefFromContext returns the ids of the span carried by ctx; false when ctx
// has no valid span.
func SpanRefFromContext(ctx context.Context) (SpanRef, bool) {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return SpanRef{}, false
	}
	return SpanRef{TraceID: sc.TraceID().String(), SpanID: sc.SpanID().String()}, true
}

// SpanKind is the role of a span in a trace.
type SpanKind int

// Span kinds. SpanKindInternal is the zero value.
const (
	SpanKindInternal SpanKind = iota
	SpanKindServer
	SpanKindClient
	SpanKindProducer
	SpanKindConsumer
)

func (k SpanKind) otel() trace.SpanKind {
	switch k {
	case SpanKindServer:
		return trace.SpanKindServer
	case SpanKindClient:
		return trace.SpanKindClient
	case SpanKindProducer:
		return trace.SpanKindProducer
	case SpanKindConsumer:
		return trace.SpanKindConsumer
	default:
		return trace.SpanKindInternal
	}
}

type spanConfig struct {
	kind  SpanKind
	links []trace.Link
	attrs []attribute.KeyValue
}

// SpanOption configures StartSpan.
type SpanOption func(*spanConfig)

// WithSpanKind sets the span kind (default SpanKindInternal).
func WithSpanKind(k SpanKind) SpanOption {
	return func(c *spanConfig) { c.kind = k }
}

// WithSpanLink links the span to ref, e.g. a consumer span to its producer's
// span. A ref whose ids are not valid W3C hex ids is ignored.
func WithSpanLink(ref SpanRef) SpanOption {
	return func(c *spanConfig) {
		tid, err := trace.TraceIDFromHex(ref.TraceID)
		if err != nil {
			return
		}
		sid, err := trace.SpanIDFromHex(ref.SpanID)
		if err != nil {
			return
		}
		sc := trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid, Remote: true})
		if sc.IsValid() {
			c.links = append(c.links, trace.Link{SpanContext: sc})
		}
	}
}

// WithSpanAttribute sets a string attribute on the span, e.g.
// ("messaging.destination.name", queue).
func WithSpanAttribute(key, value string) SpanOption {
	return func(c *spanConfig) { c.attrs = append(c.attrs, attribute.String(key, value)) }
}

// StartSpan starts a span named name on the provider InitTracing installed, under
// the tracer for scope (typically the service name; empty falls back to
// "platform-gincommon"), and returns the derived context and an end function.
// end(err) records a non-nil err on the span, marks it failed, and ends it.
func StartSpan(ctx context.Context, scope, name string, opts ...SpanOption) (context.Context, func(err error)) {
	var cfg spanConfig
	for _, o := range opts {
		o(&cfg)
	}
	if scope == "" {
		scope = "platform-gincommon"
	}
	startOpts := []trace.SpanStartOption{trace.WithSpanKind(cfg.kind.otel())}
	if len(cfg.links) > 0 {
		startOpts = append(startOpts, trace.WithLinks(cfg.links...))
	}
	if len(cfg.attrs) > 0 {
		startOpts = append(startOpts, trace.WithAttributes(cfg.attrs...))
	}
	ctx, span := NewTracer(scope).Start(ctx, name, startOpts...)
	return ctx, func(err error) {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}
}
