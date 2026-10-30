# Spending Analyzer — Development Checklist

A phase-by-phase tracking and verification checklist for building the **Spending Analyzer** web application.

---

## Progress Overview

| Phase | Description | Status | Branch | Commit |
| :--- | :--- | :---: | :--- | :--- |
| **Phase 0** | Tools Check & Environment Verification | Completed | `phase-1-skeleton` | [`2fb70e4`](../cmd/server/main.go) |
| **Phase 1** | Project Skeleton, Config & Healthz | Completed | `phase-1-skeleton` | [`2fb70e4`](../cmd/server/main.go) |
| **Phase 2** | Statement Parsers (Blu CSV, Jago/SeaBank PDF, Balance Checks) | Completed | `phase-2-parsers` | [`f6dde74`](../internal/ingest/blu/parser.go) |
| **Phase 3** | Database, Embedded Migrations, Seed & sqlc | Completed | `phase-3-database` | `d2b1e86` |
| **Phase 4** | Import Pipeline & OpenAPI Ingestion Endpoints | Completed | `phase-4-imports` | [`6bdcd62`](../cmd/spend/main.go) |
| **Phase 5** | Enrichment Pipeline, Self-Transfer Matching & Rules | Completed | `phase-5-enrichment` | [`9be6f13`](..) |
| **Phase 6** | Reporting Engine (Breakdown, Drill-down, Compare, Not-Counted) | Completed | `phase-6-reports` | `78a9509` |
| **Phase 7** | Frontend Implementation (React SPA matching Prototype & Embedding) | Completed | `phase-7-frontend` | `a3db86d` |
| **Phase 8** | Phone, PWA, Ops & Deployment (Docker, Litestream, Tailscale) | Completed | `phase-8-ops` | `b1b9835` |

---

## Detailed Phase Checklists

### Phase 0: Tools Check
- [x] Verify Go (1.23+)
- [x] Verify Node.js (20+) & package managers (pnpm / corepack)
- [x] Verify Python (3.12+) & uv
- [x] Verify Air (live reload)
- [x] Verify Docker
- [x] Document installation commands for optional CLI helpers (`task`, `sqlc`, `goose`, `oapi-codegen`)

---

### Phase 1: Project Skeleton
- [x] Initialize Go module (`github.com/edrfln/spending-analyzer`)
- [x] Configure `.gitignore` (`data/`, `*.db*`, `*/private/`, web build output, `node_modules`, `.env`)
- [x] Configure environment variables and config loader (`internal/config/config.go`)
- [x] Implement Chi HTTP server with `/healthz` endpoint (`cmd/server/main.go`, `internal/httpapi/router.go`)
- [x] Create project `Taskfile.yml` for dev, gen, test, lint, parse, build, docker
- [x] Add HTML UI prototype in `docs/spending-prototype.html`
- [x] **Verification**: `/healthz` returns `{"status":"ok"}`; `git status` clean

---

### Phase 2: Statement Parsers
- [x] Define JSON schema for parsed statements (`schema/statement.schema.json`)
- [x] Python parser package (`statement-parsers`) with `uv`:
  - [x] Common helpers: amounts, months (Indonesian locale), rows, balance checker
  - [x] Jago PDF parser (`parsers/src/statement_parsers/jago.py`)
  - [x] SeaBank PDF parser (`parsers/src/statement_parsers/seabank.py`)
  - [x] CLI entry point: `statement-parse --bank {auto,jago,seabank,gopay} FILE`
  - [x] Redaction utility and golden sample generator
- [x] Go Blu CSV parser (`internal/ingest/blu/parser.go`):
  - [x] Skip 4 metadata rows, parse CSV lines, extract type, remarks, counterparty, ref
  - [x] Enforce mandatory balance check: `previous_balance + amount == balance`
  - [x] Match footer totals (Saldo Awal, Total Pemasukan, Total Pengeluaran, Saldo Akhir)
- [x] Go subprocess wrapper for PDF parsers (`internal/ingest/pdfparser/parser.go`)
- [x] **Verification**:
  - [x] Jago & SeaBank golden PDFs pass balance check with exit code 0
  - [x] Blu Sept 2026 test parses exactly 82 rows and matches footer totals
  - [x] Tampering row amount triggers `BalanceCheckError` / `BalanceMismatchError` reporting exact row
  - [x] Pytest suite passes (15 tests); Go parser unit tests pass

