-- name: ListAccounts :many
SELECT * FROM accounts
ORDER BY id ASC;

-- name: GetAccountByID :one
SELECT * FROM accounts
WHERE id = ? LIMIT 1;

-- name: GetAccountByProvider :one
SELECT * FROM accounts
WHERE provider = ? LIMIT 1;

-- name: CreateAccount :one
INSERT INTO accounts (
    provider, account_no, name, kind, is_own, tracked
) VALUES (
    ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: UpdateAccount :one
UPDATE accounts
SET provider = ?,
    account_no = ?,
    name = ?,
    kind = ?,
    is_own = ?,
    tracked = ?
WHERE id = ?
RETURNING *;

-- name: DeleteAccount :exec
DELETE FROM accounts
WHERE id = ?;
