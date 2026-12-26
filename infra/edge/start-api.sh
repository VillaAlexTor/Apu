#!/bin/sh
set -eu
peer=$(getent hosts edge | awk 'NR==1 {print $1}')
test -n "$peer"
export APU_TRUSTED_PROXY_CIDRS="$peer/32"
export APU_MFA_ENCRYPTION_KEY="$(cat /run/api/mfa)"
export APU_FIELD_ENCRYPTION_KEY="$(cat /run/api/fields)"
export APU_DATABASE_URL="postgres://apu_app:$(cat /run/api/password)@postgres:5432/apu_edge_lab?sslmode=verify-full&sslrootcert=/run/trust/ca.crt"
exec apu-api
