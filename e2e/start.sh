#!/bin/sh
# Signs a certificate for api.telegram.org, the one host the plugin may call,
# with the throwaway CA the E2E API trusts, then starts the fake.
set -e
apk add --no-cache openssl
cd /tmp
openssl req -newkey rsa:2048 -nodes -subj "/CN=api.telegram.org" -keyout server.key -out server.csr
printf 'subjectAltName=DNS:api.telegram.org\nextendedKeyUsage=serverAuth\n' >san.ext
openssl x509 -req -in server.csr -CA /certs/ca.crt -CAkey /certs/ca.key -CAserial /tmp/ca.srl -CAcreateserial \
	-days 30 -extfile san.ext -out server.crt
exec bun /app/telegram.ts
