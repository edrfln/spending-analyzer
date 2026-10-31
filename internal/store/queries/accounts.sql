-- name: ListAccounts :many
SELECT * FROM accounts
ORDER BY id ASC;

-- name: ListAccountsWithLastImport :many
SELECT
    a.id,
    a.provider,
    a.account_no,
    a.name,
    a.kind,
    a.is_own,
    a.tracked,
    MAX(i.imported_at) AS last_imported_at,
    MAX(i.period_end) AS imported_upto
FROM accounts a
LEFT JOIN imports i ON a.id = i.account_id
GROUP BY a.id
ORDER BY a.id ASC;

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

-- name: SetAccountNoIfEmpty :exec
-- Records the account number read from a statement, without overwriting one set by the user.
UPDATE accounts
SET account_no = ?
WHERE id = ? AND (account_no IS NULL OR account_no = '');

-- name: SetAccountNo :execrows
UPDATE accounts
SET account_no = ?
WHERE id = ?;
