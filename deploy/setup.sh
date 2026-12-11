#!/usr/bin/env bash
# One-time droplet setup. Run as root on a fresh Ubuntu 24.04 box.
#
#   ssh root@<droplet> 'bash -s' < deploy/setup.sh
#
# Idempotent: safe to run again after changing something.
set -euo pipefail

SCHOOL="${1:-drive-academy}"

echo "==> packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq ca-certificates curl gnupg sqlite3 ufw

echo "==> caddy"
if ! command -v caddy >/dev/null; then
  curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/gpg.key \
    | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
  curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt \
    | tee /etc/apt/sources.list.d/caddy-stable.list >/dev/null
  apt-get update -qq && apt-get install -y -qq caddy
fi

echo "==> litestream"
if ! command -v litestream >/dev/null; then
  LS_VER=0.3.13
  curl -fsSL "https://github.com/benbjohnson/litestream/releases/download/v${LS_VER}/litestream-v${LS_VER}-linux-amd64.deb" \
    -o /tmp/litestream.deb
  dpkg -i /tmp/litestream.deb && rm -f /tmp/litestream.deb
fi

echo "==> user and directories"
id -u driving >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin driving
install -d -o driving -g driving -m 0750 "/var/lib/driving-schools/${SCHOOL}"
install -d -m 0750 /etc/driving-schools
install -d -o caddy -g caddy -m 0755 /var/log/caddy

echo "==> firewall"
# Only SSH and HTTP(S). The app listens on loopback and is never exposed
# directly — Caddy is the only thing that should answer from outside.
ufw allow OpenSSH >/dev/null
ufw allow 80/tcp  >/dev/null
ufw allow 443/tcp >/dev/null
ufw --force enable >/dev/null

echo
echo "Done. Still to do, by hand:"
echo "  1. /etc/driving-schools/${SCHOOL}.env   (chmod 600, owned by root)"
echo "  2. /etc/caddy/Caddyfile                 (from deploy/Caddyfile)"
echo "  3. /etc/litestream.yml                  (from deploy/litestream.yml)"
echo "  4. systemctl enable --now driving-schools@${SCHOOL} litestream caddy"