---

### Phase 3: Database & Store
- [x] Create branch `phase-3-database`
- [x] Database Schema & Migrations (`internal/store/migrations/`):
  - [x] `accounts` (id, provider, account_no, name, kind, is_own, tracked)
  - [x] `imports` (id, account_id, file_hash UNIQUE, period_start, period_end, opening_balance, closing_balance, imported_at)
  - [x] `transactions` (id, account_id, import_id, posted_at, amount_minor, balance_minor, raw_description, txn_type, counterparty_name, counterparty_bank, counterparty_account, ref, row_hash UNIQUE)
  - [x] `enrichments` (transaction_id, kind, category_id, platform_id, merchant_id, parent_transaction_id, transfer_pair_id, rule_id, is_one_off, is_manual)
  - [x] `categories` (id, name, color, parent_id, excluded_from_spending)
  - [x] `platforms` (id, name)
  - [x] `merchants` (id, name, default_category_id, default_platform_id)
  - [x] `category_rules` (id, priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override)
- [x] Seed Data Migration:
  - [x] Accounts: Blu, Jago, SeaBank, GoPay (tracked); Saqu, BCA (untracked)
  - [x] Categories with Rupiah note palette: Food, Groceries, Shopping, Transport & travel, Bills & utilities, Entertainment, Pets, Transfers to people, PayLater, plus excluded Savings and Uncategorized
  - [x] Starter category rules
- [x] SQLite Store Setup (`internal/store/store.go`):
  - [x] `modernc.org/sqlite` driver (pure Go / no CGO)
  - [x] WAL mode (`PRAGMA journal_mode=WAL`), busy timeout, `PRAGMA foreign_keys=ON`
  - [x] Enforce single-writer concurrency (`db.SetMaxOpenConns(1)`)
  - [x] Embedded migration runner via `goose` and `//go:embed migrations/*.sql`
- [x] Query definitions (`internal/store/queries/`) & `sqlc.yaml`:
  - [x] Account queries
  - [x] Import queries (with file hash conflict detection)
  - [x] Transaction insertion with `ON CONFLICT (row_hash) DO NOTHING`
  - [x] Rule and category queries
  - [x] Run `sqlc generate` into `internal/store/sqlc/`
- [x] **Verification**:
  - [x] Fresh database auto-creates tables and seeds on startup
  - [x] Inserting a duplicate transaction with same `row_hash` is a clean no-op
  - [x] Unit & integration tests pass

---

### Phase 4: Import Pipeline & API
- [x] Write OpenAPI specification (`api/openapi.yaml`):
  - [x] `POST /api/imports` (multipart file upload)
  - [x] `GET /api/imports` (import history)
  - [x] `GET /api/accounts` (accounts with tracked flag and last imported date)
  - [x] `GET /api/transactions` (paginated, filtered)
  - [x] `PATCH /api/transactions/{id}`
  - [x] `GET/POST /api/rules`
  - [x] `GET /api/categories`
  - [x] `GET /api/breakdown`
  - [x] `GET /api/not-counted`
- [x] Run `oapi-codegen` to generate Go chi-server and models
- [x] Importer service (`internal/ingest/`):
  - [x] Auto-detect file format (Blu CSV vs. Jago PDF vs. SeaBank PDF)
  - [x] Compute SHA-256 file hash and check if already imported
  - [x] Persist file to `data/uploads/<hash>`
  - [x] Parse and validate balance check
  - [x] Compute `row_hash = sha256(account_id | posted_at | amount_minor | balance_minor | ref or description)`
  - [x] Batch insert transactions with count of added vs. skipped rows
- [x] CLI subcommand: `spend import <file>` (`cmd/spend/main.go`)
- [x] Bruno API collection (`api/bruno/`) for manual & regression testing
- [x] **Verification**:
  - [x] Re-importing the same statement file returns 0 added rows
  - [x] Tampered file returns HTTP 422 with row details and stores nothing in DB

---

