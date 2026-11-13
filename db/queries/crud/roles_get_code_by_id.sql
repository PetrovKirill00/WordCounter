-- name: GetRoleCodeByID :one
SELECT
	code
FROM roles
WHERE id = sqlc.arg(id);
