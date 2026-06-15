-- name: GetWordCount :one
SELECT
    word,
    count,
    definition
FROM word_counts
WHERE word = sqlc.arg(word);