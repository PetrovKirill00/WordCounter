-- name: ListRecentBatches :many
SELECT
    id,
    happened_at,
    client_name,
    url
FROM count_batches
ORDER BY happened_at DESC, id DESC
LIMIT sqlc.arg(limit_count);