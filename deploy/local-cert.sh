#!/bin/sh
# Issue a leaf certificate on the host. Never mount the Portless CA key.
set -eu
cd "$(dirname "$0")"
umask 077
ca=${PORTLESS_STATE_DIR:-"$HOME/.portless"}
if [ ! -r "$ca/ca.pem" ] || [ ! -r "$ca/ca-key.pem" ]; then
    echo "Initialize the Portless CA with portless trust first." >&2
    exit 1
fi
mkdir -p .tls
tmp=$(mktemp -d)
trap 'rm -f "$tmp/request" "$tmp/extensions" "$tmp/cert" "$tmp/key"; rmdir "$tmp"' EXIT
cat > "$tmp/extensions" <<'CONFIG'
subjectAltName = DNS:*.bonsai.test
basicConstraints = critical,CA:FALSE
keyUsage = critical,digitalSignature,keyEncipherment
extendedKeyUsage = serverAuth
CONFIG
openssl req -new -newkey rsa:2048 -nodes -subj '/CN=*.bonsai.test' \
    -keyout "$tmp/key" -out "$tmp/request"
openssl x509 -req -in "$tmp/request" -CA "$ca/ca.pem" -CAkey "$ca/ca-key.pem" \
    -set_serial "0x$(openssl rand -hex 16)" -extfile "$tmp/extensions" \
    -days 180 -sha256 -out "$tmp/cert"
openssl verify -CAfile "$ca/ca.pem" "$tmp/cert"
install -m 600 "$tmp/key" .tls/server-key.pem
install -m 644 "$tmp/cert" .tls/server.pem
