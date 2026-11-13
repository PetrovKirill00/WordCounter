-- name: GetRoleIDByCode :one
SELECT id FROM roles
WHERE code = sqlc.arg(code);