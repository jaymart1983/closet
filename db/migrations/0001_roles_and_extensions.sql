-- migrate:up
CREATE EXTENSION IF NOT EXISTS pgcrypto;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_owner') THEN
        CREATE ROLE closet_owner NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_app') THEN
        CREATE ROLE closet_app NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_worker') THEN
        CREATE ROLE closet_worker NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_explorer') THEN
        CREATE ROLE closet_explorer NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_readonly') THEN
        CREATE ROLE closet_readonly NOLOGIN;
    END IF;
END
$$;

CREATE SCHEMA IF NOT EXISTS auth AUTHORIZATION closet_owner;
CREATE SCHEMA IF NOT EXISTS platform AUTHORIZATION closet_owner;
CREATE SCHEMA IF NOT EXISTS core AUTHORIZATION closet_owner;

REVOKE ALL ON SCHEMA auth FROM PUBLIC, closet_explorer, closet_readonly;
GRANT USAGE ON SCHEMA auth TO closet_app;

REVOKE ALL ON SCHEMA platform FROM PUBLIC;
GRANT USAGE ON SCHEMA platform TO closet_app, closet_worker;

REVOKE ALL ON SCHEMA core FROM PUBLIC;
GRANT USAGE ON SCHEMA core TO closet_app, closet_worker, closet_explorer, closet_readonly;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'closet_ro') THEN
        REVOKE ALL ON SCHEMA auth FROM closet_ro;
        GRANT USAGE ON SCHEMA core TO closet_ro;
    END IF;
END
$$;

-- migrate:down
DROP SCHEMA IF EXISTS core;
DROP SCHEMA IF EXISTS platform;
DROP SCHEMA IF EXISTS auth;
