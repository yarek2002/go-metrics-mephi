import argparse
import concurrent.futures
import http.client
import json
import math
import threading
import time
from collections import Counter

parser = argparse.ArgumentParser()
parser.add_argument("--rps", type=int, default=500)
parser.add_argument("--seconds", type=int, default=10)
parser.add_argument("--port", type=int, default=18080)
parser.add_argument("--host-header", help="HTTP Host header for ingress routing")
args = parser.parse_args()
if args.rps <= 0 or args.seconds <= 0:
    parser.error("rps and seconds must be positive")

local = threading.local()
timestamp = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def send(index):
    started = time.perf_counter()
    if not hasattr(local, "connection"):
        local.connection = http.client.HTTPConnection("127.0.0.1", args.port, timeout=3)
    body = json.dumps({
        "timestamp": timestamp,
        "cpu": 50 + 4 * math.sin(index * 2 * math.pi / 25) + (25 if index % 43 == 0 else 0),
        "rps": args.rps,
    })
    try:
        headers = {"Content-Type": "application/json"}
        if args.host_header:
            headers["Host"] = args.host_header
        local.connection.request("POST", "/events", body, headers)
        response = local.connection.getresponse()
        response.read()
        return response.status, (time.perf_counter() - started) * 1000
    except (OSError, http.client.HTTPException):
        local.connection.close()
        return "error", (time.perf_counter() - started) * 1000


with concurrent.futures.ThreadPoolExecutor(max_workers=24) as executor:
    started = time.perf_counter()
    futures = []
    for index in range(args.rps * args.seconds):
        delay = started + index / args.rps - time.perf_counter()
        if delay > 0:
            time.sleep(delay)
        futures.append(executor.submit(send, index))
    results = [future.result() for future in futures]
    elapsed = time.perf_counter() - started

statuses = Counter(status for status, _ in results)
latency = sorted(value for status, value in results if status == 202)
print(json.dumps({
    "target_rps": args.rps,
    "elapsed_seconds": round(elapsed, 3),
    "statuses": {str(status): count for status, count in statuses.items()},
    "accepted_rps": round(statuses[202] / elapsed, 2),
    "success_percent": round(100 * statuses[202] / len(results), 2),
    "p95_http_ms": round(latency[math.ceil(.95 * len(latency)) - 1], 3) if latency else None,
}, indent=2))
if not latency:
    raise SystemExit(1)

