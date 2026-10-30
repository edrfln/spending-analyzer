# Spending Analyzer

A personal web app that imports bank and e-wallet statements (Blu CSV, Jago PDF, SeaBank PDF; GoPay is planned) and shows true spending broken down by Category › Platform › Merchant, automatically canceling out internal self-transfers between own accounts.

## Features

- **True Spending Reconciliation**: Self-transfers between owned accounts cancel out automatically. Untracked transfers are kept isolated from real spending.
- **Statement Parsers**:
  - Blu (BCA Digital) CSV parser (Go)
  - Jago & SeaBank PDF parsers (Python 3.12 + pdfplumber + pydantic)
- **Mandatory Balance Check**: Enforces `previous_balance + amount == balance` on every statement line.
- **Enrichment & Categorization**: Configurable priority rules, merchant extraction, fee folding, and cashback handling.
- **Single Binary**: Embedded React frontend served directly from the Go web server.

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
