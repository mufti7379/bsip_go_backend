# BSIP Go-Gin Backend (`mvp/`) — Fase 1 & 1.5 (MySQL Existing)

Migrasi Full Backend **Bank Sampah Induk Patriot (BSIP / ETOS)** dari CodeIgniter 4.7 ke **Go + Gin** dengan database **MySQL 8.4 existing**, lengkap dengan Web Admin SSR HTML, Prometheus `/metrics`, Docker Compose, unit `systemd`, konfigurasi Nginx, dan GitHub Actions CI.

## Prasyarat
- Go `1.26.0+` (terverifikasi penuh di Go `1.26.0` dan Go `1.27.5`)
- MySQL `8.4` dengan skema `bsip_login_2026-07-19_150150.sql` (+ patch `BAGIAN 2`)
- Opsional: Redis (`REDIS_HOST`), Cloudflare R2 / S3 (`OCI_OS_*`), SMTP (`SMTP_*`), Docker + Docker Compose

## Konfigurasi Environment
Salin `.env.example` menjadi `.env` lalu sesuaikan kredensial produksi:
```bash
cd mvp
cp .env.example .env
```

| Variabel | Alias CI4 | Default | Keterangan |
|---|---|---|---|
| `ETOS_ENV` | `CI_ENVIRONMENT` | `development` | `development` / `production` |
| `GIN_MODE` | — | `release` (prod) | Mode Gin (`release` untuk produksi) |
| `PORT` | `APP_PORT` | `8080` | Port HTTP server Gin |
| `APP_BASE_URL` | `app.baseURL` | `http://localhost:8080` | Base URL publik |
| `COOKIE_SECURE` | `cookie.secure` | `true` | Flag `Secure` cookie session & CSRF |
| `TRUSTED_PROXIES` | — | `""` (disabled) | Daftar CIDR/IP reverse proxy tepercaya (dipisah koma) |
| `DB_HOST` / `DB_PORT` / `DB_NAME` / `DB_USER` / `DB_PASS` | `database.default.*` | `127.0.0.1` / `3306` / `bsip_login` / `root` / `""` | Kredensial MySQL 8.4 |
| `DB_SSL_CA` | `database.default.sslCa` | `""` | Path file PEM CA untuk TLS MySQL |
| `REDIS_HOST` / `REDIS_PORT` / `REDIS_PASSWORD` / `REDIS_DATABASE` | — | `""` / `6379` / `""` / `0` | Konfigurasi Redis (kosong = in-memory fallback) |
| `JWT_SECRET` | — | `""` | Secret HMAC-SHA256 JWT mobile (wajib di production) |
| `PUBLIC_API_ALLOWED_IPS` / `PUBLIC_API_KEY` | — | `""` | Proteksi `/api/public/*` |
| `CORS_ALLOWED_ORIGINS` | — | `https://bsi-patriot.id,https://www.bsi-patriot.id` | Origins CORS untuk `/api/public/*` & `/api/banner` |
| `METRICS_TOKEN` | — | `""` | Token opsional untuk `GET /metrics` (`X-Metrics-Token` / `Bearer`) |
| `OCI_OS_ENDPOINT` / `OCI_OS_BUCKET` / `OCI_OS_ACCESS_KEY` / `OCI_OS_SECRET_KEY` | — | `""` | Cloudflare R2 / S3 (kosong = disk lokal) |
| `PUBLIC_UPLOADS_DIR` / `WRITABLE_DIR` | — | `public/uploads` / `writable` | Direktori penyimpanan lokal fallback |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASS` | `email.SMTP*` | `""` / `587` | SMTP email (kosong = log mailer) |

## Menjalankan dengan Docker Compose (Direkomendasikan)
```bash
cd mvp
cp .env.example .env
docker compose up -d --build
```
Menjalankan 5 container: `mysql`, `redis`, `server` (`:8080`), `photo-worker`, dan `pdf-worker`.

## Build & Jalankan Native (atau via `systemd` + Nginx)
```bash
cd mvp
go build -o bin/server ./cmd/server
go build -o bin/photo-worker ./cmd/photo-worker
go build -o bin/pdf-worker ./cmd/pdf-worker

./bin/server
./bin/photo-worker
./bin/pdf-worker
```
Template produksi tersedia di:
- Unit systemd: `deploy/systemd/bsip-server.service`, `deploy/systemd/bsip-photo-worker.service`, `deploy/systemd/bsip-pdf-worker.service`
- Nginx reverse proxy: `deploy/nginx/bsip-etos.conf`
- CI pipeline: `.github/workflows/ci.yml`

## Observability & Health Endpoints
- `GET /healthz` — Liveness probe (`200 OK`, tanpa DB/trace)
- `GET /healthz/deep` — Readiness probe MySQL + Redis (`200 ok/degraded` atau `503 down`)
- `GET /metrics` — Prometheus exposition format (`bsip_http_requests_total`, `bsip_http_request_duration_seconds_*`, `bsip_process_uptime_seconds`)

## Menjalankan Static Check & Test Suite
```bash
cd mvp
go vet ./...
go test -v -count=1 ./...
```
