-- +goose Up
-- Records every transaction a statement contained, including rows skipped as
-- duplicates of an earlier import, so deleting one of two overlapping imports
-- keeps the rows the other still covers.
CREATE TABLE import_transactions (
    import_id INTEGER NOT NULL REFERENCES imports(id) ON DELETE CASCADE,
    transaction_id INTEGER NOT NULL REFERENCES transactions(id) ON DELETE CASCADE,
    PRIMARY KEY (import_id, transaction_id)
);

CREATE INDEX idx_import_transactions_transaction ON import_transactions(transaction_id);

INSERT INTO import_transactions (import_id, transaction_id)
SELECT import_id, id FROM transactions;

-- +goose Down
DROP INDEX IF EXISTS idx_import_transactions_transaction;
DROP TABLE IF EXISTS import_transactions;
