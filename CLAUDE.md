# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

SPSC loanEasy — a Go REST API backend (module `spsc-loaneasy`) for a cooperative loan/mortgage system. Built with Fiber v2, GORM (MySQL), JWT auth, LINE Login/LIFF integration, and a cron-based notification job. Production since 2026-12-05: Docker on the on-prem host REMOT (192.168.100.142) via `deploy/onprem/docker-compose.yml`, exposed through a Cloudflare Tunnel (the Hostinger VPS at `/var/www/loaneasy` is retired).

This backend serves two separate frontends, each its own repo, both consuming this API over HTTPS at `https://api.easyloanspsc.org` (old `loanspsc.com` lapses 2027-01-15). Their origins must both be present in `ALLOWED_ORIGINS` (CORS) and `WEB_APP_URL` (links sent out, e.g. in LINE notifications). When changing auth/cookie/CORS behavior here, check impact on both.

- **Admin** (`spsc-loaneasy-admin`) — `../frontend_admin` — GitHub: `Diffking/Frontend-AdminOfficer-EasyLoan` — manual: `../frontend_admin/CLAUDE.md`
- **User** (`spsc-liff`, LIFF-based) — `../frontend-user` — GitHub: `Diffking/Frontend-User-EasyLoan` — manual: `../frontend-user/CLAUDE.md`

Workspace: `D:\File_Docker\EasyLoan\` on REMOT (192.168.100.142) since 2026-12-04 (was `D:\File_Claude\EasyLoan\` on the old PC; `D:\File_Claude\SPSC-loaneasy\` is an even older tree — do not work there).

**Hosting / deploy / ops / monitoring / backups: see [HOSTING.md](HOSTING.md).** Migration log + phase checklist (Hostinger → REMOT, 2026-12): [deploy/onprem/README.md](deploy/onprem/README.md). REMOT powers off 23:00 on Mon–Thu workday nights (officer project scripts) — schedule jobs inside on-hours.

## Git workflow (required)

`main` is the stable trunk. Never commit or push directly to `main`. Create a new branch off `main` for any new feature/fix, verify it works, then merge back. This lets the team fall back to `main` immediately if a branch breaks something.

Note: as of 2026-11, all three repos work on branch `v7` (backend lineage: `phase4-backend-masttel` → `v7`; `main` is stale). Production runs from this working tree on REMOT (`deploy/onprem`), so the checked-out `v7` here is what is deployed after `docker compose up -d --build api`.

## Commands

```bash
make run-dev       # APP_MODE=dev go run cmd/server/main.go
make run-prod       # APP_MODE=prod go run cmd/server/main.go
make build          # CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/server cmd/server/main.go
make swagger        # swag init -g cmd/server/main.go -o docs (regenerate Swagger docs)
make test           # go test -v ./...
make tidy           # go mod tidy
make migrate        # go run cmd/migrate/main.go
```

Run a single test: `go test -v ./internal/core/services/... -run TestName`

Local config: copy `.env.example` to `.env` and fill in values — `config.Load()` reads `APP_MODE` (`dev`|`prod`) and switches between `DEV_*`/`PROD_*` prefixed env vars (DB, JWT secrets, cookie security). Never commit `.env` or hardcode secrets into `docker-compose.yml`/Dockerfile — secrets are injected via `env_file: .env` at deploy time.

Docker (production = `deploy/onprem/`; run there, see HOSTING.md):
```bash
docker compose up -d --build api   # v2 only — docker-compose v1 (1.29) fails with KeyError ContainerConfig
docker compose down            # do NOT use `-v` — destroys the DB volume
```

## Architecture

Clean/hexagonal layering, request flow is strictly one direction:

```
Handler (internal/adapters/http/handlers) 
  → Service (internal/core/services) — business logic, calls repos via interface
    → Repository (internal/adapters/persistence/repositories) — GORM queries, implements interfaces from interfaces.go
      → Model (internal/adapters/persistence/models) — GORM entities / DB tables
