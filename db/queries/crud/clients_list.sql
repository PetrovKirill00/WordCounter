-- name: ListClients :many
SELECT
	name,
	is_active
FROM clients
ORDER BY name ASC;
