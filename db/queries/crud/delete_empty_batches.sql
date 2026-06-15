-- name: DeleteEmptyBatches :exec
DELETE FROM count_batches AS b
WHERE NOT EXISTS (
    SELECT 1
    FROM count_batch_items AS i
    WHERE i.batch_id = b.id
);