# truenas-exporter

Prometheus exporter for TrueNAS SCALE (developed against 25.04). It polls the JSON-RPC 2.0
websocket API (`wss://<host>/api/current`, the REST API is deprecated) with a read-only API key
and serves the result on `:8080/metrics`.

```
truenas-exporter --config-file config.yaml [-v|-vv] [--json]
```

## Configuration

```yaml
devices:
- type: "TRUENAS"
  host: "10.1.1.5"                      # hostname or ip, optionally with :port
  api_key: "${env:TRUENAS_API_KEY}"     # ${env:NAME} or ${env:NAME:-default}
  insecure_skip_verify: true            # self-signed certificate; default false
  interval: 60s                         # poll interval; default 60s
  timeout: 30s                          # per poll, including connect and login; default 30s
  labels:                               # added to every metric of this device
    site: home
```

Secrets stay out of the file: `${env:NAME}` is replaced with the environment variable when the
file is read. Every metric carries the device `labels` and a `host` label. All devices must use
the same label names, because Prometheus rejects one metric name with different label sets.

A failed poll (login, timeout, API error) sets `truenas_up` to 0 and removes all pool, disk,
alert and info series, so `absent()` alerts fire instead of stale values being served. The
connection is re-established on the next poll.

### Read-only API key (TrueNAS 25.04)

1. Credentials > Local Users > Add: user `metrics`, no password login, no shell, no sudo.
2. Give the user the `Readonly Administrator` role (it covers `pool.query`, `alert.list` and
   `system.info`).
3. Credentials > Local Users > `metrics` > API Keys > Add, name it `truenas-exporter`, and copy
   the key, which is shown once. Use it only over HTTPS, as TrueNAS revokes keys that are sent
   over plain HTTP.
4. Pass it as `TRUENAS_API_KEY` to the exporter.

## Metrics

| Metric | Labels | Meaning |
|--------|--------|---------|
| `truenas_up` | | 1 if the last poll succeeded |
| `truenas_last_success_timestamp_seconds` | | Unix time of the last successful poll |
| `truenas_poll_duration_seconds` | | Duration of the last poll |
| `truenas_info` | `version`, `hostname` | constant 1 (from `system.info`) |
| `truenas_alerts` | `level`, `klass` | number of non-dismissed TrueNAS alerts |
| `truenas_pool_healthy` | `pool` | 1 if the pool reports itself healthy |
| `truenas_pool_status` | `pool`, `status` | 1 for the current status, 0 for the other of ONLINE, DEGRADED, FAULTED, OFFLINE, UNAVAIL, REMOVED, SUSPENDED |
| `truenas_pool_size_bytes`, `_allocated_bytes`, `_free_bytes` | `pool` | capacity |
| `truenas_pool_scrub_last_end_timestamp_seconds` | `pool` | end of the last scrub (absent while one runs, when none ran, or when the last scan was a resilver) |
| `truenas_pool_scrub_errors` | `pool` | errors found by the last scrub |
| `truenas_vdev_status` | `pool`, `vdev`, `vdev_type`, `role`, `status` | 1 for the current status of a top-level vdev; `role` is data, cache, log, spare, special or dedup |
| `truenas_disk_status` | `pool`, `vdev`, `disk`, `status` | 1 for the current status of a disk; a disk that is gone is named by its guid |
| `truenas_disk_errors` | `pool`, `disk`, `kind` | read, write and checksum errors since the last `zpool clear` (a gauge, not a counter) |

## Example alerts

```yaml
- alert: TrueNASDown
  expr: truenas_up == 0 or absent(truenas_up{job="truenas"})
  for: 5m
- alert: TrueNASPoolNotHealthy
  expr: truenas_pool_healthy == 0
- alert: TrueNASVdevNotOnline
  expr: truenas_vdev_status{status!="ONLINE"} == 1
- alert: TrueNASDiskNotOnline
  expr: truenas_disk_status{status!="ONLINE"} == 1
- alert: TrueNASDiskErrors
  expr: sum by (host, pool, disk) (truenas_disk_errors) > 0
- alert: TrueNASPoolFilling
  expr: truenas_pool_allocated_bytes / truenas_pool_size_bytes > 0.8   # critical at 0.9
- alert: TrueNASAlert
  expr: truenas_alerts{level=~"ERROR|CRITICAL|ALERT|EMERGENCY"} > 0
```

## Development

```
gofumpt -l . && go vet ./... && go test ./... && go build ./cmd/...
```

Tests run against a fake TLS websocket server in `pkg/truenas`. Releases are built by goreleaser
from tags and pushed to `ghcr.io/gentoomaniac/truenas-exporter`.
