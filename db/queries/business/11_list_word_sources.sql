-- name: ListWordSources :many
SELECT
    b.url,
    COUNT(*) AS batch_count,
    SUM(i.delta)::bigint AS total_count,
    MAX(b.happened_at)::timestamptz AS last_seen_at
FROM count_batch_items AS i
JOIN count_batches AS b ON i.batch_id = b.id
WHERE i.word = sqlc.arg(word)
    AND b.url IS NOT NULL
GROUP BY b.url
ORDER BY last_seen_at DESC, b.url ASC;