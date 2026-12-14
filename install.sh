#!/usr/bin/env bash
# NodeLane installatie — panel (+ optioneel lokale license-server)
set -euo pipefail

NL_DIR=${NL_DIR:-/opt/nodelane}
NL_ADDR_PANEL=${NL_ADDR_PANEL:-:8091}
NL_ADDR_LIC=${NL_ADDR_LIC:-:8092}
PG_CONTAINER=nodelane-pg
PG_DOCKER_IMAGE=postgres:14-alpine

if [ "$(id -u)" -ne 0 ]; then echo "root vereist"; exit 1; fi

echo "== IVB Manager installatie =="
command -v docker >/dev/null 2>&1 || { echo "Docker wordt geïnstalleerd…"; (curl -fsSL https://get.docker.com | sh) >/dev/null; }

# Postgres (alleen loopback)
if ! docker ps --format '{{.Names}}' | grep -qx "$PG_CONTAINER"; then
  echo "Postgres-container starten…"
  docker run -d --name "$PG_CONTAINER" --restart unless-stopped \
    -e POSTGRES_USER=nodelane -e POSTGRES_PASSWORD="${NODELANE_PG_PW:?zet NODELANE_PG_PW}" \
    -p 127.0.0.1:5432:5432 "$PG_DOCKER_IMAGE" >/dev/null
  sleep 4
fi

DSN="postgres://nodelane:${NODELANE_PG_PW}@127.0.0.1:5432/nodelane?sslmode=disable"
mkdir -p "$NL_DIR"

# binary
if [ ! -x "$NL_DIR/nodelane" ]; then
  echo "Binary downloaden (linux-amd64)…"
  arch=""
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    *) echo "architectuur $(uname -m) nog niet ondersteund"; exit 1 ;;
  esac
  curl -fsSL -o "$NL_DIR/nodelane" "https://github.com/ivoryvanboes2004-source/IVB-Manager/releases/latest/download/nodelane-linux-$arch"
fi
chmod +x "$NL_DIR/nodelane" 2>/dev/null || true

# schema
"$NL_DIR/nodelane" -dsn "$DSN" -role panel -init-schema >/dev/null || true

# systemd: panel
cat > /etc/systemd/system/nodelane-panel.service <<UNIT
[Unit]
Description=NodeLane panel
After=network-online.target docker.service
Wants=network-online.target

[Service]
ExecStart=$NL_DIR/nodelane -dsn '$DSN' -addr $NL_ADDR_PANEL -role panel
Environment=NODELANE_LICENSE_SERVER=http://127.0.0.1:8092
Restart=always
RestartSec=3
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=$NL_DIR

[Install]
WantedBy=multi-user.target
UNIT

# license-server rol draait in dezelfde binary; tweede unit
cat > /etc/systemd/system/nodelane-license.service <<UNIT
[Unit]
Description=NodeLane license server
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=$NL_DIR/nodelane -dsn '$DSN' -addr $NL_ADDR_LIC -role license
Environment=NODELANE_LICENSE_SECRET=${NODELANE_LICENSE_SECRET:?zet NODELANE_LICENSE_SECRET}
Environment=NODELANE_SEAL_KEY=${NODELANE_SEAL_KEY:?zet NODELANE_SEAL_KEY}
Restart=always
RestartSec=3
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
systemctl enable --now nodelane-panel.service nodelane-license.service
echo "✔ IVB Manager: panel $NL_ADDR_PANEL · license $NL_ADDR_LIC"
echo "  Eerste key maken: NODELANE_LICENSE_SECRET=… sudo -E $NL_DIR/nodelane -dsn '$DSN' -role license -mk-license 1"
