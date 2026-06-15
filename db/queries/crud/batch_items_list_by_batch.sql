-- name: ListBatchItemsByBatch :many
SELECT
    batch_id,
    word,
    delta
FROM count_batch_items
WHERE batch_id = sqlc.arg(batch_id)
ORDER BY word ASC;