-- NodeLane schema v0.1 — PostgreSQL 14+

CREATE TABLE IF NOT EXISTS tenants (
  id              BIGSERIAL PRIMARY KEY,
  name            TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'active',          -- active|suspended
  plan            TEXT NOT NULL DEFAULT 'pay-per-node',
  price_per_node  NUMERIC(8,2) NOT NULL DEFAULT 2.50,
  currency        TEXT NOT NULL DEFAULT 'EUR',
  nodes_limit     INT NOT NULL DEFAULT 0,                   -- 0 = unlimited/licensed count
  instance_key    TEXT UNIQUE,
  license_status  TEXT NOT NULL DEFAULT 'pending',          -- pending|active|expired
  license_started_at TIMESTAMPTZ,
  paid_until      TIMESTAMPTZ,
  last_heartbeat  TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  description     TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS users (
  id              BIGSERIAL PRIMARY KEY,
  tenant_id       BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  email           TEXT NOT NULL,
  password_hash   TEXT NOT NULL,
  role            TEXT NOT NULL DEFAULT 'owner',            -- owner|admin|viewer
  last_login      TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, email)
);

CREATE TABLE IF NOT EXISTS sessions (
  token           TEXT PRIMARY KEY,
  user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  tenant_id       BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  role            TEXT NOT NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at      TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS nodes (
  id              BIGSERIAL PRIMARY KEY,
  tenant_id       BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name            TEXT NOT NULL,
  host            TEXT NOT NULL,
  node_type       TEXT NOT NULL DEFAULT 'proxmox',          -- proxmox|bmc
  token_id        TEXT,                                     -- PVE API token id
  secret          TEXT,                                     -- sealed at rest
  parent_server   TEXT,                                     -- for BMC: owning dedicated server
  bmc_user        TEXT,
  bmc_pass        TEXT,
  status          TEXT NOT NULL DEFAULT 'unknown',          -- online|offline|unknown
  core_count      INT NOT NULL DEFAULT 0,
  pve_version     TEXT,
  last_sync       TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, host)
);

CREATE TABLE IF NOT EXISTS customers (
  id              BIGSERIAL PRIMARY KEY,
  tenant_id       BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name            TEXT NOT NULL,
  email           TEXT,
  notes           TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS servers (
  pve_member text NOT NULL DEFAULT '',
  id              BIGSERIAL PRIMARY KEY,
  tenant_id       BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  node_id         BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  vmid            INT NOT NULL,
  name            TEXT,
  status          TEXT,
  cores           INT DEFAULT 0,
  memory_mb       INT DEFAULT 0,
  disk_gb         BIGINT DEFAULT 0,
  ip_address      TEXT,
  tags            TEXT NOT NULL DEFAULT '',
  rdns            TEXT NOT NULL DEFAULT '',
  assigned_to     BIGINT REFERENCES customers(id) ON DELETE SET NULL,
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, node_id, vmid)
);
CREATE INDEX IF NOT EXISTS idx_servers_tenant ON servers(tenant_id);
CREATE INDEX IF NOT EXISTS idx_servers_node   ON servers(node_id);



