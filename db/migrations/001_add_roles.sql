CREATE TABLE "roles" (
  "id" smallserial PRIMARY KEY,
  "code" text UNIQUE NOT NULL,
  "display_name" text NOT NULL,
  CONSTRAINT "chk_roles_code_non_empty" CHECK (length(btrim(code)) > 0),
  CONSTRAINT "chk_roles_display_name_non_empty" CHECK (length(btrim(display_name)) > 0)
);

INSERT INTO roles (code, display_name)
VALUES
    ('admin', 'Administrator'),
    ('crawler', 'Web Crawler'),
    ('user', 'User');
