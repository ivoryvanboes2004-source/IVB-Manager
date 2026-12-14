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
