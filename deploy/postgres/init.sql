-- Runs once when the Postgres container is first created.
-- goff_reader is the read-only role the GO Feature Flag relay proxy uses.
-- The admin migrations grant it SELECT on goff_flags only.
CREATE ROLE goff_reader LOGIN PASSWORD 'goff_reader';
