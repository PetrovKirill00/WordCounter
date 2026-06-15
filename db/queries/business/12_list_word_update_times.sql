-- name: ListWordUpdateTimes :many
SELECT
    i.word,
    b.happened_at,
    i.delta,
    b.client_name,
    b.url
FROM count_batch_items AS i
JOIN count_batches AS b ON b.id = i.batch_id
WHERE i.word = sqlc.arg(word)
ORDER BY b.happened_at DESC, b.id DESC;