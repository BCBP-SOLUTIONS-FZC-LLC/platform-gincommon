package obsregistry_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/internal/obsregistry"
)

var tokenIssuerMetrics = map[string]struct {
	typ    obsregistry.Type
	labels []string
}{
	"platform_token_issuer_token_requests_total":                {obsregistry.Counter, []string{"grant", "outcome", "reason"}},
	"platform_token_issuer_token_request_seconds":               {obsregistry.Histogram, []string{"grant", "outcome"}},
	"platform_token_issuer_cancelled_exception_tokens_total":    {obsregistry.Counter, nil},
	"platform_token_issuer_key_refresh_total":                   {obsregistry.Counter, []string{"result"}},
	"platform_token_issuer_signing_key_age_seconds":             {obsregistry.Gauge, nil},
	"platform_token_issuer_rate_limit_replicas":                 {obsregistry.Gauge, nil},
	"platform_token_issuer_ledger_bytes":                        {obsregistry.Gauge, nil},
	"platform_token_issuer_exception_events_oldest_age_seconds": {obsregistry.Gauge, nil},
	"platform_token_issuer_exception_deny_cleared":              {obsregistry.Gauge, nil},
}

// Governance ratified the entries on 2026-12-26, with an exception to naming
// rule 1 (no service name in a platform_ metric).
func TestTokenIssuerMetricsAreApproved(t *testing.T) {
	r := obsregistry.Default()
	for name, want := range tokenIssuerMetrics {
		m, ok := r.Lookup(name)
		if !ok {
			t.Errorf("%s: not registered", name)
			continue
		}
		if m.Status != obsregistry.StatusApproved || m.Owner != "platform-token-issuer" || m.Type != want.typ ||
			!slices.Equal(m.Labels, want.labels) {
			t.Errorf("%s: status %s owner %s type %s labels %v", name, m.Status, m.Owner, m.Type, m.Labels)
		}
		if _, err := r.SharedMetric(name, want.typ, "iam"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The buckets the service already emits.
	want := []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5}
	if got := r.Buckets("token_request"); !slices.Equal(got, want) {
		t.Errorf("token_request preset: %v", got)
	}
}

const issuerLabels = `domain="iam",service="platform-token-issuer",environment="prod"`

func TestTokenIssuerScrapeIsCompliant(t *testing.T) {
	const counter = "# TYPE platform_token_issuer_token_requests_total counter\nplatform_token_issuer_token_requests_total{" + issuerLabels
	ok := counter + `,grant="exchange",outcome="failure",reason="not_a_member"} 1` + "\n" +
		"# TYPE platform_token_issuer_key_refresh_total counter\n" +
		"platform_token_issuer_key_refresh_total{" + issuerLabels + `,result="error"} 1` + "\n" +
		"# TYPE platform_token_issuer_ledger_bytes gauge\n" +
		"platform_token_issuer_ledger_bytes{" + issuerLabels + "} 4096\n"
	if code, stdout, stderr := run(t, ok, "check"); code != 0 {
		t.Fatalf("code %d\n%s%s", code, stdout, stderr)
	}

	for name, c := range map[string]struct{ scrape, rule string }{
		"unknown grant":   {counter + `,grant="password",outcome="success",reason="none"} 1`, "label-value"},
		"old outcome":     {counter + `,grant="system",outcome="issued",reason="none"} 1`, "label-value"},
		"missing label":   {counter + `,grant="system",outcome="success"} 1`, "label-vocabulary"},
		"tenant label":    {counter + `,grant="system",outcome="success",reason="none",tenant_id="t"} 1`, "prohibited-label"},
		"unlisted metric": {"# TYPE platform_token_issuer_other_total counter\nplatform_token_issuer_other_total{" + issuerLabels + "} 1", "namespace"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, _ := run(t, c.scrape+"\n", "check")
			if code != 1 || !strings.Contains(stdout, c.rule) {
				t.Errorf("code %d, want a %s finding\n%s", code, c.rule, stdout)
			}
		})
	}

	// Approved: a strict run needs no exemption.
	approved := counter + `,grant="system",outcome="success",reason="none"} 1` + "\n"
	if code, stdout, _ := run(t, approved, "check", "-strict"); code != 0 {
		t.Errorf("strict: code %d\n%s", code, stdout)
	}
}
