-- name: CreateCountBatch :one
INSERT INTO count_batches (
    happened_at,
    client_name,
    url
)
VALUES (
    sqlc.arg(happened_at),
    sqlc.arg(client_name),
    sqlc.narg(url)
)
RETURNING id;