```

Everything is wired with constructor injection in `internal/adapters/http/routes/routes.go`: repositories are constructed first, then services (given repos), then handlers (given services), then routes are registered on the Fiber app. When adding a feature, follow this same chain (model → repository + interface → service → handler → route) rather than calling GORM directly from a handler.

Route groups (`routes.go`, under `/api/v1`): `/auth`, `/auth/liff`, `/users`, `/profile`, `/mortgages` (incl. `/:id/consent` for members, `/:id/doc-checks`), `/master` (incl. `doc-items`), `/dashboard`, `/reports` (`monthly-steps`), `/loan-print`, `/admin/flommast` (import + sync), `/admin/committee` (members, visibility, pdpa-settings), `/committee` (member-side: `me`, `borrowers`, `pdpa-status`), `/admin/audit-logs`; plus `/api/v2/mobile`. `/auth/line/*` (redirect OAuth) and LINE link/unlink were disabled 2026-09-22 — LIFF only. Swagger UI `/swagger/*` is disabled in prod.

Audit log: most sensitive routes are wrapped with `audit("<action>")` middleware writing `audit_log` rows (who viewed/changed what — PDPA). Only ADMINs whose memb_no is in `AUDIT_VIEWER_MEMB_NOS` can read it (`can_view_audit` in the user payload from LIFF login, `liff_handler.go`); purged after `AUDIT_LOG_RETENTION_DAYS` (90). When adding a route that reads/changes personal data, add an `audit(...)` action. `GET /mortgages` is intentionally not audited (officer page polls every 15s).

Middleware (`internal/adapters/http/middleware`): Recover, gzip compression, Helmet security headers, rate limiting (global + separate auth / strict OTP-register / refresh limiters; OPTIONS not counted; real IP from `X-Real-IP` trusted only from proxies in `TRUSTED_PROXIES`, default localhost nginx), mode-aware logger/CORS. `AuthMiddleware` resolves the JWT from the httpOnly cookie → `Authorization: Bearer` header (the `?token=` query param path was removed 2026-09-22), then sets `userID`/`membNo`/`username`/`role` on the Fiber context. `AdminOnly()` / `OfficerOrAdmin()` middlewares gate by role.

Auth: access token (15 min, `ACCESS_TOKEN_MINUTES`) + refresh token (7 days, `REFRESH_TOKEN_DAYS`, SHA256-hashed in DB, supports rotation). LINE Login and LIFF (`line_handler.go`, `liff_handler.go`) are alternate sign-in paths that resolve to the same JWT issuance; LIFF login also handles OTP phone verification and has brute-force lockout (5 failed attempts → 30 min lock) on ID-card submission.

Legacy data: the `flommast` table (mapped read-only via the `Flommast` model, accessed through `MemberRepository`) is a pre-existing legacy member table this system reads from but never migrates or writes to — `models.AutoMigrate` explicitly excludes it. It's joined for member full-name lookups (cron reminders, doc-check notifications) and to validate `membNo` during auth.

**Flommast sync (this branch):** an on-prem MSSQL agent pushes member data to `POST /admin/flommast/sync`, authenticated by a static API key (`SYNC_API_KEY` env var, checked in `internal/adapters/http/middleware/apikey_middleware.go`, not JWT). `internal/adapters/http/handlers/flommast_sync_handler.go` handles the import and writes a `sync_log` row per run; `flommastAdminRoutes` (JWT/Admin-gated) expose `/sync-history`, `/sync-status`, `/missing` for the admin UI to inspect sync results. Treat `SYNC_API_KEY` as a production secret — it must live in `.env`, never in `docker-compose.yml` or code.

Master data (`internal/config/master_seeder.go`) is seeded on every startup: loan types, loan steps, loan docs, loan appointments, doc items (per-loan-type document checklists). Seeding uses `db.Unscoped().Where(...).First()` existence checks so it's safe to run repeatedly without duplicating soft-deleted rows.

Cron (`internal/core/services/cron_service.go`, Asia/Bangkok): 08:30 daily — finds tomorrow's mortgage appointments for users with a linked LINE account and pushes a LINE flex message (falls back to plain text), using `LINE_CHANNEL_ACCESS_TOKEN` — skipped when `LINE_REMINDER_ENABLED=false` (test stacks running alongside production); 03:15 daily — purges old audit logs. Ops jobs (uptime watchdog every 5 min, encrypted DB backup 22:30) run in the `easyloan-ops` container (`deploy/onprem/ops/ops-loop.sh`, reusing `scripts/`); an external watchdog + maintenance page run in the Cloudflare Worker `deploy/onprem/cloudflare/` — see HOSTING.md.

Committee / PDPA: Admin/Officer manage committee members (by memb_no + term) and what fields they may see; members answer a per-loan consent (`committee_consent`) when the `consent_required` toggle is on; `/committee/borrowers` marks each row `Consented` (`committee_service.go` — true when consent isn't required or the member said yes) so borrower details are withheld for non-consenting loans. `pdpa-settings` also stores the PDPA article title/content shown on the user site.

Member message kill switch: `MEMBER_MESSAGES_ENABLED=false` makes `LINEService.SendPushMessage`/`SendFlexMessage` and `SMSMKTProvider.SendSMS` log-and-return-nil instead of sending (`services/member_messages.go`) — used by the on-prem test stack; unset = send normally.

Shared utilities in `internal/pkg/`: `jwt/` (token generation/validation), `password/` (bcrypt hashing + refresh-token SHA256 hashing), `response/` (standard JSON response envelope + status helpers), `pagination/` (page/limit parsing, default 20/max 100 per page).

`phase3b/` contains one-off SQL migration/import scripts (savings account import, flommast share-value backfill) for a specific data-migration task — these are run manually against the DB, not part of the app's own migration path (`models.AutoMigrate`).
