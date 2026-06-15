-- name: DeleteZeroCountWords :many
DELETE FROM word_counts
WHERE count = 0
RETURNING word;