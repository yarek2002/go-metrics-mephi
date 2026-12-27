# Go Metrics

Stage 1 checkpoint for the Go and Kubernetes coursework.

## Start and verify the core

Requires Go 1.22 or later. Run these commands from the project directory.

    go test -count=1 -v ./...
    go run .

Use a separate terminal for the local HTTP load test (Python 3, standard library only).

    python scripts/load.py --port 8080 --rps 500 --seconds 10

POST /events accepts one JSON object. Example payload:

    {"timestamp":"2026-12-27T12:00:00Z","cpu":50,"rps":1000}

HTTP 202 means the event entered the in-memory queue. HTTP 503 means the queue was full. GET /analyze returns the latest completed snapshot; GET /healthz returns 204 while the HTTP service is listening.

The worker processes events in queue order. It estimates the next value from the mean of the previous 50 values and scores the incoming value against the same window. The average returned to callers includes the incoming value. Scoring starts after 50 baseline events. For a constant baseline, a differing value is anomalous and the undefined z-score is represented by null.

## Verification status

evidence/go-test.txt contains the synthetic experiment and in-process HTTP handler checks. The synthetic scores apply to the stated periodic baseline and injected spikes. The separate network benchmark requires a host that allows loopback TCP connections. The development sandbox rejected the loopback connection with WinError 10013 and blocked Docker API access and Go module downloads. Redis protocol parsing and HTTP cache hit, miss and fallback are covered by local tests. A live Redis integration test and measured HTTP throughput remain pending.


## Redis cache

Set REDIS_ADDR to host:port before starting the service. When unset, analysis reads the latest snapshot directly from memory. GET /analyze reports X-Cache HIT or MISS with Redis enabled. Each instance has its own cache key and a one-second TTL. Redis failures fall back to the latest in-memory snapshot. POST /events and the analytics worker do not make Redis requests.

The minimal RESP client targets a private Redis instance without authentication for the local lab. It opens a connection per cache operation; this cost must be included in the eventual cache latency comparison.

## Stage 1 results

The Windows host run returned Redis PONG and HTTP cache MISS followed by HIT.
At a target of 500 requests per second for 10 seconds, all 5000 requests received HTTP 202.
Measured throughput was 499.75 accepted requests per second and HTTP p95 was 0.541 ms.
This test measures HTTP acceptance on the local Windows host. It does not measure Kubernetes or the
time from accepting an event to producing its analysis.

## Stage 2 container image

Build from the project directory with Docker Desktop in Linux container mode:

    docker build -t go-metrics:local .
    docker image inspect go-metrics:local --format '{{.Size}}'

Run this PowerShell smoke test on a host with Docker and localhost access:

    powershell.exe -NoProfile -File .\scripts\verify-image.ps1

The runtime image contains a static Go executable and starts as a numeric non-root user.

## Stage 2 Minikube

The verified Windows Docker build reported an image size of 2625749 bytes and HTTP 204 on /healthz.
With Docker Desktop running in Linux container mode, install Minikube and Helm and ensure kubectl is on PATH.
Run scripts/deploy-minikube.ps1 from PowerShell. It creates a separate go-metrics-lab profile and
go-metrics namespace, installs standalone Redis with the Bitnami Helm chart, and applies the app manifests.
The controller requires the ingress addon and CPU autoscaling requires the metrics-server addon.

To check the Ingress on Windows without editing the hosts file, run this in a separate terminal:

    kubectl --context go-metrics-lab -n ingress-nginx port-forward svc/ingress-nginx-controller 18081:80

Then check the routed endpoint:

    curl.exe -i -H "Host: go-metrics.local" http://127.0.0.1:18081/healthz

Expected status: HTTP 204. Check HPA CPU metrics once the metrics server has collected samples:

    kubectl --context go-metrics-lab -n go-metrics get hpa
    kubectl --context go-metrics-lab -n go-metrics top pods
