# Spending Analyzer

A personal web app that imports bank and e-wallet statements (Blu CSV, Jago PDF, SeaBank PDF, GoPay) and shows true spending broken down by Category › Platform › Merchant, automatically canceling out internal self-transfers between own accounts.

---

## Key Features

- **True Spending Reconciliation**: Self-transfers between owned accounts cancel out automatically. Untracked transfers are kept isolated from real spending.
- **Statement Parsers**:
  - Blu (BCA Digital) CSV parser (Go)
  - Jago & SeaBank PDF parsers (Python 3.12 + pdfplumber + pydantic)
- **Mandatory Balance Check**: Enforces `previous_balance + amount == balance` on every statement line.
- **Enrichment & Categorization**: Configurable priority rules, merchant extraction, fee folding, and cashback handling.
- **Single Binary**: Embedded React frontend served directly from the Go web server.

---

## Detailed Documentation

- 📖 **[Step-by-Step Run Guide](docs/run-guide.md)**: Complete guide covering installation, running methods, web UI walkthrough, CLI usage, and troubleshooting.
- 📋 **[Development Checklist](docs/development-checklist.md)**: Phased development plan, verification criteria, and milestone tracking.
- 🎨 **[Spending Prototype](docs/spending-prototype.html)**: Interactive standalone HTML/CSS prototype and design specification.

---

## Quickstart

### 1. Prerequisites
- **Go 1.23+**
- **Node.js 20+**
- **Python 3.12+** & **uv**
- *(Optional)* **task** (`Taskfile.yml`)

### 2. Initial Setup
```bash
# Setup Python PDF parsers
cd parsers && uv sync && cd ..

# Setup React frontend
cd frontend && npm install && cd ..
```

### 3. Build & Run (Single Binary)
```bash
# Build embedded React frontend and Go server binary
task build
# (or: npm --prefix frontend run build && go build -o bin/server ./cmd/server)

# Start server
./bin/server
```

Open **[http://localhost:8080](http://localhost:8080)** in your browser.

### 4. Running Tests
```bash
# Backend Go tests
go test -v ./...

# Python PDF parser tests
uv run --directory parsers pytest tests
```
