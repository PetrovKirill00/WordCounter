-- name: GetWebsiteStats :one
SELECT
    MIN(happened_at)::timestamptz AS first_accessed,
    MAX(happened_at)::timestamptz AS last_accessed,
    COUNT(*)::bigint AS batch_count
FROM count_batches
WHERE url = sqlc.arg(url);
