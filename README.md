# NodeLane

Zelf-hosted VPS-hosterpaneel voor Proxmox-clusters: nodes koppelen, VM's synchroniseren, power-acties, licenties (€2,50 per node/maand) en REST-API.

## Features (v0.1.0)
- Panel-UI: inloggen/registreren, servers (start/stop/reboot/shutdown), nodes koppelen, licentie, API-keys
- Proxmox VE: veilige API-token-auth, member-bewust cluster-sync (per PVE-node), self-signed-TLS-ondersteuning
- Licentiesysteem: pay-per-node, installatie-binding (anti-piracy), heartbeat, admin-revoke
- REST-API voor automatisering (`nlk_…` Bearer-keys): `/api/v1/nodes`, `/api/v1/servers`, `/api/v1/servers/action`, `/api/v1/bmc/action`
- BMC/ipmi-module (privé-netwerk-vereiste; publiek BMC wordt geweigerd)
- PostgreSQL, secrets sealed (PBKDF2/HMAC), CSRF + HSTS/CSP

## Snelstart (Ubuntu/Debian)
```bash
sudo NODELANE_PG_PW=… NODELANE_LICENSE_SECRET=… NODELANE_SEAL_KEY=… ./install.sh
# eerste licentiekey:
sudo ./nodelane -dsn 'postgres://nodelane:…@127.0.0.1:5432/nodelane?sslmode=disable' -role license -mk-license 1
```

Panel draait op `:8091`, license-server op `:8092` (beiden systemd-units).

## Bouwen
```bash
go build -o nodelane .   # Go 1.22+
```

## Licentiebeleid
Gebruiksrechten via licentiesleutel per installatie. Zie LICENSE.
