package gincommon

import (
	"context"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus/push"
)

// DefaultPushTimeout bounds PushMetrics when PushConfig.Timeout is zero.
const DefaultPushTimeout = 10 * time.Second

// PushConfig configures PushMetrics.
type PushConfig struct {
	// URL of the Pushgateway, e.g. from PROMETHEUS_PUSHGATEWAY_URL. Empty makes
	// PushMetrics a no-op.
	URL string
	// Job is the Pushgateway job name; required when URL is set.
	Job string
	// Grouping holds extra grouping labels, e.g. {"cronjob": "addon-expiry"}.
	Grouping map[string]string
	// Timeout bounds the push; zero is DefaultPushTimeout.
	Timeout time.Duration
}

// PushMetrics pushes MetricsGatherer()'s metrics to a Pushgateway, for
// short-lived processes (CronJobs) Prometheus cannot scrape. Call it once at the
// end of a run.
//
// A push REPLACES the whole group (HTTP PUT): every metric previously pushed under
// the same job and grouping labels and not pushed now is deleted. A job that fails
// before it has set its gauges would push them at zero and clear firing alerts, so
// skip the push for a run whose results are not trustworthy.
func PushMetrics(ctx context.Context, cfg PushConfig) error {
	if cfg.URL == "" {
		return nil
	}
	if cfg.Job == "" {
		return errors.New("gincommon: PushConfig.Job is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultPushTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	p := push.New(cfg.URL, cfg.Job).Gatherer(MetricsGatherer())
	for k, v := range cfg.Grouping {
		p = p.Grouping(k, v)
	}
	return p.PushContext(ctx)
}
