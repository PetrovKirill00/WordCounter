-- name: ListTopWordsByLength :many
SELECT
    word,
    count,
    definition
FROM word_counts
WHERE length(word) = sqlc.arg(word_length)::int
ORDER BY count DESC, word ASC
LIMIT sqlc.arg(limit_count);