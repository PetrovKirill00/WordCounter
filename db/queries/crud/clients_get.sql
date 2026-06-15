-- name: GetClient :one
SELECT
	name,
	is_active,
	password_hash
FROM clients
WHERE name = sqlc.arg(name);
