-- +goose Up
-- The merchant a bank debit was matched to in an e-wallet statement, so it can be shown
-- instead of the bank's own vague wording. Rewritten on every recompute.
CREATE TABLE transaction_hints (
    transaction_id INTEGER PRIMARY KEY REFERENCES transactions(id) ON DELETE CASCADE,
    merchant TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS transaction_hints;
