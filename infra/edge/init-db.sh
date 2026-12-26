#!/bin/sh
set -eu
# The owner credential is never mounted by the API or the synthetic client.
export APU_LAB_PASSWORD="$(cat /run/db/password)"
export APU_LAB_OWNER="$(cat /run/db/migrator)"
psql -X -q -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
\getenv lab_password APU_LAB_PASSWORD
\getenv lab_owner APU_LAB_OWNER
CREATE ROLE apu_owner LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD :'lab_owner';
CREATE ROLE apu_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD :'lab_password';
ALTER DATABASE apu_edge_lab OWNER TO apu_owner;
REVOKE ALL ON DATABASE apu_edge_lab FROM PUBLIC;
GRANT CONNECT ON DATABASE apu_edge_lab TO apu_app;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
SQL
unset APU_LAB_PASSWORD APU_LAB_OWNER