### Phase 5: Enrichment Pipeline & Self-Transfer Matching
- [x] Implement Enrichment Pipeline (`internal/enrich/`):
  - [x] **Self-transfer detection**: Counterparty name $\in$ `OWNER_NAMES` or counterparty account $\in$ own accounts $\to$ `untracked_transfer`
  - [x] **Transfer pair matching**: Outgoing self-transfer on tracked account $\leftrightarrow$ incoming row on target account (same amount, 0–2 days apart) $\to$ both marked `internal_transfer` with shared `transfer_pair_id`
  - [x] **Savings classification**: bluSaving autodebit/withdrawals $\to$ `internal_transfer` (category Savings)
  - [x] **Fee folding**: "Biaya" with matching ref $\to$ `fee`, linking `parent_transaction_id`
  - [x] **Cashback, Interest, Tax**: Flagged to dedicated kinds (excluded from spending)
  - [x] **Debt payments**: SpayLater, Indodana $\to$ `spend` (category PayLater)
  - [x] **Sign resolution**: Remaining negative $\to$ `spend`; positive $\to$ `income`
  - [x] **Rule-based Categorization**: Priority-ordered matching; GO-FOOD merchant extraction; fallback to Uncategorized
- [x] Endpoints for manual overrides:
  - [x] `PATCH /api/transactions/{id}` (updates category, platform, merchant, one-off, `is_manual=true`, optional `save_rule`)
  - [x] `POST /api/rules` (adds rule and triggers recompute of non-manual transactions)
  - [x] CLI subcommand: `spend recompute`
- [x] **Verification**:
  - [x] Blu + SeaBank Sept transfers on 1 Sep pair up automatically
  - [x] Blu Sept real spending is $\approx$ Rp7.2M (instead of raw Rp14.9M)
  - [x] Uncategorized rate $< 5\%$ with seed rules (0% achieved)
  - [x] Table-driven tests for transfer matching pass (`match_test.go`)

---

### Phase 6: Reporting Engine
- [x] Aggregation Service (`internal/report/`):
  - [x] `GET /api/breakdown`:
    - [x] Dynamic grouping levels (`category`, `platform`, `merchant`)
    - [x] Drill-down path filtering (`cat:Food`, `cat:Food,plat:GoFood`)
    - [x] Date range filtering with half-open intervals
    - [x] Fold associated fees into parent transaction amounts
    - [x] Toggle to include/exclude one-offs
    - [x] Period comparison calculation (delta amount and percentage)
  - [x] `GET /api/not-counted`:
    - [x] Aggregates internal transfers, untracked transfers, and excluded one-offs
- [x] **Verification**:
  - [x] Shares sum to $100\% \pm 0.1\%$
  - [x] Drill totals equal the parent row total exactly
  - [x] Query response time $< 50\text{ ms}$ for 3 months of data

---

### Phase 7: Frontend Application
- [x] Scaffold Vite + React + TypeScript in `frontend/`:
  - [x] Tailwind CSS + drawer bottom sheets (Vaul/CSS touch gesture sheets)
  - [x] TanStack Query state & reactive API integration
  - [x] Browser history navigation state sync (`pushState`/`popstate`)
  - [x] `openapi-fetch` & `openapi-typescript` client generated from `api/openapi.yaml`
- [x] Build UI views strictly following `docs/spending-prototype.html`:
  - [x] **Breakdown view**: Hero answer sentence, total spent, proportional colored strip, ranked group list with deltas, drill-down navigation, Not Counted summary trigger
  - [x] **Transactions view**: Real-time search, category/kind filter chips, sticky date headers with day totals, transaction item drawer with category selector & rule creator
  - [x] **Imports view**: File upload dropzone, tracked/untracked accounts overview, past import status history with error callouts
  - [x] **Rules view**: Ordered priority rule list with add rule modal
- [x] Mobile & Responsive:
  - [x] Mobile bottom navigation bar + desktop left-rail navigation ($\ge 760\text{px}$)
  - [x] Touch gestures (swipe-to-dismiss bottom sheets)
  - [x] Minimum 44px tap targets
- [x] Embed SPA into Go binary via `internal/httpapi/web/` and `//go:embed`
- [x] **Verification**:
  - [x] Single Go binary serves both API and React frontend (`GET /`, `GET /breakdown`, `GET /assets/*`, `GET /healthz`, `GET /api/*`)
  - [x] Verified responsive layouts and touch interactions matching prototype

---

