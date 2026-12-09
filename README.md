# song

**song** is a minimal web server written in **Go with the standard library only** (no third-party dependencies) that:

- serves static web resources,
- upserts them over HTTP,
- processes Go templates, and
- exposes HTML template tags as **reusable web components** accessible from any stored HTML file.

Built by [Azzurro Technology Inc.](https://github.com/azzurrotech) · repository: <https://github.com/azzurrotech/song> · MIT licensed.

---

## Feature set

### Core
| Feature | Details |
|---|---|
| Static resource serving | Any stored file is served at its path with correct MIME type and HTTP range support (`http.ServeContent`). |
| HTTP upserts | `PUT /api/resources/{path...}` creates or replaces a resource (multi-segment paths supported). `PUT` returns `201` on create, `200` on replace. |
| Deletion | `DELETE /api/resources/{path...}` removes a resource and prunes directories left empty. |
| Go template processing | Stored files ending in `.html` are parsed and executed as `text/template` documents; parse/execute failures return `400`, never a crash. |
| Reusable components | The template tag `{{component "name" .}}` includes the component stored at `components/<name>.html`. Components may nest, may be used from **any** stored HTML file, and cycles are detected (nesting depth is capped). |
| JSON API | List resources (`GET /api/resources`) and components (`GET /api/components`), read a raw component (`GET /api/components/{name}`), upsert/delete both. |
| Built-in dashboard | Card-based responsive UI (vanilla HTML/CSS/JS, no frameworks, embedded in the binary) for uploading, browsing, deleting resources and editing components. |
| API documentation | OpenAPI 3.0 spec served at `GET /openapi.yaml`, human-readable reference at `GET /docs`. |
| Liveness probe | `GET /healthz` → `ok`. |

### Security (see [SECURITY.md](SECURITY.md))
| Control | How it works |
|---|---|
| Shared-secret auth | Mutating calls require the `X-Song-Key` header; compared in constant time. A 256-bit key is auto-generated on first start. |
| Path-traversal defense | Every stored path is validated segment-by-segment and re-checked against the store root; `..`, `.`, empty segments and backslashes are rejected. |
| Upload size cap | `max_upload_bytes` enforced on every upsert (`413` when exceeded). |
| Rate limiting | Per-client-IP token bucket (`rate_limit.rps` / `burst`), with idle-bucket janitor; `429` when exhausted. |
| HTTP method allowlist | Only configured methods are accepted; anything else gets `405`. |
| Response hardening headers | Strict CSP, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` on every response. |
| CORS allowlist | Cross-origin access only for origins listed in `cors_origins` (empty = none). |
| Config hygiene | Config file is written/read with mode `0600`, rejects unknown fields, and fails fast on invalid values. |
| Server timeouts | `ReadHeaderTimeout`, read/write/idle timeouts, graceful shutdown on SIGINT/SIGTERM. |

### Deployment
- **Docker** — multi-stage build, non-root runtime image (`Dockerfile`).
- **Arch / Ubuntu Linux** — hardened systemd unit (`deploy/song.service`).
- **Bare binary** — single static Go binary, zero runtime dependencies.

---

## Quick start

```sh
# build (Go 1.24+, no external modules needed)
go build -o song .

# run — config.json is auto-generated with secure defaults on first start
./song -config ./config.json
```

Then open <http://localhost:8080> for the dashboard, or try the API:

```sh
KEY=$(python3 -c "import json;print(json.load(open('config.json'))['api_key'])")

curl -X PUT -H "X-Song-Key: $KEY" --data '<b>hi {{.Name}}</b>' http://localhost:8080/api/components/greeting
curl -X PUT -H "X-Song-Key: $KEY" --data '{{component "greeting" .}}'  http://localhost:8080/api/resources/pages/hello.html
curl http://localhost:8080/pages/hello.html
```

### Using components

Any stored `.html` file can include any component:

```html
{{component "nav" .}}
<main>
  {{component "card" .}}
</main>
{{component "footer" .}}
```

Components receive whatever data you pass (`.`, or anything else) and may themselves include other components. Names must match `[A-Za-z0-9][A-Za-z0-9._-]*`.

## Configuration format

song is configured **exclusively** through a single JSON file (`-config <path>`, default `config.json`). If the file does not exist it is created automatically with secure defaults (mode `0600`). Unknown fields are rejected, and every value is validated on load.

| Field | Type | Default | Description |
|---|---|---|---|
| `listen` | string | `":8080"` | Host:port the server listens on. |
| `root` | string | `"./data"` | Directory holding stored resources and `components/`. |
| `api_key` | string (64 hex) | auto-generated | Shared secret required as `X-Song-Key` for `PUT`/`DELETE`. |
| `cors_origins` | []string | `[]` | Allowed CORS origins; empty disables cross-origin access. `"*"` allows all. |
| `max_upload_bytes` | int | `10485760` | Maximum size of a single upserted resource (bytes). |
| `rate_limit.rps` | float | `20` | Sustained requests/second per client IP. |
| `rate_limit.burst` | int | `40` | Burst capacity of the per-client token bucket. |
| `methods_allowed` | []string | `["GET","HEAD","PUT","DELETE"]` | Accepted HTTP methods; must include `GET`. |

See [`config.example.json`](config.example.json).

## HTTP API (summary)

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/` | – | Card-based dashboard (HTML). |
| GET | `/{resource}` | – | Serve a stored resource; `.html` files render as templates. |
| GET | `/api/resources` | – | List resources (JSON). |
| PUT | `/api/resources/{path...}` | ✔ | Upsert a resource. |
| DELETE | `/api/resources/{path...}` | ✔ | Delete a resource. |
| GET | `/api/components` | – | List components (JSON). |
| GET | `/api/components/{name}` | – | Raw component template text. |
| PUT | `/api/components/{name}` | ✔ | Upsert a component. |
| DELETE | `/api/components/{name}` | ✔ | Delete a component. |
| GET | `/openapi.yaml` | – | OpenAPI 3.0 specification. |
| GET | `/docs` | – | Human-readable API reference. |
| GET | `/healthz` | – | Liveness probe. |

Full machine-readable spec: [`openapi.yaml`](openapi.yaml) / live at `GET /openapi.yaml`.

## Testing

Unit tests use only the standard-library `testing` package (plus `net/http/httptest`):

```sh
go test ./...
go vet ./...
```

Coverage spans config loading/validation/key generation, store path validation and persistence, template rendering (components, nesting, cycles, invalid names), and full HTTP behavior (auth, traversal rejection, size caps, rate limiting, CORS, security headers, method filtering).

## Deployment

### Docker

```sh
docker build -t azzurrotech/song .
docker run --rm -p 8080:8080 -v song-data:/data azzurrotech/song
```

The container runs as the non-root `song` user; `/data` is a volume holding the store and the auto-generated config.

### Arch / Ubuntu (systemd)

```sh
sudo useradd -r -s /usr/sbin/nologin song
sudo mkdir -p /opt/song/data /etc/song
sudo cp song /usr/local/bin/song
sudo cp deploy/song.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now song
```

The unit applies `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome` and `PrivateTmp` hardening. On Ubuntu you may additionally run `systemd-analyze security song.service` to audit it.

## Project layout

```
main.go                     entrypoint, flags, graceful shutdown, embedded OpenAPI spec
openapi.yaml                canonical OpenAPI 3.0 document (served at /openapi.yaml)
internal/config             config format, validation, auto-generation
internal/store              file-backed store with path-traversal defense
internal/render             template engine + {{component}} tag
internal/server             HTTP API, middleware chain, embedded dashboard UI
Dockerfile                  multi-stage non-root container build
deploy/song.service         hardened systemd unit (Arch & Ubuntu)
SECURITY.md                 security policy and reporting process
```

## License

MIT — Copyright (c) 2026 Azzurro Technology Inc. See [LICENSE](LICENSE).
