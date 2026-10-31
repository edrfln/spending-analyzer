-- name: ListImports :many
SELECT * FROM imports
ORDER BY imported_at DESC, id DESC;

-- name: ListImportsPage :many
-- account_id 0 means every account. Ties fall back to import time and id so paging stays stable.
SELECT * FROM imports
WHERE (CAST(sqlc.arg(account_id) AS INTEGER) = 0 OR account_id = CAST(sqlc.arg(account_id) AS INTEGER))
ORDER BY imported_at DESC, id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: ListImportsPageByPeriodDesc :many
SELECT * FROM imports
WHERE (CAST(sqlc.arg(account_id) AS INTEGER) = 0 OR account_id = CAST(sqlc.arg(account_id) AS INTEGER))
ORDER BY COALESCE(period_end, '') DESC, imported_at DESC, id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: ListImportsPageByPeriodAsc :many
SELECT * FROM imports
WHERE (CAST(sqlc.arg(account_id) AS INTEGER) = 0 OR account_id = CAST(sqlc.arg(account_id) AS INTEGER))
ORDER BY COALESCE(period_end, '') ASC, imported_at DESC, id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountImportsForAccount :one
-- account_id 0 counts every account.
SELECT COUNT(*) FROM imports
WHERE (CAST(sqlc.arg(account_id) AS INTEGER) = 0 OR account_id = CAST(sqlc.arg(account_id) AS INTEGER));

-- name: GetImportByID :one
SELECT * FROM imports
WHERE id = ? LIMIT 1;

-- name: GetImportByFileHash :one
SELECT * FROM imports
WHERE file_hash = ? LIMIT 1;

-- name: CreateImport :one
INSERT INTO imports (
    account_id, file_hash, period_start, period_end, opening_balance, closing_balance
) VALUES (
    ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: DeleteImport :exec
DELETE FROM imports
WHERE id = ?;

-- name: DeleteAllImports :exec
DELETE FROM imports;

-- name: CountImports :one
SELECT COUNT(*) FROM imports;

-- name: LinkImportTransaction :exec
INSERT INTO import_transactions (import_id, transaction_id)
VALUES (?, ?)
ON CONFLICT DO NOTHING;

-- name: CountImportTransactions :one
SELECT COUNT(*) FROM import_transactions
WHERE import_id = ?;

-- name: CountTransactionsPerImport :many
SELECT import_id, COUNT(*) AS row_count
FROM import_transactions
GROUP BY import_id;

-- name: ReassignSharedImportTransactions :exec
-- Moves rows owned by the given import to another import that also contains
-- them, so the cascade from deleting the import leaves them in place.
UPDATE transactions
SET import_id = (
    SELECT MIN(it.import_id) FROM import_transactions it
    WHERE it.transaction_id = transactions.id AND it.import_id != sqlc.arg(import_id)
)
WHERE import_id = sqlc.arg(import_id)
  AND EXISTS (
    SELECT 1 FROM import_transactions it
    WHERE it.transaction_id = transactions.id AND it.import_id != sqlc.arg(import_id)
  );
