-- name: GetCountBatch :one
SELECT
	id,
	happened_at,
	client_name,
	url
FROM count_batches AS b
WHERE b.id = sqlc.arg(id);
