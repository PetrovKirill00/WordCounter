-- name: UpdateWordDefinition :exec
UPDATE word_counts
SET definition = sqlc.narg(definition)
WHERE word = sqlc.arg(word);