#!/usr/bin/env bash
# Build here, ship the binary, restart there.
#
#   ./deploy/deploy.sh root@203.0.113.10 [school]
#
# No container, no registry, no builder. The binary is static
# (CGO_ENABLED=0) and carries its own templates, CSS and timezone data,
# so there is nothing on the far side to keep in step with it.
set -euo pipefail

HOST="${1:?usage: deploy.sh user@host [school]}"
SCHOOL="${2:-drive-academy}"
BIN=$(mktemp -t driving-schools)
trap 'rm -f "$BIN"' EXIT

echo "==> test"
go test ./... >/dev/null

echo "==> build"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -trimpath -ldflags="-s -w" -o "$BIN" ./cmd/server
echo "    $(du -h "$BIN" | cut -f1)"

echo "==> ship"
# To a temp path first, then move into place: a partially-copied binary
# that systemd then execs is a broken start with a confusing error.
scp -q "$BIN" "${HOST}:/tmp/driving-schools.new"
ssh "$HOST" "
  set -e
  install -m 0755 -o root -g root /tmp/driving-schools.new /usr/local/bin/driving-schools
  rm -f /tmp/driving-schools.new
  systemctl restart driving-schools@${SCHOOL}
  sleep 1
  systemctl is-active --quiet driving-schools@${SCHOOL} && echo '    running' || {
    echo '    FAILED — last 20 lines:' >&2
    journalctl -u driving-schools@${SCHOOL} -n 20 --no-pager >&2
    exit 1
  }
"
echo "==> done"
