ALTER TABLE "clients"
ADD COLUMN role_id smallint;

UPDATE "clients"
SET role_id = (SELECT id FROM roles WHERE code = 'crawler')
WHERE role_id IS NULL;

ALTER TABLE "clients"
ALTER COLUMN role_id SET NOT NULL;

ALTER TABLE "clients"
ADD CONSTRAINT fk_clients_role_id
FOREIGN KEY (role_id)
REFERENCES roles (id)
ON UPDATE CASCADE
ON DELETE RESTRICT;