### Phase 8: Operations, PWA & Packaging
- [x] PWA setup:
  - [x] Web app manifest (`frontend/public/manifest.webmanifest`), theme colors (`#EDF0EA`), any + maskable icons, apple-touch-icon
  - [x] Service worker (`frontend/public/sw.js`) caching app shell only (never `/api` or `/healthz`); network-first navigations with offline fallback
  - [x] Go SPA handler serves `.webmanifest` as `application/manifest+json` and `index.html`/`sw.js`/manifest with `Cache-Control: no-cache`
- [x] Docker multi-stage build (`deploy/Dockerfile`):
  - [x] Stage 1: Node.js (builds React frontend)
  - [x] Stage 2: Go builder (cross-compiles `server` + `spend` with embedded frontend, `CGO_ENABLED=0`)
  - [x] Runtime: Python 3.12 slim with uv + compiled Go binaries, non-root user, healthcheck
  - [x] Multi-arch support (`linux/amd64`, `linux/arm64`)
- [x] Compose & Database backup:
  - [x] `deploy/compose.yaml` with restart policy, loopback-only port, named data volume
  - [x] Litestream replication configuration (`deploy/litestream.yml`) for WAL streaming to S3/B2, embedded in the image via `deploy/entrypoint.sh` (auto-restore on empty volume, `replicate -exec server`)
- [x] Documentation:
  - [x] README + run guide §10 for Docker, Litestream and Tailscale (`tailscale serve --bg 8080`)
- [x] **Verification**:
  - [x] Docker image builds and runs cleanly for amd64 and arm64 (healthcheck healthy, PDF + CSV imports via API)
  - [x] `litestream restore` successfully restores database from backup (S3-compatible server, volume deleted, 86/86 transactions restored)
  - [x] Service worker activates, caches shell + hashed assets, never caches `/api`, app renders offline (headless Chromium)

---

### Continuous Integration
- [x] GitHub Actions workflow (`.github/workflows/ci.yml`) on pushes to `main` and all PRs:
  - [x] Go: `go vet` + `go test ./...` (with uv/Python 3.12 for parser subprocess tests)
  - [x] Python parsers: `pytest`
  - [x] Frontend: `npm ci`, typecheck + build, fails if committed `internal/httpapi/web/dist` is stale
  - [x] Docker: multi-arch build (`linux/amd64`, `linux/arm64`) of `deploy/Dockerfile`, no push
- [ ] **Verification**: first workflow run green on GitHub

---

### Summary Dashboard
- [x] `GET /api/summary?month=YYYY-MM&months=N` (`internal/report/summary.go`):
  - [x] Defaults to the latest month with transactions (not today's month)
  - [x] Spend and spend count reuse `GetBreakdown` so they always equal the Breakdown total
  - [x] Income (kind `income`), net (income − spend) and saved (net flow into bluSaving)
  - [x] N-month trend ending at the selected month, plus top 5 categories and merchants
- [x] Summary tab is the first tab and landing page (`frontend/src/features/summary/SummaryView.tsx`):
  - [x] Month switcher bounded by the first/latest imported month; hero sentence vs previous month
  - [x] Spent / Income / Net / Saved tiles with change vs previous month
  - [x] Spending vs income bar chart (palette validated: CVD ΔE 24.7, ≥ 3:1 contrast), hover tooltip, tap a month to open it, table view
  - [x] Top merchants open Transactions filtered to that merchant; Back returns to Summary
- [x] **Verification**:
  - [x] Table-driven Go tests (`summary_test.go`): Breakdown parity, trend windows, invalid params, empty database
  - [x] Sep 2026 on live data matches Breakdown exactly (Rp6.989.813, 44 transactions)

---

## Core Rules & Invariants
1. **Privacy & Security**: Never commit real statement files or SQLite databases to git. Redact names and account numbers in committed test data.
2. **Code Generation**: Never hand-edit `internal/store/sqlc/`, `internal/httpapi/gen/`, or frontend types; update schemas and run `task gen`.
3. **Monetary Values**: All money stored and passed as **INTEGER minor units** (e.g., `Rp10.000` $\to$ `1000000`).
4. **Mandatory Balance Check**: Ingested statements must satisfy `previous_balance + amount == balance` for every single line.
5. **Phase Gate**: Execute one phase at a time; run automated verification and wait for user approval before moving to the next.

