package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	ossignal "os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

const queueSize = 4096

type analysisCache interface {
	get(context.Context) ([]byte, error)
	put(context.Context, []byte) error
}

type service struct {
	httpMetrics httpMetrics
	cache       analysisCache
	queue       chan event
	latest      atomic.Pointer[snapshot]
	processed   atomic.Uint64
	anomalies   atomic.Uint64
	rejected    atomic.Uint64
}

func (s *service) run() {
	var analytics analyzer
	for e := range s.queue {
		result := analytics.observe(e)
		s.latest.Store(&result)
		if result.CPU.Anomaly || result.RPS.Anomaly {
			s.anomalies.Add(1)
		}
		s.processed.Add(1)
	}
}

func (s *service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /events", s.measure(s.ingest))
	mux.HandleFunc("GET /analyze", s.measure(s.analyze))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /metrics", s.metrics)
	return mux
}

func (s *service) ingest(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	var e event
	if err := decoder.Decode(&e); err != nil {
		http.Error(w, "invalid JSON event", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		http.Error(w, "expected exactly one JSON event", http.StatusBadRequest)
		return
	}
	if e.Timestamp.IsZero() || e.CPU == nil || e.RPS == nil ||
		*e.CPU < 0 || *e.CPU > 100 || *e.RPS < 0 || *e.RPS > 1e12 {
		http.Error(w, "expected timestamp, cpu in [0,100], rps in [0,1e12]", http.StatusBadRequest)
		return
	}
	select {
	case s.queue <- e:
		w.WriteHeader(http.StatusAccepted)
	default:
		s.rejected.Add(1)
		http.Error(w, "analytics queue is full", http.StatusServiceUnavailable)
	}
}

func (s *service) analyze(w http.ResponseWriter, r *http.Request) {
	result := s.latest.Load()
	if result == nil {
		http.Error(w, "no processed events", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if s.cache != nil {
		payload, err := s.cache.get(r.Context())
		if err == nil && json.Valid(payload) {
			w.Header().Set("X-Cache", "HIT")
			_, _ = w.Write(payload)
			return
		}
		if err == nil {
			payload, err = json.Marshal(result)
			if err == nil {
				_ = s.cache.put(r.Context(), payload)
			}
		}
		w.Header().Set("X-Cache", "MISS")
	}
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("write analysis: %v", err)
	}
}

func main() {
	s := &service{queue: make(chan event, queueSize)}
	if address := os.Getenv("REDIS_ADDR"); address != "" {
		host, err := os.Hostname()
		if err != nil {
			log.Fatal(err)
		}
		s.cache = &redisCache{address: address, key: "go-metrics:analysis:" + host}
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		s.run()
	}()

	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	server := &http.Server{
		Addr: address, Handler: s.routes(), ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second,
	}
	ctx, stop := ossignal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverDone := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", address)
		serverDone <- server.ListenAndServe()
	}()

	select {
	case err := <-serverDone:
		log.Fatal(err)
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Fatal(err)
		}
		if err := <-serverDone; !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
		close(s.queue)
		<-workerDone
		log.Printf("processed=%d anomalies=%d rejected=%d", s.processed.Load(), s.anomalies.Load(), s.rejected.Load())
	}
}
