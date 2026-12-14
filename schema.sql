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
  description     TEXT NOT NULL DEFAULT "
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
  assigned_to     BIGINT REFERENCES customers(id) ON DELETE SET NULL,
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, node_id, vmid)
);
CREATE INDEX IF NOT EXISTS idx_servers_tenant ON servers(tenant_id);
CREATE INDEX IF NOT EXISTS idx_servers_node   ON servers(node_id);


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
