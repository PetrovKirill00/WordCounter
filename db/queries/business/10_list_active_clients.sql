-- name: ListActiveClients :many
SELECT
    name,
    is_active
FROM clients
WHERE is_active = true
ORDER BY name ASC;