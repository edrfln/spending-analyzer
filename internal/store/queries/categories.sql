-- name: ListCategories :many
SELECT * FROM categories
ORDER BY id ASC;

-- name: GetCategoryByID :one
SELECT * FROM categories
WHERE id = ? LIMIT 1;

-- name: GetCategoryByName :one
SELECT * FROM categories
WHERE name = ? LIMIT 1;

-- name: CreateCategory :one
INSERT INTO categories (
    name, color, parent_id, excluded_from_spending
) VALUES (
    ?, ?, ?, ?
)
RETURNING *;

-- name: UpdateCategory :one
UPDATE categories
SET name = ?,
    color = ?,
    parent_id = ?,
    excluded_from_spending = ?
WHERE id = ?
RETURNING *;

-- name: DeleteCategory :exec
DELETE FROM categories
WHERE id = ?;
