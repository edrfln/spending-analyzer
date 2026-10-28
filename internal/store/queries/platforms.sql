-- name: ListPlatforms :many
SELECT * FROM platforms
ORDER BY name ASC;

-- name: GetPlatformByID :one
SELECT * FROM platforms
WHERE id = ? LIMIT 1;

-- name: GetPlatformByName :one
SELECT * FROM platforms
WHERE name = ? LIMIT 1;

-- name: CreatePlatform :one
INSERT INTO platforms (
    name
) VALUES (
    ?
)
RETURNING *;

-- name: DeletePlatform :exec
DELETE FROM platforms
WHERE id = ?;
