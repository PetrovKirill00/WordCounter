-- name: UpsertWordCount :exec
INSERT INTO word_counts (
    word,
    count
)
VALUES (
    sqlc.arg(word),
    sqlc.arg(delta)
)
ON CONFLICT (word)
DO UPDATE SET
    count = word_counts.count + EXCLUDED.count;