# prometheus-mailgun-exporter
Prometheus Mailgun Exporter

## Build
`make` will build both binary and Docker image

## Run
The exporter will serve metrics on `http://<ip>:9616/metrics`, and a healthz endpoint on `http://<ip>:9616/healthz` for use in Kubernetes

`export MG_API_KEY=<api_key>`

* Docker
  1. `docker run -ti --rm --name prometheus-mailgun-exporter -e MG_API_KEY -p 9616:9616 missionlane/prometheus-mailgun-exporter:latest`
* Binary
  1. `./prometheus-mailgun-exporter`

## Configuration

| Variable | Description | Default |
|----------|-------------|---------|
| `MG_API_KEY` | Mailgun API key (required) | |
| `API_BASE` | Mailgun API base URL | `https://api.mailgun.net` |

## Europe Users

`export API_BASE=https://api.eu.mailgun.net`

## Metrics

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `mailgun_up` | Gauge | | `1` if listing domains from the Mailgun API succeeded, `0` otherwise |
| `mailgun_domain_state` | Gauge | `name` | `1` if the domain is `active`, `0` otherwise |
| `mailgun_domain_scrape_success` | Gauge | `name` | `1` if fetching metrics for the domain succeeded, `0` if it failed |
| `mailgun_scrape_errors_total` | Counter | | Total errors encountered while scraping the Mailgun API (listing domains and fetching per-domain metrics) |

Per-domain 4-hour rolling analytics are exported as `mailgun_domain_stats_*` gauges (`accepted`, `clicked`, `complained`, `delivered`, `failed_permanent`, `failed_temporary`, `opened`, `stored`, `unsubscribed`) labeled by `name` (and `type` where applicable).

### Example Alerts

```promql
# Mailgun API unreachable
mailgun_up == 0

# Active domain metrics scrape failing
mailgun_domain_scrape_success == 0 and on(name) mailgun_domain_state == 1

# Ongoing or intermittent scrape errors
increase(mailgun_scrape_errors_total[15m]) > 0
```

## Dashboard
A Grafana dashboard is included in [grafana/dashboard.json](grafana/dashboard.json).
