
CREATE TABLE pages (
    url TEXT PRIMARY KEY,
    crawler_id TEXT NOT NULL,
    lease_id UUID NOT NULL,
    lease_expires_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ,

    CONSTRAINT chk_pages_url_non_empty
        CHECK (length(btrim(url)) > 0),

    CONSTRAINT chk_pages_crawler_id_non_empty
        CHECK (length(btrim(crawler_id)) > 0)
);

CREATE TABLE word_counts (
    word TEXT PRIMARY KEY,
    count BIGINT NOT NULL,

    CONSTRAINT chk_word_counts_word_non_empty
        CHECK (length(btrim(word)) > 0),

    CONSTRAINT chk_word_counts_count_positive
        CHECK (count > 0)
);
