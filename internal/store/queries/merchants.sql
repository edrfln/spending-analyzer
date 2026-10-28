-- name: ListMerchants :many
SELECT * FROM merchants
ORDER BY name ASC;

-- name: GetMerchantByID :one
SELECT * FROM merchants
WHERE id = ? LIMIT 1;

-- name: GetMerchantByName :one
SELECT * FROM merchants
WHERE name = ? LIMIT 1;

-- name: CreateMerchant :one
INSERT INTO merchants (
    name, default_category_id, default_platform_id
) VALUES (
    ?, ?, ?
)
RETURNING *;

-- name: UpdateMerchant :one
UPDATE merchants
SET name = ?,
    default_category_id = ?,
    default_platform_id = ?
WHERE id = ?
RETURNING *;

-- name: DeleteMerchant :exec
DELETE FROM merchants
WHERE id = ?;
