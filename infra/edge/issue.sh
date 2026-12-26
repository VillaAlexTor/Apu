#!/bin/sh
# Disposable laboratory only. The CA key is created on tmpfs and never exported.
set -eu
umask 077
cd /tmp
openssl req -new -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -noenc \
  -subj /CN=APU-Laboratory -days 14 -addext basicConstraints=critical,CA:TRUE \
  -keyout ca.key -out /trust/ca.crt
chmod 444 /trust/ca.crt
for host in apu.test postgres; do
    openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -noenc \
      -subj "/CN=$host" -keyout "$host.key" -out "$host.csr"
    printf 'subjectAltName=DNS:%s\nbasicConstraints=critical,CA:FALSE\nextendedKeyUsage=serverAuth\n' "$host" > extensions
    openssl x509 -req -in "$host.csr" -CA /trust/ca.crt -CAkey ca.key \
      -CAserial /tmp/ca.srl -CAcreateserial -days 10 -extfile extensions -out "$host.crt"
done
cat apu.test.crt apu.test.key > /tls/edge.pem
chown 99:99 /tls/edge.pem
cp postgres.crt /db/server.crt
cp postgres.key /db/server.key
openssl rand -hex 32 > /db/bootstrap
openssl rand -hex 32 > /migrator/password
cp /migrator/password /db/migrator
openssl rand -hex 32 > /api/password
cp /api/password /db/password
openssl rand -base64 32 | tr -d '=\n' > /api/mfa
openssl rand -base64 32 | tr -d '=\n' > /api/fields
chown 70:70 /db/*
chown 10001:10001 /api/* /migrator/password /fixture
chmod 700 /fixture
