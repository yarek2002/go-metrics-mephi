package main

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSyntheticQuality(t *testing.T) {
	var w window
	var tp, fp, tn, fn int
	var absoluteError, total float64
	for i := 0; i < 1050; i++ {
		value := 50 + 4*math.Sin(float64(i)*2*math.Pi/25)
		anomaly := i >= 50 && i%43 == 0
		if anomaly {
			value += 25
		}
		if i >= windowSize {
			absoluteError += math.Abs(value - w.mean())
			total += value
		}
		got := w.observe(value)
		if i < windowSize {
			continue
		}
		switch {
		case anomaly && got.Anomaly:
			tp++
		case anomaly:
			fn++
		case got.Anomaly:
			fp++
		default:
			tn++
		}
	}
	f1 := float64(2*tp) / float64(2*tp+fp+fn)
	fpr := float64(fp) / float64(fp+tn)
	forecast := 1 - absoluteError/total
	t.Logf("TP=%d FP=%d TN=%d FN=%d F1=%.2f%% FPR=%.2f%% forecast (1-WAPE)=%.2f%%",
		tp, fp, tn, fn, 100*f1, 100*fpr, 100*forecast)
	if f1 <= .70 || fpr >= .10 || forecast <= .70 {
		t.Fatal("synthetic quality targets failed")
	}
}

func TestWindowConstantAndEviction(t *testing.T) {
	var w window
	for range windowSize {
		got := w.observe(10)
		if got.Anomaly || got.Average != 10 {
			t.Fatalf("unexpected warmup result: %+v", got)
		}
	}
	got := w.observe(60)
	if !got.Anomaly || got.ZScore != nil || got.Average != 11 {
		t.Fatalf("unexpected spike result: %+v", got)
	}
	for range windowSize {
		got = w.observe(10)
	}
	if got.Average != 10 {
		t.Fatalf("spike was not evicted: %+v", got)
	}
}

func TestHTTPFlow(t *testing.T) {
	s := &service{queue: make(chan event, 1)}
	handler := s.routes()
	body := `{"timestamp":"2026-12-27T12:00:00Z","cpu":50,"rps":1000}`
	tests := []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/healthz", "", 204},
		{"GET", "/analyze", "", 503},
		{"POST", "/events", body + "{}", 400},
		{"POST", "/events", body, 202},
		{"POST", "/events", body, 503},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != tc.status {
			t.Fatalf("%s %s: got %d, want %d", tc.method, tc.path, rec.Code, tc.status)
		}
	}
	close(s.queue)
	s.run()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/analyze", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), fmt.Sprintf("\"rolling_average\":%d", 1000)) ||
		s.processed.Load() != 1 || s.rejected.Load() != 1 {
		t.Fatalf("unexpected analysis response: %d %s", rec.Code, rec.Body.String())
	}
}
