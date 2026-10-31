-- +goose Up
-- What bank-funded GoPay payments were for. The bank's statement shows the money leaving
-- without the merchant, so these rows are matched to it (same amount, close in time) to
-- categorise it.
CREATE TABLE payment_hints (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    import_id INTEGER NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    posted_at TEXT NOT NULL,
    amount_minor INTEGER NOT NULL,
    merchant TEXT NOT NULL,
    ref TEXT NOT NULL DEFAULT '',
    UNIQUE (import_id, posted_at, amount_minor, merchant, ref)
);

CREATE INDEX idx_payment_hints_amount ON payment_hints(amount_minor);

-- +goose Down
DROP INDEX IF EXISTS idx_payment_hints_amount;
DROP TABLE IF EXISTS payment_hints;
