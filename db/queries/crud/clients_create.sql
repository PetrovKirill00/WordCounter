-- name: CreateClient :exec
INSERT INTO clients(
	name,
	is_active,
	password_hash,
	role_id
)
VALUES (
	sqlc.arg(name),
	sqlc.arg(is_active),
	sqlc.arg(password_hash),
	sqlc.arg(role_id)
);
