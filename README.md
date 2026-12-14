# IVB Manager

**Self-hosted VPS-hostingpaneel voor Proxmox-clusters** — van IVB Network. Verkoop en beheer VPS'en op je eigen hardware, met geautomatiseerde provisioning, klant-beheer, IPMI/BMC-module, licenties en REST-API.

## Waarom IVB Manager

| | IVB Manager | Traditionele panels |
|---|---|---|
| **Made for Proxmox** | ✅ first-class (PVE-API, clusters, member-bewuste sync) | ⚠️ vaak via plugins |
| **IPMI/BMC** | ✅ ingebouwd (privé-VLAN-verplicht) | ❌ zelden |
| **Licentiemodel** | €2,50 per node/maand | abonnement per installatie |
| **REST-API** | ✅ alle functies, Bearer-keys | ⚠️ per panel verschillend |
| **Data** | 100% op eigen servers | vaak SaaS-afhankelijk |

## Features (v0.1.0)

- 🖥️ **Proxmox-koppeling** — veilige API-token-auth, cluster-bewuste sync (per PVE-member), power-acties (start/stop/reboot/shutdown)
- 🧭 **Panel-UI** — inloggen/registreren, servers-overzicht, nodes koppelen, licentie, API-keys
- 📦 **Provisioning-ready** — cloud-init templates, per-VM provisioning (roadmap: automatisch bestelpad)
- 🔐 **IPMI/BMC-module** — uitsluitend privé/management-VLAN (publieke BMCs worden actief geweigerd)
- 🎫 **Licentiesysteem** — pay-per-node, installatiebinding (anti-piracy), heartbeat, admin-revoke
- 🔌 **REST-API** — `/api/v1/nodes`, `/api/v1/servers`, `/api/v1/servers/action`, `/api/v1/bmc/action` met `nlk_…` Bearer-keys
- 🛡️ **Security** — PBKDF2-210k, secrets-sealing, CSRF, HSTS/CSP, cookies HttpOnly

## Snelstart

```bash
# vereisten: Ubuntu 22.04+/Debian 12, 1 GB RAM, Docker
sudo NODELANE_PG_PW=<postgrespw> \
     NODELANE_LICENSE_SECRET=<lange-random-string> \
     NODELANE_SEAL_KEY=<lange-random-string> \
     ./install.sh

# eerste licentiekey aanmaken
sudo ./nodelane -dsn 'postgres://nodelane:<postgrespw>@127.0.0.1:5432/nodelane?sslmode=disable' \
     -role license -mk-license 1
```

Panel draait daarna op `:8091`, de license-server op `:8092`. Zet er je reverse proxy voor (of de meegeleverde systemd-units direct op een privé-netwerk).

## Licentie

IVB Manager wordt **verhuurd per actieve Proxmox-node** (€2,50 per node/maand). Eén sleutel = één installatie. Zie [LICENSE](LICENSE).

## Roadmap

- [ ] noVNC-console in de browser
- [ ] Resource-graphs (CPU/RAM/disk/net)
- [ ] Snapshots & PBS-backups
- [ ] IPAM (IP-adresbeheer)
- [ ] WHMCS/paymenter-koppeling
- [ ] Multi-tenant teams + auditlog-export
- [ ] Automatische provisioning-flow (bestel → VM)

## Support

Tickets en vragen: **[support@ivb-netwerk.nl](mailto:support@ivb-netwerk.nl)** · Licenties via [portal.ivb-netwerk.nl](https://portal.ivb-netwerk.nl)
