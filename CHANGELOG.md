# Changelog

## v0.1.0 (2026-07-03)

Initial release of LogMind.

### Added
- Log ingestion via POST /logs with per-IP rate limiting
- O(1) zero-allocation sliding-window incident detection
- Async batched worker pool (3.5x throughput vs individual writes)
- SQLite persistence with WAL mode and crash recovery
- Prometheus metrics and pre-built Grafana dashboard
- Live-reloading HTML ops dashboard
- Built-in traffic simulator for testing
- Client examples: curl, Go, Python, Node.js
- Docker Compose quick start
- CI/CD pipelines with security scanning (govulncheck, gosec, semgrep, trivy, checkov)
