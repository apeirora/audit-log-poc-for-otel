# audit-loss

Standalone demo of audit log delivery through a sidecar collector, a toxic proxy, main and secondary collectors, and a file sink. It does
not use the rest of this repository.

## Requirements

- Docker Desktop, with the daemon running
- Network access on the first build (the collector image downloads `otelcol-contrib` 0.128.0)
- Go 1.25, only if you want to run tests outside Docker

## Start

From the repository root:

```powershell
docker compose -f audit-loss/compose.yaml up -d --build
```

The first build pulls base images and the collector release. When the containers are up, open the UI at <http://localhost:18083>.

Published ports bind to `127.0.0.1` only. This is a local demo, not an authenticated service; the UI also has access to the Docker socket to
run failure scenarios.

Run IDs must contain 1–128 ASCII letters, digits, hyphens, or underscores. The sink rejects invalid IDs and confines file access to each run
directory, including when symbolic links are present. This does not disable any failure-injection scenario.

| Service                    | URL                      |
| -------------------------- | ------------------------ |
| UI                         | <http://localhost:18083> |
| Log spammer                | <http://localhost:18080> |
| Toxic proxy                | <http://localhost:18081> |
| Audit sink                 | <http://localhost:18082> |
| Sidecar health             | <http://localhost:13133> |
| Main collector health      | <http://localhost:13134> |
| Secondary collector health | <http://localhost:13135> |

## Scenarios

The script waits until the stack is healthy, sends a short run, and checks the sink.

```powershell
powershell -File audit-loss/scripts/audit-loss.ps1 happy
powershell -File audit-loss/scripts/audit-loss.ps1 main-unreachable
powershell -File audit-loss/scripts/audit-loss.ps1 malformed
```

| Argument           | What passes                                                                                                        |
| ------------------ | ------------------------------------------------------------------------------------------------------------------ |
| `happy`            | received equals sent, every record on `main`                                                                       |
| `main-unreachable` | `to-main` is blackholed, records land on `secondary`, then the fault is cleared and the next run returns to `main` |
| `malformed`        | odd sequences are broken JSON: some records arrive, some are rejected                                              |

## Tests without Docker

The UI sources are in `internal/ui/static/` (`index.html`, `style.css`, and `app.js`). Go embeds them in the UI binary with `go:embed`; no
frontend build or runtime files are needed. Rebuild the binary or Docker image after changing these files.

```powershell
cd audit-loss
go test ./...
```

## Stop

```powershell
docker compose -f audit-loss/compose.yaml down
```

Add `-v` to also delete the queue and sink volumes.
