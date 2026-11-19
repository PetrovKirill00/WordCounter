-- name: GetPage :one
SELECT *
FROM pages
WHERE url = $1;

-- name: TryAcquireURL :one
INSERT INTO pages AS p (
    url,
    crawler_id,
    lease_id,
    lease_expires_at
)
VALUES (
    sqlc.arg(url)::text,
    sqlc.arg(crawler_id)::text,
    gen_random_uuid(),
    clock_timestamp() + sqlc.arg(lease_seconds)::integer * INTERVAL '1 second'
)
ON CONFLICT (url)
DO UPDATE SET
    crawler_id = EXCLUDED.crawler_id,
    lease_id = EXCLUDED.lease_id,
    lease_expires_at = clock_timestamp() + sqlc.arg(lease_seconds)::integer * INTERVAL '1 second'
WHERE p.completed_at IS NULL
    AND p.lease_expires_at <= clock_timestamp()
RETURNING
    lease_id::text AS lease_id,
    lease_expires_at;

-- name: RenewLease :one
UPDATE pages
SET
    lease_expires_at = clock_timestamp()
        + sqlc.arg(lease_seconds)::integer * INTERVAL '1 second'
WHERE url = sqlc.arg(url)::text
    AND crawler_id = sqlc.arg(crawler_id)::text
    AND lease_id::text = sqlc.arg(lease_id)::text
    AND completed_at IS NULL
    AND lease_expires_at > clock_timestamp()
RETURNING lease_expires_at;

-- name: CompletePage :one
UPDATE pages
SET completed_at = clock_timestamp()
WHERE url = sqlc.arg(url)::text
    AND crawler_id = sqlc.arg(crawler_id)::text
    AND lease_id::text = sqlc.arg(lease_id)::text
    AND completed_at is NULL
    AND lease_expires_at > clock_timestamp()
RETURNING url;

-- name: AddWordCount :exec
INSERT INTO word_counts (
    word,
    count
)
VALUES (
    sqlc.arg(word)::text,
    sqlc.arg(delta)::bigint
)
ON CONFLICT (word)
DO UPDATE SET
    count = word_counts.count + EXCLUDED.count;