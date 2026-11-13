-- name: GetClient :one
SELECT
	name,
	is_active,
	password_hash,
	role_id
FROM clients
WHERE name = sqlc.arg(name);
