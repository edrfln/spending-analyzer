-- +goose Up
CREATE TABLE accounts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    provider TEXT NOT NULL,
    account_no TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    is_own INTEGER NOT NULL DEFAULT 1,
    tracked INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE imports (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    file_hash TEXT NOT NULL UNIQUE,
    period_start TEXT,
    period_end TEXT,
    opening_balance INTEGER NOT NULL DEFAULT 0,
    closing_balance INTEGER NOT NULL DEFAULT 0,
    imported_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE transactions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    import_id INTEGER NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    posted_at TEXT NOT NULL,
    amount_minor INTEGER NOT NULL,
    balance_minor INTEGER NOT NULL,
    raw_description TEXT NOT NULL,
    txn_type TEXT NOT NULL,
    counterparty_name TEXT NOT NULL DEFAULT '',
    counterparty_bank TEXT NOT NULL DEFAULT '',
    counterparty_account TEXT NOT NULL DEFAULT '',
    ref TEXT NOT NULL DEFAULT '',
    row_hash TEXT NOT NULL UNIQUE
);

CREATE TABLE categories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    color TEXT NOT NULL,
    parent_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
    excluded_from_spending INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE platforms (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE merchants (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    default_category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
    default_platform_id INTEGER REFERENCES platforms(id) ON DELETE SET NULL
);

CREATE TABLE category_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    priority INTEGER NOT NULL DEFAULT 100,
    match_field TEXT NOT NULL,
    pattern TEXT NOT NULL,
    category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
    platform_id INTEGER REFERENCES platforms(id) ON DELETE SET NULL,
    merchant_id INTEGER REFERENCES merchants(id) ON DELETE SET NULL,
    kind_override TEXT
);

CREATE TABLE enrichments (
    transaction_id INTEGER PRIMARY KEY REFERENCES transactions(id) ON DELETE CASCADE,
    kind TEXT NOT NULL DEFAULT '',
    category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
    platform_id INTEGER REFERENCES platforms(id) ON DELETE SET NULL,
    merchant_id INTEGER REFERENCES merchants(id) ON DELETE SET NULL,
    parent_transaction_id INTEGER REFERENCES transactions(id) ON DELETE SET NULL,
    transfer_pair_id TEXT,
    rule_id INTEGER REFERENCES category_rules(id) ON DELETE SET NULL,
    is_one_off INTEGER NOT NULL DEFAULT 0,
    is_manual INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_transactions_account_posted ON transactions(account_id, posted_at);
CREATE INDEX idx_transactions_import_id ON transactions(import_id);
CREATE INDEX idx_enrichments_category ON enrichments(category_id);
CREATE INDEX idx_enrichments_platform ON enrichments(platform_id);
CREATE INDEX idx_enrichments_merchant ON enrichments(merchant_id);
CREATE INDEX idx_category_rules_priority ON category_rules(priority ASC);

-- +goose Down
DROP INDEX IF EXISTS idx_category_rules_priority;
DROP INDEX IF EXISTS idx_enrichments_merchant;
DROP INDEX IF EXISTS idx_enrichments_platform;
DROP INDEX IF EXISTS idx_enrichments_category;
DROP INDEX IF EXISTS idx_transactions_import_id;
DROP INDEX IF EXISTS idx_transactions_account_posted;
DROP TABLE IF EXISTS enrichments;
DROP TABLE IF EXISTS category_rules;
DROP TABLE IF EXISTS merchants;
DROP TABLE IF EXISTS platforms;
DROP TABLE IF EXISTS categories;
DROP TABLE IF EXISTS transactions;
DROP TABLE IF EXISTS imports;
DROP TABLE IF EXISTS accounts;
