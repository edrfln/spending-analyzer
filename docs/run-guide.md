# Spending Analyzer — End-to-End Run Guide

A step-by-step guide to installing, configuring, running, testing, and operating the Spending Analyzer application.

---

## Table of Contents

1. [Prerequisites](#1-prerequisites)
2. [Project Architecture Overview](#2-project-architecture-overview)
3. [Initial Setup (First-Time Only)](#3-initial-setup-first-time-only)
4. [Running the Application](#4-running-the-application)
   - [Method 1: Single Embedded Binary (Recommended)](#method-1-single-embedded-binary-recommended)
   - [Method 2: Full Development Mode (Hot-Reload)](#method-2-full-development-mode-hot-reload)
5. [Using the Web Application](#5-using-the-web-application)
6. [Using the CLI (`bin/spend`)](#6-using-the-cli-binspend)
7. [Running Tests & Verifications](#7-running-tests--verifications)
8. [Configuration & Environment Variables](#8-configuration--environment-variables)
9. [Troubleshooting & Common Questions](#9-troubleshooting--common-questions)
10. [Deploying with Docker, Litestream & Tailscale](#10-deploying-with-docker-litestream--tailscale)

---

## 1. Prerequisites

Ensure the following tools are installed on your machine:

| Tool | Recommended Version | Purpose | Verification Command |
| :--- | :--- | :--- | :--- |
| **Go** | 1.23+ | Backend API, CLI, and embedded server | `go version` |
| **Node.js** | 20+ | Frontend React build toolchain | `node -v && npm -v` |
| **Python** | 3.12+ | PDF parsers (`pdfplumber`, `pydantic`) | `python3 --version` |
| **uv** | Latest | Fast Python virtual environment & package manager | `uv --version` |
| **task** *(optional)* | Latest | Task runner (`Taskfile.yml`) | `task --version` |

> [!NOTE]
> If you don't have `task` installed, all equivalent standard shell commands (`go`, `npm`, `uv`) are provided side-by-side in this guide.

---

## 2. Project Architecture Overview

```
spending-analyzer/
├── bin/                       # Compiled Go binaries (server, spend)
├── cmd/
│   ├── server/                # HTTP API & embedded Web SPA server entrypoint
│   └── spend/                 # Spending Analyzer CLI (import, recompute, accounts)
├── internal/
│   ├── store/                 # SQLite store with WAL mode & embedded Goose migrations
│   ├── ingest/                # Statement ingestion, file router, balance verification
│   ├── enrich/                # Categorization rules engine, self-transfer pairing
│   ├── report/                # Spending breakdown & Not-Counted calculation service
│   └── httpapi/
│       ├── router.go          # Chi router (routes, middleware, SPA fallback)
│       ├── server.go          # OpenAPI endpoint implementations
│       └── web/               # Embedded React static bundle (//go:embed all:dist)
├── frontend/                  # React + Vite + TypeScript + Tailwind CSS application
├── parsers/                   # Python PDF statement parsers (Jago, SeaBank) managed by uv
├── api/                       # OpenAPI 3 specification and Bruno API collections
├── data/                      # Local SQLite database (spending.db) and uploads directory
└── docs/                      # Development checklist, design prototype, and run guides
```

---

## 3. Initial Setup (First-Time Only)

### Step 3.1: Install Python Parser Dependencies
The statement ingestion pipeline delegates PDF parsing (Bank Jago and SeaBank) to Python scripts using `uv`:

```bash
# Navigate to parsers directory and sync dependencies
cd parsers
uv sync
cd ..
```

Verify that the parser CLI works:
```bash
uv run --directory parsers statement-parse --help
```

### Step 3.2: Install Frontend Dependencies
The frontend is built using React, Vite, TypeScript, and Tailwind CSS:

```bash
cd frontend
npm install
cd ..
```

### Step 3.3: Database Migrations
You do **not** need to manually run SQLite migrations! The backend automatically executes embedded migrations (`00001_initial_schema.sql`, `00002_seed_data.sql`, `00003_enrichment_rules.sql`) whenever `bin/server` or `bin/spend` starts up.

---

## 4. Running the Application

### Method 1: Single Embedded Binary (Recommended)

In production or standalone mode, the entire React frontend is embedded directly inside the Go server binary. A single binary serves both the REST API and the React SPA with zero external runtime dependencies.

#### 1. Build the frontend and Go binaries:
Using `task`:
```bash
task build
```

Or using standard commands:
```bash
# 1. Build the React frontend into the Go embed directory
npm --prefix frontend run build

# 2. Compile the server and spend CLI
mkdir -p bin
go build -o bin/server ./cmd/server
go build -o bin/spend ./cmd/spend
```

#### 2. Start the server:
```bash
./bin/server
```

You should see log output similar to:
```
time=... level=INFO msg="goose: successfully migrated database to version: 3"
time=... level=INFO msg="starting server" addr=127.0.0.1:8080 env=development db=data/spending.db
```

#### 3. Open your browser:
Navigate to:
👉 **`http://localhost:8080`**

---

### Method 2: Full Development Mode (Hot-Reload)

When actively modifying frontend components or backend Go routes, you can run with instant hot reloading:

#### Terminal 1 — Backend with live reload (`air`):
```bash
# Runs Go server with air watcher on http://localhost:8080
task dev
# (or simply: air)
```

#### Terminal 2 — Frontend with Vite Fast Refresh:
```bash
cd frontend
npm run dev
```

Open **`http://localhost:5173`**. Vite automatically proxies all `/api/*` and `/healthz` requests to the Go backend on port 8080.

---

## 5. Using the Web Application

The application is structured around four primary tabs, accessible via the bottom navigation bar on mobile or the left rail on desktop ($\ge 760\text{px}$):

### 1. Breakdown Tab (`/`)
- **Period Filter**: Click the period pill in the header to switch between periods (e.g. *This month*, *Last 3 months*, *This year*), or pick any single month from the month grid at the top of the sheet (step between years with the arrows; future months are disabled).
- **Spending Hierarchy**: Drill down from `Category › Platform › Merchant` by clicking on list rows or segments of the proportional colored strip.
- **Back Navigation**: Click the `‹ Back` button in the drill bar or use your browser's back button.
- **Delta Comparison**: Toggle "Compare with previous period" to inspect spending changes (+/- percentage and amounts) per category.
- **Not Counted as Spending**: Tap the dashed bottom card to open the bottom sheet summarizing self-transfers between your own accounts (e.g. Blu $\to$ SeaBank, Jago, bluSaving, Saqu) that were excluded from your spending totals.

### 2. Transactions Tab (`/transactions`)
- **Real-Time Search**: Filter transactions by merchant, platform, counterparty, or raw statement text.
- **Period Filter**: The pill in the header opens the same month grid as Breakdown, so any single month can be chosen, plus the presets (*This month*, *Last 3 months*, *This year*, *All time*).
- **Type Filter Chips**: Quick-filter by `Spending`, `All`, `Between my accounts`, `Money in`, or `One-offs`.
- **Date Headers**: Transactions are grouped chronologically with day-level spending subtotals.
- **Edit & Categorize**: Tap any transaction to open the details drawer:
  - Change category with visual color dots.
  - Check *"Use this for matching transactions"* to save a categorization rule and update all past matching transactions.
  - Flip an outgoing payment between *"Count as spending"* and set aside. Top-ups to wallets without e-statements (OVO, DANA) are set aside by default; turn on *Count as spending* and pick a category to count them, with *"Use this for matching transactions"* to apply it to every top-up that mentions the same wallet.
  - Mark transaction as *"One-off"* (e.g. flights) to isolate irregular large payments from recurring breakdown totals.

### 3. Imports Tab (`/imports`)
- **Add Statements**: Click "Add statements" and pick one file or many (up to 100). Several files import one at a time with a result per file; locked PDFs share one password prompt:
  - Blu BCA Digital: CSV export
  - Bank Jago: Monthly history PDF
  - SeaBank: Monthly statement PDF
  - Bank Saqu: e-statement PDF (password-protected files ask for the password)
  - GoPay: "Transaction History" PDF. It has no balances, so it is checked against the statement's income and spending totals instead. Payments are imported when GoPay's own money paid them: "Tabungan by Jago" (the GoPay balance), "Simpanan" and GoPay Later. Payments with method "Jago" (Bank Jago) are already in Jago's statement, so they are not imported again; they are counted as "not imported" and their merchant names are kept to categorise the matching Jago debit (same amount, within a day). Import order does not matter: matching runs after every import. Coin rewards are skipped.
  - Files larger than 20 MB are rejected
- **Integrity Enforcement**: Every imported statement line is validated against `previous_balance + amount == balance`. If tampered or truncated, it is rejected before database insertion.
- **Tracked Accounts Overview**: Shows which accounts are tracked, untracked, and their latest imported transaction dates.
- **Import History**: One accordion per account shows its latest five statements by period. "View all" (or "Open full history table") opens a table of every statement with an account filter, a sortable statement-period column and "Show more" paging.
- **Delete Statement**: Click the trash icon next to any import row to remove that statement and all its imported transactions.
- **Clear All Imported Data**: Tap the "Clear all imported data" button at the bottom of the page to delete all imported statements and transactions in one click while preserving account configurations and custom categorization rules.

### 4. Rules Tab (`/rules`)
- View active priority-ordered text matching rules.
- Click `+` to define new rules that automatically assign categories to raw description patterns.

---

## 6. Using the CLI (`bin/spend`)

The `spend` CLI provides command-line control for headless servers, automation scripts, or terminal workflows:

### Check Account Status
```bash
./bin/spend accounts
```

Sample output:
```
ID   PROVIDER     NAME                     KIND     IS_OWN  TRACKED LAST_IMPORTED_AT     IMPORTED_UPTO
----------------------------------------------------------------------------------------------------
1    blu          Blu (BCA Digital)        bank     true    true    2026-10-29 08:38:09  2026-09-30T23:59:59+07:00
2    jago         Jago · Kantong Utama     bank     true    true    -                    -           
3    seabank      SeaBank                  bank     true    true    -                    -           
4    gopay        GoPay                    ewallet  true    true    -                    -           
5    saqu         Saqu                     bank     true    false   -                    -           
6    bca          BCA                      bank     true    false   -                    -           
```

### Ingest Statements via CLI
```bash
# Ingest Blu CSV
./bin/spend import --file testdata/blu_sept_2026.csv

# Ingest Bank Jago PDF
./bin/spend import --file parsers/tests/golden/jago_sample.pdf

# Ingest SeaBank PDF
./bin/spend import --file parsers/tests/golden/seabank_sample.pdf
```

### Delete Imported Data via CLI
```bash
# Delete a specific import batch by ID (removes statement and all associated transactions)
./bin/spend delete --import 1

# Delete all imported statements and transactions (clears all transaction history)
./bin/spend delete --all
```

### Recompute Enrichment & Self-Transfers
To apply new categorization rules or re-evaluate cross-account self-transfer matching:
```bash
./bin/spend recompute
```

---

## 7. Running Tests & Verifications

To verify that all components are working as expected:

### 1. Run All Tests
Using `task`:
```bash
task test
```

Or run individual suites:
```bash
# Run backend Go unit and integration tests
go test -v ./...

# Run Python statement parser test suite
uv run --directory parsers pytest tests
```

### 2. Run Static Analysis & Linter
```bash
# Go vet
go vet ./...

# Frontend TypeScript check
npm --prefix frontend run build
```

---

## 8. Configuration & Environment Variables

The server and CLI can be configured via environment variables or a `.env` file (see `.env.example`):

| Variable | Default Value | Description |
| :--- | :--- | :--- |
| `HOST` | `127.0.0.1` | Bind address. The API has no authentication, so keep it on loopback unless behind a trusted proxy |
| `PORT` | `8080` | Port for the HTTP API and embedded Web UI |
| `DB_PATH` | `data/spending.db` | Path to the SQLite database file. Uploaded statements are stored in an `uploads/` folder next to it |
| `ENV` | `development` | Environment mode (`development` or `production`) |
| `OWNER_NAMES` | `JOHN DOE` | Comma-separated account-holder names used to detect transfers between your own accounts |

The Docker image additionally reads the `LITESTREAM_*` variables described in [section 10](#10-deploying-with-docker-litestream--tailscale).

---

## 9. Troubleshooting & Common Questions

### Q: Port 8080 is already in use
**Solution**: Start the server on a different port:
```bash
PORT=9090 ./bin/server
```
Then visit `http://localhost:9090`.

### Q: Statement upload fails with "balance check failed"
**Explanation**: Spending Analyzer requires strict mathematical balance validation (`previous_balance + amount == balance`). If a PDF is corrupted, has pages missing, or rows were altered, the statement is rejected to prevent inaccurate financial records.
**Solution**: Ensure you upload the complete, unaltered original monthly statement downloaded directly from your banking app.

### Q: How do I test with clean sample data?
You can use the committed test statements located in the repository:
- `testdata/blu_sept_2026.csv`
- `parsers/tests/golden/jago_sample.pdf`
- `parsers/tests/golden/seabank_sample.pdf`

To start fresh with a clean database:
```bash
rm -f data/spending.db data/spending.db-wal data/spending.db-shm
./bin/server
```
The server will recreate `spending.db`, run migrations, and seed default accounts and categories automatically.

---

## 10. Deploying with Docker, Litestream & Tailscale

The production setup is a single container that runs the Go server, the Python PDF parsers and [Litestream](https://litestream.io) (continuous SQLite backup). It listens on `127.0.0.1` only and is reached from your phone and laptop through [Tailscale](https://tailscale.com), which also provides the HTTPS the PWA needs.

| File | Purpose |
| :--- | :--- |
| `deploy/Dockerfile` | Multi-stage build: Node builds the SPA, Go cross-compiles `server` + `spend`, runtime is Python 3.12 slim with uv |
| `deploy/compose.yaml` | One `app` service, `restart: unless-stopped`, named `spending-data` volume mounted at `/data` |
| `deploy/litestream.yml` | Replication config, filled from `LITESTREAM_*` environment variables |
| `deploy/entrypoint.sh` | Restores the database from the replica on a fresh volume, then runs `litestream replicate -exec server` |
| `deploy/.env.example` | Template for `deploy/.env` (git-ignored) |

### 10.1 Configure

```bash
cp deploy/.env.example deploy/.env
```

Set `OWNER_NAMES`, and for backups the bucket settings:

| Variable | Description |
| :--- | :--- |
| `LITESTREAM_BUCKET` | Bucket name. Leave empty to run without backups |
| `LITESTREAM_PATH` | Key prefix inside the bucket (default `spending.db`) |
| `LITESTREAM_ENDPOINT` | Empty for AWS S3; e.g. `https://s3.us-west-004.backblazeb2.com` for Backblaze B2 |
| `LITESTREAM_REGION` | Bucket region, e.g. `us-west-004` for B2 |
| `LITESTREAM_FORCE_PATH_STYLE` | `true` for MinIO and other path-style S3 servers |
| `LITESTREAM_ACCESS_KEY_ID` / `LITESTREAM_SECRET_ACCESS_KEY` | Credentials scoped to that bucket |

### 10.2 Build and run

```bash
docker compose -f deploy/compose.yaml up -d --build
```

```bash
docker compose -f deploy/compose.yaml logs -f app
```

The CLI is available inside the container:

```bash
docker compose -f deploy/compose.yaml exec app spend accounts
```

Multi-arch images (`linux/amd64`, `linux/arm64`, e.g. for a Raspberry Pi or ARM VPS) need a registry to push to, since the local image store can't hold a manifest list:

```bash
docker buildx build --platform linux/amd64,linux/arm64 -f deploy/Dockerfile -t <registry>/spending-analyzer:latest --push .
```

### 10.3 Expose over Tailscale

On the host running the container (with Tailscale installed and logged in):

```bash
tailscale serve --bg 8080
```

The app is then available at `https://<machine-name>.<tailnet>.ts.net` to devices on your tailnet only. Open it on your phone and use **Add to Home Screen** to install it as a PWA. The service worker caches only the app shell (HTML, JS, CSS, icons), never `/api`, so numbers are always live.

To stop serving: `tailscale serve reset`.

### 10.4 Backups and restore

With `LITESTREAM_BUCKET` set, Litestream streams WAL changes every 10 s, takes a daily snapshot and keeps 7 days of history.

**Automatic restore**: when the container starts with an empty `/data` volume (new host, deleted volume), the entrypoint runs `litestream restore -if-db-not-exists -if-replica-exists` before starting the server, so moving hosts is just `compose up` with the same `.env`.

**Manual restore** to a local file (e.g. to inspect a backup):

```bash
docker compose -f deploy/compose.yaml run --rm --entrypoint litestream app restore -o /data/restored.db /data/spending.db
```

Uploaded statement files in `/data/uploads` are not replicated; the database holds all parsed transactions.

