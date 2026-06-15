-- name: GetWordStats :one
SELECT
    i.word,
    MIN(b.happened_at)::timestamptz AS first_seen_at,
    MAX(b.happened_at)::timestamptz AS last_seen_at,
    COUNT(*)::bigint AS batch_count,
    SUM(i.delta)::bigint AS total_delta
FROM count_batch_items AS i
JOIN count_batches AS b ON b.id = i.batch_id
WHERE i.word = sqlc.arg(word)
GROUP BY i.word;