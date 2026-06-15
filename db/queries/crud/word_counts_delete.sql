-- name: DeleteWord :exec
DELETE FROM word_counts
WHERE word = sqlc.arg(word);
