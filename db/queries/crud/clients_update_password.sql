-- name: UpdateClientPassword :exec
UPDATE clients
SET password_hash = sqlc.arg(password_hash)
WHERE name = sqlc.arg(name);
