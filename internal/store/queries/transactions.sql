-- name: InsertTransaction :execrows
INSERT INTO transactions (
    account_id, import_id, posted_at, amount_minor, balance_minor,
    raw_description, txn_type, counterparty_name, counterparty_bank,
    counterparty_account, ref, row_hash
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?
)
ON CONFLICT (row_hash) DO NOTHING;

-- name: GetTransactionByID :one
SELECT * FROM transactions
WHERE id = ? LIMIT 1;

-- name: GetTransactionByRowHash :one
SELECT * FROM transactions
WHERE row_hash = ? LIMIT 1;

-- name: ListTransactionsByAccount :many
SELECT * FROM transactions
WHERE account_id = ?
ORDER BY posted_at DESC, id DESC;

-- name: ListTransactionsByImport :many
SELECT * FROM transactions
WHERE import_id = ?
ORDER BY posted_at ASC, id ASC;

-- name: DeleteTransaction :exec
DELETE FROM transactions
WHERE id = ?;
