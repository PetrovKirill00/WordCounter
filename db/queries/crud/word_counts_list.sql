-- name: ListWordCounts :many
SELECT
    word,
    count,
    definition
FROM word_counts
ORDER BY word ASC;
