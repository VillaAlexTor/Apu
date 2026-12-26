#!/bin/sh
set -eu
export APU_DATABASE_URL="postgres://apu_owner:$(cat /run/migrator/password)@postgres:5432/apu_edge_lab?sslmode=verify-full&sslrootcert=/run/trust/ca.crt"
exec apu-migrate
