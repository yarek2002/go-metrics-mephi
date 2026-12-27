package main

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

var latencyBounds = [...]float64{.001, .005, .01, .025, .05, .1, .25, 1}

type httpMetrics struct {
	mu      sync.Mutex
	count   uint64
	failed  uint64
	sum     float64
	buckets [len(latencyBounds)]uint64
}

func (s *service) measure(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		response := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next(response, r)
		elapsed := time.Since(start).Seconds()
		m := &s.httpMetrics
		m.mu.Lock()
		defer m.mu.Unlock()
		m.count++
		if response.status >= 400 {
			m.failed++
		}
		m.sum += elapsed
		for i, upper := range latencyBounds {
			if elapsed <= upper {
				m.buckets[i]++
			}
		}
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (s *service) metrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	for _, metric := range []struct {
		name, kind string
		value      uint64
	}{
		{"events_processed_total", "counter", s.processed.Load()},
		{"anomalies_total", "counter", s.anomalies.Load()},
		{"events_rejected_total", "counter", s.rejected.Load()},
		{"queue_depth", "gauge", uint64(len(s.queue))},
	} {
		fmt.Fprintf(w, "# TYPE go_metrics_%s %s\ngo_metrics_%s %d\n", metric.name, metric.kind, metric.name, metric.value)
	}

	m := &s.httpMetrics
	m.mu.Lock()
	count, failed, sum, buckets := m.count, m.failed, m.sum, m.buckets
	m.mu.Unlock()
	fmt.Fprintf(w, "# TYPE go_metrics_http_requests_total counter\ngo_metrics_http_requests_total %d\n", count)
	fmt.Fprintf(w, "# TYPE go_metrics_http_errors_total counter\ngo_metrics_http_errors_total %d\n", failed)
	fmt.Fprintln(w, "# TYPE go_metrics_http_duration_seconds histogram")
	for i, upper := range latencyBounds {
		fmt.Fprintf(w, "go_metrics_http_duration_seconds_bucket{le=\"%g\"} %d\n", upper, buckets[i])
	}
	fmt.Fprintf(w, "go_metrics_http_duration_seconds_bucket{le=\"+Inf\"} %d\n", count)
	fmt.Fprintf(w, "go_metrics_http_duration_seconds_sum %g\ngo_metrics_http_duration_seconds_count %d\n", sum, count)
}
