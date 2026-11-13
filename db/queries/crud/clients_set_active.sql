-- name: SetClientActive :execrows
UPDATE clients
SET is_active = sqlc.arg(is_active)
WHERE name = sqlc.arg(name);
