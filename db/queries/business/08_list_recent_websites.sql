-- name: ListRecentWebsites :many
SELECT
    url,
    MIN(happened_at)::timestamptz AS first_accessed,
    MAX(happened_at)::timestamptz AS last_accessed
FROM count_batches
WHERE url IS NOT NULL
GROUP BY url
ORDER BY last_accessed DESC, url ASC
LIMIT sqlc.arg(limit_count);