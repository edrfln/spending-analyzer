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

-- name: CountTransactionsByImport :one
SELECT COUNT(*) FROM transactions
WHERE import_id = ?;

-- name: CountAllTransactions :one
SELECT COUNT(*) FROM transactions;

-- name: ListAllTransactions :many
SELECT * FROM transactions
ORDER BY posted_at ASC, id ASC;

-- name: GetTransactionWithEnrichment :one
SELECT 
    t.id,
    t.account_id,
    a.name AS account_name,
    t.posted_at,
    t.amount_minor,
    t.balance_minor,
    t.raw_description,
    t.txn_type,
    t.counterparty_name,
    t.counterparty_bank,
    t.counterparty_account,
    t.ref,
    t.row_hash,
    e.kind AS enrichment_kind,
    e.category_id,
    c.name AS category_name,
    c.color AS category_color,
    e.platform_id,
    p.name AS platform_name,
    e.merchant_id,
    m.name AS merchant_name,
    e.parent_transaction_id,
    e.transfer_pair_id,
    e.rule_id,
    e.is_one_off,
    e.is_manual,
    COALESCE(th.merchant, '') AS payment_hint
FROM transactions t
JOIN accounts a ON t.account_id = a.id
LEFT JOIN enrichments e ON t.id = e.transaction_id
LEFT JOIN categories c ON e.category_id = c.id
LEFT JOIN platforms p ON e.platform_id = p.id
LEFT JOIN merchants m ON e.merchant_id = m.id
LEFT JOIN transaction_hints th ON th.transaction_id = t.id
WHERE t.id = ? LIMIT 1;

-- name: ListTransactionsWithEnrichment :many
SELECT 
    t.id,
    t.account_id,
    a.name AS account_name,
    t.posted_at,
    t.amount_minor,
    t.balance_minor,
    t.raw_description,
    t.txn_type,
    t.counterparty_name,
    t.counterparty_bank,
    t.counterparty_account,
    t.ref,
    t.row_hash,
    e.kind AS enrichment_kind,
    e.category_id,
    c.name AS category_name,
    c.color AS category_color,
    e.platform_id,
    p.name AS platform_name,
    e.merchant_id,
    m.name AS merchant_name,
    e.parent_transaction_id,
    e.transfer_pair_id,
    e.rule_id,
    e.is_one_off,
    e.is_manual,
    COALESCE(th.merchant, '') AS payment_hint
FROM transactions t
JOIN accounts a ON t.account_id = a.id
LEFT JOIN enrichments e ON t.id = e.transaction_id
LEFT JOIN categories c ON e.category_id = c.id
LEFT JOIN platforms p ON e.platform_id = p.id
LEFT JOIN merchants m ON e.merchant_id = m.id
LEFT JOIN transaction_hints th ON th.transaction_id = t.id
ORDER BY t.posted_at DESC, t.id DESC;

-- name: ListTransactionsWithEnrichmentByDateRange :many
SELECT 
    t.id,
    t.account_id,
    a.name AS account_name,
    t.posted_at,
    t.amount_minor,
    t.balance_minor,
    t.raw_description,
    t.txn_type,
    t.counterparty_name,
    t.counterparty_bank,
    t.counterparty_account,
    t.ref,
    t.row_hash,
    e.kind AS enrichment_kind,
    e.category_id,
    c.name AS category_name,
    c.color AS category_color,
    e.platform_id,
    p.name AS platform_name,
    e.merchant_id,
    m.name AS merchant_name,
    e.parent_transaction_id,
    e.transfer_pair_id,
    e.rule_id,
    e.is_one_off,
    e.is_manual
FROM transactions t
JOIN accounts a ON t.account_id = a.id
LEFT JOIN enrichments e ON t.id = e.transaction_id
LEFT JOIN categories c ON e.category_id = c.id
LEFT JOIN platforms p ON e.platform_id = p.id
LEFT JOIN merchants m ON e.merchant_id = m.id
WHERE SUBSTR(t.posted_at, 1, 10) >= ? AND SUBSTR(t.posted_at, 1, 10) <= ?
ORDER BY t.posted_at DESC, t.id DESC;

-- name: ListFeeTransactions :many
SELECT t.id, t.amount_minor, e.parent_transaction_id
FROM transactions t
JOIN enrichments e ON t.id = e.transaction_id
WHERE e.kind = 'fee' AND e.parent_transaction_id IS NOT NULL;

-- name: DeleteTransaction :exec
DELETE FROM transactions
WHERE id = ?;

-- name: GetTransactionDateBounds :one
-- posted_at carries the statement's local offset, so the first 10 characters are the local date.
SELECT
    CAST(COALESCE(MIN(SUBSTR(posted_at, 1, 10)), '') AS TEXT) AS first_date,
    CAST(COALESCE(MAX(SUBSTR(posted_at, 1, 10)), '') AS TEXT) AS last_date
FROM transactions;
