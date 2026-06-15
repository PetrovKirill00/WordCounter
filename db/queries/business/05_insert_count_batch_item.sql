-- name: InsertCountBatchItem :exec
INSERT INTO count_batch_items (
    batch_id,
	word,
	delta
)
VALUES (
    sqlc.arg(batch_id),
    sqlc.arg(word),
    sqlc.arg(delta)
);