CREATE TABLE IF NOT EXISTS rdns_history (
  id          BIGSERIAL PRIMARY KEY,
  tenant_id   BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  server_id   BIGINT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  ip          TEXT NOT NULL,
  hostname    TEXT NOT NULL DEFAULT '',
  action      TEXT NOT NULL DEFAULT 'set',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_rdns_history_tenant ON rdns_history(tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS server_metrics (
  id           BIGSERIAL PRIMARY KEY,
  tenant_id    BIGINT NOT NULL,
  server_id    BIGINT NOT NULL,
  vmid         INT NOT NULL DEFAULT 0,
  cpu_pct      REAL NOT NULL DEFAULT 0,
  mem_pct      REAL NOT NULL DEFAULT 0,
  rx_bytes     BIGINT NOT NULL DEFAULT 0,
  tx_bytes     BIGINT NOT NULL DEFAULT 0,
  status       TEXT NOT NULL DEFAULT '',
  collected_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, server_id, collected_at)
);
CREATE INDEX IF NOT EXISTS idx_server_metrics_srv ON server_metrics(tenant_id, server_id, collected_at DESC);

CREATE TABLE IF NOT EXISTS api_keys (
  id              BIGSERIAL PRIMARY KEY,
  tenant_id       BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name            TEXT NOT NULL DEFAULT 'api-key',
  prefix          TEXT NOT NULL,
  key_hash        TEXT NOT NULL UNIQUE,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_used       TIMESTAMPTZ,
  revoked         BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE IF NOT EXISTS license_keys (
  id              BIGSERIAL PRIMARY KEY,
  key             TEXT NOT NULL UNIQUE,                     -- nl_lic_...
  tenant_id       BIGINT REFERENCES tenants(id) ON DELETE SET NULL,
  plan            TEXT NOT NULL DEFAULT 'pay-per-node',
  price_per_node  NUMERIC(8,2) NOT NULL DEFAULT 2.50,
  currency        TEXT NOT NULL DEFAULT 'EUR',
  max_nodes       INT NOT NULL DEFAULT 0,                   -- 0 = unlimited
  status          TEXT NOT NULL DEFAULT 'unassigned',       -- unassigned|active|revoked
  instance_key    TEXT,                                     -- HMAC-binding aan één installatie
  issued_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at      TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS license_events (
  id              BIGSERIAL PRIMARY KEY,
  key_id          BIGINT NOT NULL REFERENCES license_keys(id) ON DELETE CASCADE,
  instance_key    TEXT,
  event           TEXT NOT NULL,                            -- activate|heartbeat|deactivate|limit_bump
  nodes           INT NOT NULL DEFAULT 0,
  ip              TEXT,
  detail          TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS audit_log (
  id              BIGSERIAL PRIMARY KEY,
  tenant_id       BIGINT,
  user_id         BIGINT,
  action          TEXT NOT NULL,
  target          TEXT,
  detail          TEXT,
  ip              TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_audit_tenant ON audit_log(tenant_id, created_at DESC);
-- =====================================================================
-- IVB Manager klantportal (portal_*.go) — schema-aanvulling v0.2
-- Integreer dit blok in schema.sql (parent-integratie).
-- =====================================================================

-- vps: 1-op-1 koppeltabel tussen servers (PVE-sync) en het klantportaal.
CREATE TABLE IF NOT EXISTS vps (
  id          BIGSERIAL PRIMARY KEY,
  tenant_id   BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  node_id     BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  vmid        INT NOT NULL,
  name        TEXT,
  os          TEXT,
  status      TEXT,
  cores       INT DEFAULT 0,
  memory_mb   INT DEFAULT 0,
  disk_gb     BIGINT DEFAULT 0,
  ipv4        TEXT,
  server_id   BIGINT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, server_id)
);
CREATE INDEX IF NOT EXISTS idx_vps_tenant   ON vps(tenant_id);
CREATE INDEX IF NOT EXISTS idx_vps_customer ON vps(tenant_id, customer_id);

-- customers: portal-login-identiteit (extending bestaande customers-tabel).
-- Wachtwoord-hash-formaat: 'pbkdf2$210000$<salt>$<hash>' (base64.RawStdEncoding,
-- zelfde hashing-hulp als bestaande users).
ALTER TABLE customers
  ADD COLUMN IF NOT EXISTS password_hash TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS company       TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS status        TEXT NOT NULL DEFAULT 'active';
-- login-e-mails per tenant uniek voor portal-accounts (legacy klant-rijen zonder
-- wachtwoord worden niet geraakt door de partial index).
CREATE UNIQUE INDEX IF NOT EXISTS idx_customers_login_email
  ON customers (tenant_id, lower(email)) WHERE password_hash <> '';

-- portal-sessies: aparte sessies voor klantportaal-logins (cookie bevat
-- uitsluitend een random token; geen koppeling met users-sessions).
CREATE TABLE IF NOT EXISTS portal_sessions (
  token       TEXT PRIMARY KEY,
  tenant_id   BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_portal_sessions_tenant ON portal_sessions(tenant_id, customer_id);

-- portal-audit: actor, action, target, meta (JSON) + created_at.
-- write-hooks in portal_web.go bij power/reinstall/customer-mutaties.
CREATE TABLE IF NOT EXISTS portal_audit (
  id         BIGSERIAL PRIMARY KEY,
  tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  actor      TEXT NOT NULL,
  action     TEXT NOT NULL,
  target     TEXT NOT NULL DEFAULT '',
  meta       TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_portal_audit_tenant ON portal_audit(tenant_id, created_at DESC);
