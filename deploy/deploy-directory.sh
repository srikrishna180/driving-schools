#!/usr/bin/env bash
# Build the school lookup here, ship the binary, restart it there.
#
#   ./deploy/deploy-directory.sh root@203.0.113.10
#
# Separate from deploy.sh because this is a different thing on a
# different cadence: one directory for every customer, where deploy.sh
# updates one school's booking app. Deploying a school must never be able
# to take the lookup down, and the other way round.
set -euo pipefail

HOST="${1:?usage: deploy-directory.sh user@host}"
BIN=$(mktemp -t kerbway-directory)
trap 'rm -f "$BIN"' EXIT

echo "==> test"
go test ./internal/directory/ >/dev/null

echo "==> build"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -trimpath -ldflags="-s -w" -o "$BIN" ./cmd/directory
echo "    $(du -h "$BIN" | cut -f1)"

echo "==> ship"
scp -q "$BIN" "${HOST}:/tmp/kerbway-directory.new"
scp -q deploy/kerbway-directory.service "${HOST}:/tmp/kerbway-directory.service"
ssh "$HOST" "
  set -e
  id kerbway >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin kerbway
  mkdir -p /etc/kerbway
  # An empty list answers 'no such school' to everyone, so the service
  # refuses to start on one. Seed it only if there is nothing there.
  [ -f /etc/kerbway/schools.json ] || echo '{\"schools\":[]}' > /etc/kerbway/schools.json
  chown -R root:kerbway /etc/kerbway && chmod 750 /etc/kerbway && chmod 640 /etc/kerbway/schools.json

  install -m 0755 -o root -g root /tmp/kerbway-directory.new /usr/local/bin/kerbway-directory
  install -m 0644 -o root -g root /tmp/kerbway-directory.service /etc/systemd/system/kerbway-directory.service
  rm -f /tmp/kerbway-directory.new /tmp/kerbway-directory.service

  systemctl daemon-reload
  systemctl enable --quiet kerbway-directory
  systemctl restart kerbway-directory
  sleep 1
  systemctl is-active --quiet kerbway-directory && echo '    running' || {
    echo '    FAILED — last 20 lines:' >&2
    journalctl -u kerbway-directory -n 20 --no-pager >&2
    exit 1
  }
"
echo "==> done"
