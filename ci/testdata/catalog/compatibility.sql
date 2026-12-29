-- CI-only example in the temporary TLS cluster created by check-postgres.sh.
-- All schema, row and role changes are rolled back in this same connection.
BEGIN;
SET LOCAL lock_timeout = '2s';
SET LOCAL statement_timeout = '8s';
CREATE ROLE minka_read_compat NOLOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS;
CREATE SCHEMA catalog_check;
REVOKE ALL ON SCHEMA catalog_check FROM PUBLIC;
CREATE TABLE catalog_check.items (
    id text PRIMARY KEY,
    tenant text NOT NULL
);
INSERT INTO catalog_check.items VALUES ('blue', 'allowed'), ('green', 'other');
ALTER TABLE catalog_check.items ENABLE ROW LEVEL SECURITY;
CREATE POLICY own_rows ON catalog_check.items FOR SELECT TO minka_read_compat
    USING (tenant = 'allowed');
GRANT USAGE ON SCHEMA catalog_check TO minka_read_compat;
GRANT SELECT (id) ON catalog_check.items TO minka_read_compat;

-- Original application query, prepared before the additive migration.
SET LOCAL ROLE minka_read_compat;
PREPARE old_reader(text) AS SELECT id FROM catalog_check.items WHERE id=$1;
EXECUTE old_reader('blue') \gset before_
RESET ROLE;

ALTER TABLE catalog_check.items ADD COLUMN display_name text;
GRANT SELECT (display_name) ON catalog_check.items TO minka_read_compat;
SET LOCAL ROLE minka_read_compat;
EXECUTE old_reader('blue') \gset after_
PREPARE next_reader(text) AS
    SELECT id, COALESCE(display_name, id) AS display_name
    FROM catalog_check.items WHERE id=$1;
EXECUTE next_reader('blue') \gset next_
SELECT :'before_id'='blue' AND :'after_id'=:'before_id'
   AND :'next_id'=:'before_id' AND :'next_display_name'=:'before_id'
   AND (SELECT count(id) FROM catalog_check.items)=1
   AND NOT EXISTS(SELECT id FROM catalog_check.items WHERE id IN ('green','missing'))
   AND NOT has_table_privilege(current_user,'catalog_check.items','UPDATE')
   AND NOT has_table_privilege(current_user,'catalog_check.items','INSERT')
   AND NOT has_table_privilege(current_user,'catalog_check.items','DELETE')
   AS compatible \gset
\if :compatible
\else
    \echo 'Reader contract or access policy failed'
    SELECT 1/0;
\endif
RESET ROLE;

-- Reverting the application must keep the expanded schema and new rows.
INSERT INTO catalog_check.items VALUES ('red', 'allowed', 'Red');
SET LOCAL ROLE minka_read_compat;
EXECUTE old_reader('red') \gset restored_
EXECUTE next_reader('red') \gset retained_
SELECT :'restored_id'='red' AND :'retained_display_name'='Red' AS restored \gset
\if :restored
\else
    \echo 'Application rollback lost expanded data'
    SELECT 1/0;
\endif
RESET ROLE;
DEALLOCATE ALL;
ROLLBACK;
