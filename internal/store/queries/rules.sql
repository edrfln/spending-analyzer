-- name: ListCategoryRules :many
SELECT * FROM category_rules
ORDER BY priority DESC, id ASC;

-- name: GetCategoryRuleByID :one
SELECT * FROM category_rules
WHERE id = ? LIMIT 1;

-- name: CreateCategoryRule :one
INSERT INTO category_rules (
    priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
)
RETURNING *;

-- name: UpdateCategoryRule :one
UPDATE category_rules
SET priority = ?,
    match_field = ?,
    pattern = ?,
    category_id = ?,
    platform_id = ?,
    merchant_id = ?,
    kind_override = ?
WHERE id = ?
RETURNING *;

-- name: DeleteCategoryRule :exec
DELETE FROM category_rules
WHERE id = ?;
