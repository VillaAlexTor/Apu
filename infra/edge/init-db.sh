#!/bin/sh
set -eu
# Only the temporary role used by the two API processes owns the lab database.
export APU_LAB_PASSWORD="$(cat /run/db/password)"
psql -X -q -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<'SQL'
\getenv lab_password APU_LAB_PASSWORD
CREATE ROLE apu_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD :'lab_password';
ALTER DATABASE apu_edge_lab OWNER TO apu_app;
REVOKE ALL ON DATABASE apu_edge_lab FROM PUBLIC;
SQL
unset APU_LAB_PASSWORD
