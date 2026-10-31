# Spending Analyzer

A personal web app that imports bank and e-wallet statements (Blu CSV, Jago PDF, SeaBank PDF, Bank Saqu PDF, GoPay PDF) and shows true spending broken down by Category › Platform › Merchant, automatically canceling out internal self-transfers between own accounts.

## Features

- **True Spending Reconciliation**: Self-transfers between owned accounts cancel out automatically. Untracked transfers are kept isolated from real spending.
- **Statement Parsers**:
  - Blu (BCA Digital) CSV parser (Go)
  - Jago & SeaBank PDF parsers (Python 3.12 + pdfplumber + pydantic)
- **Mandatory Balance Check**: Enforces `previous_balance + amount == balance` on every statement line.
- **Enrichment & Categorization**: Configurable priority rules, merchant extraction, fee folding, and cashback handling.
- **Single Binary**: Embedded React frontend served directly from the Go web server.
- **Installable PWA**: Add to your phone's home screen; the app shell works offline, data always comes live from the API.
- **Self-hosted**: One Docker image (amd64/arm64) with continuous Litestream backups, served privately over Tailscale.

## Quickstart

### Prerequisites

- Go 1.23+
- Node.js 20+ & pnpm
- Python 3.12+ & uv
- task (go-task), air, sqlc, goose, oapi-codegen, Docker

### Running Locally

```bash
# Start server with live reload
air

# Run tests
go test -v ./...
```

See [docs/run-guide.md](docs/run-guide.md) for the full guide.

## Deploying

```bash
cp deploy/.env.example deploy/.env      # set OWNER_NAMES and optional Litestream bucket
docker compose -f deploy/compose.yaml up -d --build
tailscale serve --bg 8080               # https://<machine>.<tailnet>.ts.net, tailnet-only
```

The container binds to `127.0.0.1:8080`; Tailscale provides private HTTPS access (required for the PWA). With `LITESTREAM_BUCKET` set, the SQLite database is streamed to S3/B2 and restored automatically on a fresh volume. Details: [run guide §10](docs/run-guide.md#10-deploying-with-docker-litestream--tailscale).

