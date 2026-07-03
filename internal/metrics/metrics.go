package metrics

import "time"

// TODO: expose Prometheus counters and histograms for request and controller activity.

type Recorder interface {
	ObserveRequest(duration time.Duration, success bool)
	ObserveController(name string, duration time.Duration, success bool)
	IncAuditEvent(name string)
}
