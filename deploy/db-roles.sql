-- SPJ_GROUP_DUET database roles (F10): separate owner (migrations), runtime (the serving API) and
-- maintenance (backup and restore) logins. A future owner action, not applied by any deployment
-- today: see docs/DATABASE_ROLES.md. Run it once, as the database server's administrator (a
-- superuser), connected to the application database. Passwords are given on the command line or
-- in psql variables and never stored in this repository:
--
--   psql "<administrator connection to the SPJ_GROUP_DUET database>" \
--     -v owner=spj_owner -v runtime=spj_runtime -v maintenance=spj_maintenance \
--     -v owner_password="..." -v runtime_password="..." -v maintenance_password="..." \
--     -f deploy/db-roles.sql
--
-- It can be run again: existing roles get the same attributes and the given passwords. It changes
-- ownership of the database and of every object in schema public to the owner role, so the next
-- "api -release" (connected as the owner) can grant the runtime role exactly what it needs.
\set ON_ERROR_STOP on
SET client_min_messages = warning;

SELECT set_config('spj.owner', :'owner', false), set_config('spj.runtime', :'runtime', false),
       set_config('spj.maintenance', :'maintenance', false);

BEGIN;

-- Owner: owns the schema and runs migrations and historical backfills. Not a superuser and cannot
-- create roles or databases. BYPASSRLS lets a backup read every company's rows.
SELECT format('CREATE ROLE %I', :'owner') WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'owner') \gexec
SELECT format('ALTER ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS INHERIT PASSWORD %L',
              :'owner', :'owner_password') \gexec

-- Runtime: the serving API. Reads and writes rows only, always under row-level security.
SELECT format('CREATE ROLE %I', :'runtime') WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'runtime') \gexec
SELECT format('ALTER ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L',
              :'runtime', :'runtime_password') \gexec

-- Maintenance: backup and restore. It holds no rights of its own (NOINHERIT); it acts as the owner
-- only after SET ROLE, which its connection does with options=-c role=<owner>, because a restore
-- replaces the whole schema and only the owner may do that.
SELECT format('CREATE ROLE %I', :'maintenance') WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'maintenance') \gexec
SELECT format('ALTER ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT PASSWORD %L',
              :'maintenance', :'maintenance_password') \gexec
SELECT format('GRANT %I TO %I', :'owner', :'maintenance') \gexec

-- The role every business transaction switches to (SET LOCAL ROLE erp_app). The owner may grant it.
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN
    CREATE ROLE erp_app NOLOGIN NOBYPASSRLS;
  END IF;
END $$;
SELECT format('GRANT erp_app TO %I WITH ADMIN OPTION', :'owner') \gexec

-- The database and everything in schema public belong to the owner.
SELECT format('ALTER DATABASE %I OWNER TO %I', current_database(), :'owner') \gexec
DO $$
DECLARE
  o text := current_setting('spj.owner');
  r record;
BEGIN
  FOR r IN
    SELECT c.oid::regclass::text AS name, c.relkind
      FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
     WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S')
       AND pg_get_userbyid(c.relowner) <> o
       -- sequences that belong to a table move with it
       AND NOT (c.relkind = 'S' AND EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.deptype IN ('a', 'i')))
     ORDER BY c.relkind DESC
  LOOP
    EXECUTE format('ALTER %s %s OWNER TO %I',
      CASE r.relkind WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' WHEN 'S' THEN 'SEQUENCE'
                     WHEN 'f' THEN 'FOREIGN TABLE' ELSE 'TABLE' END, r.name, o);
  END LOOP;
  FOR r IN
    SELECT p.oid::regprocedure::text AS name, p.prokind
      FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
     WHERE n.nspname = 'public' AND pg_get_userbyid(p.proowner) <> o
  LOOP
    EXECUTE format('ALTER %s %s OWNER TO %I', CASE r.prokind WHEN 'p' THEN 'PROCEDURE' WHEN 'a' THEN 'AGGREGATE' ELSE 'FUNCTION' END, r.name, o);
  END LOOP;
  FOR r IN
    SELECT t.oid::regtype::text AS name
      FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
     WHERE n.nspname = 'public' AND pg_get_userbyid(t.typowner) <> o
       AND t.typtype IN ('e', 'd', 'r', 'm') AND t.typelem = 0
  LOOP
    EXECUTE format('ALTER TYPE %s OWNER TO %I', r.name, o);
  END LOOP;
END $$;

-- Tables and sequences the owner creates later reach erp_app (the role every company transaction
-- switches to) as they did when one login ran the migrations (migration 00005 set the same default
-- for that login).
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO erp_app', :'owner') \gexec
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO erp_app', :'owner') \gexec

-- Nobody but the owner creates objects; the other logins only connect (and may use temporary tables).
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE CREATE ON DATABASE :"DBNAME" FROM PUBLIC;
SELECT format('GRANT CONNECT, TEMPORARY ON DATABASE %I TO %I, %I', current_database(), :'runtime', :'maintenance') \gexec

COMMIT;

\echo 'Roles ready. Next: run "api -release" with MIGRATION_DATABASE_URL as the owner and DATABASE_URL as the runtime login (docs/DATABASE_ROLES.md).'
