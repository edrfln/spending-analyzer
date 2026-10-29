-- name: ListImports :many
SELECT * FROM imports
ORDER BY imported_at DESC, id DESC;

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
