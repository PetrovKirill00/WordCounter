DROP DATABASE IF EXISTS word_count WITH (FORCE);
CREATE DATABASE word_count;

\connect word_count

CREATE TABLE word_counts (
  word text,
  count bigint NOT NULL,
  definition text,

  CONSTRAINT pk_word_counts PRIMARY KEY (word),
  CONSTRAINT chk_word_counts_word_non_empty
    CHECK (length(btrim(word)) > 0),
  CONSTRAINT chk_word_counts_count_non_negative
    CHECK (count >= 0)
);

CREATE TABLE roles (
    id smallserial PRIMARY KEY,
    code text UNIQUE NOT NULL,
    display_name text NOT NULL,

    CONSTRAINT chk_roles_code_non_empty
        CHECK (length(btrim(code)) > 0),

    CONSTRAINT chk_roles_display_name_non_empty
        CHECK (length(btrim(display_name)) > 0)
);

INSERT INTO roles (code, display_name)
VALUES
    ('admin', 'Administrator'),
    ('crawler', 'Web Crawler'),
    ('user', 'User');

CREATE TABLE clients (
    name text,
    is_active boolean NOT NULL DEFAULT false,
    password_hash text NOT NULL,
    role_id smallint NOT NULL,

    CONSTRAINT pk_clients PRIMARY KEY (name),

    CONSTRAINT chk_clients_name_non_empty
        CHECK (length(btrim(name)) > 0),

    CONSTRAINT chk_clients_password_hash_non_empty
        CHECK (length(btrim(password_hash)) > 0),

    CONSTRAINT fk_clients_role_id
        FOREIGN KEY (role_id)
        REFERENCES roles (id)
        ON UPDATE CASCADE
        ON DELETE RESTRICT
);

CREATE TABLE count_batches (
  id bigint GENERATED ALWAYS AS IDENTITY,
  happened_at timestamptz NOT NULL,
  client_name text NOT NULL,
  url text,

  CONSTRAINT pk_count_batches PRIMARY KEY (id),
  CONSTRAINT chk_count_batches_url_non_empty
    CHECK (url IS NULL OR length(btrim(url)) > 0),

  CONSTRAINT fk_count_batches_client_name
    FOREIGN KEY (client_name)
    REFERENCES clients (name)
    ON UPDATE CASCADE
    ON DELETE RESTRICT
);

CREATE TABLE count_batch_items (
  batch_id bigint NOT NULL,
  word text NOT NULL,
  delta bigint NOT NULL,

  CONSTRAINT pk_count_batch_items PRIMARY KEY (batch_id, word),
  CONSTRAINT chk_count_batch_items_delta_non_zero
    CHECK (delta <> 0),

  CONSTRAINT fk_count_batch_items_batch_id
    FOREIGN KEY (batch_id)
    REFERENCES count_batches (id)
    ON UPDATE CASCADE
    ON DELETE CASCADE,

  CONSTRAINT fk_count_batch_items_word
    FOREIGN KEY (word)
    REFERENCES word_counts (word)
    ON UPDATE CASCADE
    ON DELETE CASCADE
);

CREATE INDEX idx_word_counts_length_count_word
ON word_counts (length(word), count DESC, word ASC);

CREATE INDEX idx_count_batches_happened_at_id
ON count_batches (happened_at DESC, id DESC);

CREATE INDEX idx_count_batches_url_happened_at
ON count_batches (url, happened_at);

CREATE INDEX idx_count_batch_items_word_batch_id
ON count_batch_items (word, batch_id);