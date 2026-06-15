-- name: ListRecentWords :many
SELECT
    i.word,
    MIN(b.happened_at)::timestamptz AS first_seen_at
FROM count_batch_items AS i
JOIN count_batches AS b ON b.id = i.batch_id
GROUP BY i.word
HAVING MIN(b.happened_at) >= sqlc.arg(created_after)
ORDER BY first_seen_at DESC, i.word ASC;