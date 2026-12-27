import concurrent.futures
import http.client
import json
import math
import os
from pathlib import Path
import subprocess
import tempfile
import threading
import time

root = Path(__file__).resolve().parents[1]
ports = {"memory": 18180, "redis": 18181}


def request(port, path, body=None):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
    try:
        connection.request("POST" if body else "GET", path, body)
        response = connection.getresponse()
        response.read()
        return response.status
    finally:
        connection.close()


def benchmark(port):
    local = threading.local()
    connections = []

    def measure(index):
        if not hasattr(local, "connection"):
            local.connection = http.client.HTTPConnection("127.0.0.1", port, timeout=3)
            connections.append(local.connection)
        started = time.perf_counter()
        local.connection.request("GET", "/analyze")
        response = local.connection.getresponse()
        response.read()
        if response.status != 200:
            raise RuntimeError(f"Unexpected GET status: {response.status}")
        return (time.perf_counter() - started) * 1000, response.getheader("X-Cache")

    try:
        with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
            results = list(pool.map(measure, range(4000)))
    finally:
        for connection in connections:
            connection.close()
    timings = sorted(latency for latency, _ in results)
    return {
        "requests": len(results),
        "connections": 8,
        "p95_ms": round(timings[math.ceil(.95 * len(timings)) - 1], 4),
        "redis_hits": sum(header == "HIT" for _, header in results),
    }


redis = None
apps = []
with tempfile.TemporaryDirectory() as directory:
    try:
        binary = Path(directory) / "go-metrics.exe"
        subprocess.run(["go", "build", "-o", str(binary), "."], cwd=root, check=True)
        redis = subprocess.check_output(
            ["docker", "run", "--rm", "-d", "-p", "127.0.0.1::6379", "redis:7-alpine"],
            text=True,
        ).strip()
        address = subprocess.check_output(
            ["docker", "port", redis, "6379/tcp"], text=True
        ).strip()
        for _ in range(40):
            ping = subprocess.run(
                ["docker", "exec", redis, "redis-cli", "ping"],
                capture_output=True, text=True,
            )
            if ping.stdout.strip() == "PONG":
                break
            time.sleep(.25)
        else:
            raise RuntimeError("Redis did not become ready")
        for mode, port in ports.items():
            env = dict(os.environ, HTTP_ADDR=f"127.0.0.1:{port}",
                       REDIS_ADDR=address if mode == "redis" else "")
            app = subprocess.Popen([str(binary)], env=env)
            apps.append(app)
            for _ in range(40):
                if app.poll() is not None:
                    raise RuntimeError(f"{mode} instance exited. Is port {port} free?")
                try:
                    if request(port, "/healthz") == 204:
                        break
                except OSError:
                    pass
                time.sleep(.1)
            else:
                raise RuntimeError(f"{mode} instance did not become ready")
            event = '{"timestamp":"2026-12-27T15:00:00Z","cpu":50,"rps":100}'
            if request(port, "/events", event) != 202:
                raise RuntimeError(f"{mode} instance rejected seed event")
        time.sleep(.2)
        results = {mode: benchmark(port) for mode, port in ports.items()}
        if not results["redis"]["redis_hits"]:
            raise RuntimeError("No Redis cache hits were observed")
        result = json.dumps(results, indent=2)
        evidence = root / "evidence" / "cache-latency.json"
        evidence.parent.mkdir(exist_ok=True)
        evidence.write_text(result + "\n", encoding="utf-8")
        print(result)
        print(f"Evidence saved to {evidence}")
    finally:
        for app in apps:
            app.terminate()
            app.wait()
        if redis:
            subprocess.run(["docker", "stop", redis], stdout=subprocess.DEVNULL)
