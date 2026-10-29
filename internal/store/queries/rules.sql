-- name: ListCategoryRules :many
SELECT * FROM category_rules
ORDER BY priority DESC, id ASC;

-- name: ListCategoryRulesWithDetails :many
SELECT 
    r.id,
    r.priority,
    r.match_field,
    r.pattern,
    r.category_id,
    c.name AS category_name,
    r.platform_id,
    p.name AS platform_name,
    r.merchant_id,
    m.name AS merchant_name,
    r.kind_override
FROM category_rules r
LEFT JOIN categories c ON r.category_id = c.id
LEFT JOIN platforms p ON r.platform_id = p.id
LEFT JOIN merchants m ON r.merchant_id = m.id
ORDER BY r.priority DESC, r.id ASC;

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
