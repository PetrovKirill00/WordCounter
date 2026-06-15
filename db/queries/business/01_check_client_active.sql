-- name: CheckClientActive :one
SELECT EXISTS (
    SELECT 1
    FROM clients
    WHERE name = sqlc.arg(name)
        AND is_active = true
)::boolean AS is_active;