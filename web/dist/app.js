/* IVB Manager UI 0.1.0 */
"use strict";
const $ = (s, el) => (el || document).querySelector(s);

function toast(msg, kind) {
  const t = document.createElement("div");
  t.className = "toast " + (kind || "");
  t.textContent = msg;
  $("#toast").appendChild(t);
  setTimeout(() => t.remove(), 4200);
}

let csrf = "";
async function sha256hex(str) {
  const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(str));
  return Array.from(new Uint8Array(buf)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function api(path, opts) {
  opts = opts || {};
  const h = Object.assign({}, opts.headers || {});
  if (opts.method && opts.method !== "GET" && csrf) h["X-NL-CSRF"] = csrf;
  if (opts.body) h["Content-Type"] = "application/json";
  const r = await fetch(path, { method: opts.method || "GET", headers: h, body: opts.body, credentials: "same-origin" });
  let d = null;
  try { d = await r.json(); } catch (e) {}
  if (!r.ok) throw new Error((d && d.error) || "HTTP " + r.status);
  return d;
}

let me = null;
async function loadCSRFAndMe() {
  try {
    me = await api("/api/auth/me");
  } catch (e) { me = null; }
  return me;
}

const esc = (s) => String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const pill = (s) => `<span class="pill ${esc(s)}">${esc(s)}</span>`;
const LOGO = `<svg viewBox="0 0 32 32" fill="none" xmlns="http://www.w3.org/2000/svg"><rect x="2" y="2" width="28" height="28" rx="8" fill="url(#lg1)"/><path d="M9 16.5 13.5 21 23 11.5" stroke="#fff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/><defs><linearGradient id="lg1" x1="2" y1="2" x2="30" y2="30"><stop stop-color="#5B8CFF"/><stop offset="1" stop-color="#8A5CFF"/></linearGradient></defs></svg>`;

/* ---------- views ---------- */
const views = {};

views.login = async () => `
<div class="auth">
  <div class="auth-brand">
    <div class="auth-logo">${LOGO} IVB Manager</div>
    <h1>Jouw hosting.<br><em>Professioneel geregeld.</em></h1>
    <p class="sub">Beheer je Proxmox-cluster, provision VPS'en en verkoop hosting — vanaf één strak dashboard.</p>
    <div class="feats">
      <div class="feat"><div class="ico">🖥️</div><div><b>Proxmox-integratie</b><p>Realtime sync, power-acties en provisioning per cluster-member.</p></div></div>
      <div class="feat"><div class="ico">🔐</div><div><b>Solid beveiligd</b><p>PBKDF2-hashing, secrets-sealing en CSRF-bescherming standaard aan.</p></div></div>
      <div class="feat"><div class="ico">⚡</div><div><b>REST-API</b><p>Koppel je facturatie of automatisering via Bearer-keys.</p></div></div>
    </div>
  </div>
  <div class="auth-form">
    <div class="auth-card">
      <h2>Welkom terug</h2>
      <p class="lead">Log in om je panel te beheren.</p>
      <form id="f-login">
        <label class="f-label">E-mailadres</label>
        <input name="email" type="email" required autofocus placeholder="jij@bedrijf.nl">
        <label class="f-label">Wachtwoord</label>
        <input name="password" type="password" required placeholder="••••••••••">
        <button class="btn-big">Inloggen →</button>
        <p class="auth-alt">Nog geen account? <a href="#/registreer">Registreer gratis</a></p>
      </form>
    </div>
  </div>
</div>`;

views.registreer = async () => `
<div class="auth">
  <div class="auth-brand">
    <div class="auth-logo">${LOGO} IVB Manager</div>
    <h1>Start in <em>2 minuten.</em></h1>
    <p class="sub">Maak je account, activeer je licentiesleutel en koppel je eerste Proxmox-node.</p>
    <div class="feats">
      <div class="feat"><div class="ico">1️⃣</div><div><b>Account aanmaken</b><p>Gratis, direct toegang tot het volledige panel.</p></div></div>
      <div class="feat"><div class="ico">2️⃣</div><div><b>Licentie activeren</b><p>€2,50 per node per maand — maandelijks opzegbaar.</p></div></div>
      <div class="feat"><div class="ico">3️⃣</div><div><b>Node koppelen</b><p>Proxmox-token invullen en je VM's verschijnen vanzelf.</p></div></div>
    </div>
  </div>
  <div class="auth-form">
    <div class="auth-card">
      <h2>Account aanmaken</h2>
      <p class="lead">Direct starten met je eigen hostingbedrijf.</p>
      <form id="f-reg">
        <label class="f-label">Bedrijfsnaam</label>
        <input name="company" required placeholder="Mijn Hosting B.V.">
        <label class="f-label">E-mailadres</label>
        <input name="email" type="email" required placeholder="jij@bedrijf.nl">
        <label class="f-label">Wachtwoord <span style="color:var(--mut2);font-weight:500">(min. 10 tekens)</span></label>
        <input name="password" type="password" minlength="10" required placeholder="••••••••••••">
        <button class="btn-big">Account aanmaken →</button>
        <p class="auth-alt">Al een account? <a href="#/login">Inloggen</a></p>
      </form>
    </div>
  </div>
</div>`;

views.servers = async () => {
  const d = await api("/api/servers");
  const s = d.servers || [];
  const run = s.filter((x) => x.status === "running").length;
  return `
<h1>Servers <span class="mut">(${s.length})</span></h1>
<div class="card"><div class="row">
  <span class="stat"><b>${run}</b>running</span>
  <span class="stat"><b>${s.length - run}</b>gestopt/overig</span>
  <div class="grow"></div>
  <button class="sec" id="b-sync">⟳ Sync nu</button>
</div></div>
<div class="card" style="padding:0"><table>
<thead><tr><th>VMID</th><th>Naam</th><th>Node</th><th>Status</th><th>Acties</th></tr></thead>
<tbody>${s.map((x) => `
<tr data-id="${x.id}">
  <td class="mono">${x.vmid}</td>
  <td>${esc(x.name)}</td>
  <td class="mut">${esc(x.pve_member || ("node " + x.node_id))}</td>
  <td>${pill(x.Status)}</td>
  <td class="actions">
    <button class="sec" data-act="start">▶ start</button>
    <button class="sec" data-act="stop">■ stop</button>
    <button class="sec" data-act="reboot">⟳ reboot</button>
    <button class="warn" data-act="shutdown">⏻ shutdown</button>
  </td>
</tr>`).join("")}</tbody></table></div>`;
};

views.nodes = async () => {
  const d = await api("/api/nodes");
  const n = d.nodes || [];
  return `
<h1>Nodes</h1>
<div class="card">
  <h2>Node koppelen</h2>
  <form id="f-node" class="grid">
    <div><label>Naam</label><input name="name" required placeholder="pve03"></div>
    <div><label>Host (ip:8006)</label><input name="host" required placeholder="10.0.0.5:8006"></div>
    <div><label>Token ID (PVE)</label><input name="token_id" placeholder="root@pam!nodelane"></div>
    <div><label>Token Secret (PVE)</label><input name="secret" type="password" autocomplete="off"></div>
    <div style="grid-column:1/3"><button>Node toevoegen</button>
    <span class="mut" style="margin-left:10px">Voor BMC/IPMI: geef bmc_user + bmc_pass (BMC moet privé-IP/DNS zijn)</span></div>
  </form>
</div>
<div class="card" style="padding:0"><table>
<thead><tr><th>Naam</th><th>Type</th><th>Host</th><th>Status</th><th>Versions</th><th>Laatste sync</th></tr></thead>
<tbody>${n.map((x) => `
<tr><td>${esc(x.name)}</td><td class="mut">${esc(x.node_type)}</td><td class="mono">${esc(x.host)}</td>
<td>${pill(x.status)}</td><td class="mono">${esc(x.pve_version || "—")}</td><td class="mono">${esc(x.last_sync || "—")}</td></tr>`).join("")}</tbody></table></div>`;
};

views.licentie = async () => {
  const t = await api("/api/license/status").catch((e) => ({ error: e.message }));
  return `
<h1>Licentie</h1>
<div class="card"><div class="kv">
  <div class="mut">Status</div><div>${pill(t.status || "onbekend")}</div>
  <div class="mut">Nodes in gebruik</div><div>${esc(t.nodes_in_use ?? "—")}${t.nodes_limit ? " / " + esc(t.nodes_limit) : " (onbeperkt)"}</div>
</div></div>
<div class="card">
  <h2>Licentiesleutel activeren</h2>
  <form id="f-lic" class="row">
    <input class="grow mono" name="key" placeholder="nl_lic_…" required>
    <button>Activeren</button>
  </form>
</div>`;
};

views.apikeys = async () => {
  const d = await api("/api/keys").catch((e) => ({ keys: [], error: e.message }));
  const k = d.keys || [];
  return `
<h1>API-keys</h1>
<div class="card">
  <h2>Nieuwe key</h2>
  <form id="f-key" class="row"><input class="grow" name="name" placeholder="naam (bijv. whmcs)" required><button>Genereer</button></form>
  ${(() => { const k = sessionStorage.getItem("nl_newkey"); if (k) { sessionStorage.removeItem("nl_newkey"); return `<p>Nieuwe key (één keer zichtbaar): <span class="mono">${esc(k)}</span></p>`; } return ""; })()}
</div>
<div class="card" style="padding:0"><table>
<thead><tr><th>Prefix</th><th>Naam</th><th>Aangemaakt</th><th>Laatst gebruikt</th></tr></thead>
<tbody>${k.map((x) => `<tr><td class="mono">${esc(x.prefix || x.Prefix || "")}</td><td>${esc(x.name || x.Name || "")}</td><td class="mono">${esc(x.created_at || x.CreatedAt || "—")}</td><td class="mono">${esc(x.last_used || x.LastUsed || "—")}</td></tr>`).join("")}</tbody></table></div>
<div class="card"><p class="mut">Gebruik: <span class="mono">Authorization: Bearer nlk_…</span> op <span class="mono">/api/v1/nodes</span>, <span class="mono">/api/v1/servers</span>, <span class="mono">/api/v1/servers/action</span>, <span class="mono">/api/v1/bmc/action</span></p></div>`;
};

/* ---------- router ---------- */
async function render() {
  const route = (location.hash.replace(/^#\//, "") || "servers").split("?")[0];
  document.body.classList.toggle("auth", !me || route === "registreer");
  if (!me) {
    if (route === "registreer") { $("#view").innerHTML = await views.registreer(); bindReg(); return; }
    $("#view").innerHTML = await views.login(); bindLogin(); return;
  }
  $$("#nav a").forEach((a) => a.classList.toggle("on", a.getAttribute("href") === "#/" + route));
  $("#userinfo").innerHTML = `<span class="chip"><span class="dot"></span>${esc(me.user && me.user.email || "")}</span> <button class="sec" id="b-out">Uitloggen</button>`;
  $("#b-out").onclick = async () => { await api("/api/auth/logout", { method: "POST" }); me = null; csrf = ""; location.hash = "#/login"; render(); };
  const v = views[route] || views.servers;
  $("#view").innerHTML = `<div class="card center">Laden…</div>`;
  try { $("#view").innerHTML = await v(); bindRoute(route); }
  catch (e) { $("#view").innerHTML = `<div class="card"><b class="mut">Fout:</b> ${esc(e.message)}</div>`; }
}

function bindLogin() {
  $("#f-login").onsubmit = async (e) => {
    e.preventDefault();
    const f = new FormData(e.target);
    try {
      const r = await api("/api/auth/login", { method: "POST", body: JSON.stringify({ email: f.get("email"), password: f.get("password") }) });
      me = await api("/api/auth/me").catch(() => null);
      csrf = r.csrf || "";
      location.hash = "#/servers"; render();
    } catch (err) { toast(err.message, "bad"); }
  };
}
function bindReg() {
  $("#f-reg").onsubmit = async (e) => {
    e.preventDefault();
    const f = new FormData(e.target);
    try {
      const r = await api("/api/auth/register", { method: "POST", body: JSON.stringify({ company: f.get("company"), email: f.get("email"), password: f.get("password") }) });
      csrf = r.csrf || (await api("/api/auth/me").catch(() => ({}))) || "";
      me = await api("/api/auth/me").catch(() => null);
      if (me) { toast("Welkom bij IVB Manager!", "ok"); location.hash = "#/licentie"; render(); }
      else { toast("Account aangemaakt — log in", "ok"); location.hash = "#/login"; render(); }
    } catch (err) { toast(err.message, "bad"); }
  };
}
function act(id, a) {
  return api("/api/servers/action", { method: "POST", body: JSON.stringify({ server_id: id, action: a }) })
    .then((r) => { toast(`${a} ok (vmid ${r.vmid})`, "ok"); render(); })
    .catch((e) => toast(e.message, "bad"));
}
function bindServers() {
  $("#b-sync").onclick = () => syncAll();
  $$("#view tbody tr").forEach((tr) => {
    $$(".actions button", tr).forEach((b) => b.onclick = () => act(tr.dataset.id, b.dataset.act));
  });
}
async function syncAll() {
  const d = await api("/api/nodes");
  for (const n of d.nodes || []) {
    if (n.node_type !== "proxmox") continue;
    try { const r = await api("/api/nodes/sync", { method: "POST", body: JSON.stringify({ node_id: n.id }) }); toast(`sync ${r.node}: ${r.vms_inserted} nieuw, ${r.vms_updated} bijgewerkt`, "ok"); }
    catch (e) { toast(`sync ${n.name}: ${e.message}`, "bad"); }
  }
  render();
}
function bindRoute(route) {
  if (route === "servers") bindServers();
  if (route === "nodes") {
    $("#f-node").onsubmit = async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try {
        await api("/api/nodes", { method: "POST", body: JSON.stringify({ name: f.get("name"), host: f.get("host"), token_id: f.get("token_id"), secret: f.get("secret"), bmc_user: f.get("bmc_user") || "", bmc_pass: f.get("bmc_pass") || "" }) });
        toast("Node toegevoegd", "ok"); render();
      } catch (err) { toast(err.message, "bad"); }
    };
  }
  if (route === "licentie") {
    $("#f-lic").onsubmit = async (e) => {
      e.preventDefault();
      try { await api("/lic/activate", { method: "POST", body: JSON.stringify({ license_key: new FormData(e.target).get("key") }) }); toast("Licentie geactiveerd", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    };
  }
  if (route === "apikeys") {
    $("#f-key").onsubmit = async (e) => {
      e.preventDefault();
      try { await api("/api/keys", { method: "POST", body: JSON.stringify({ name: new FormData(e.target).get("name") }) }); toast("API-key aangemaakt", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    };
  }
}

/* ---------- boot ---------- */
function paintLogo() {
  const l = document.getElementById("lg");
  if (l) l.innerHTML = LOGO_TEXT + " IVB Manager";
}
const LOGO_TEXT = `<svg viewBox="0 0 32 32" fill="none" xmlns="http://www.w3.org/2000/svg"><rect x="2" y="2" width="28" height="28" rx="8" fill="url(#lg2)"/><path d="M9 16.5 13.5 21 23 11.5" stroke="#fff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/><defs><linearGradient id="lg2" x1="2" y1="2" x2="30" y2="30"><stop stop-color="#5B8CFF"/><stop offset="1" stop-color="#8A5CFF"/></linearGradient></defs></svg>`;
window.addEventListener("hashchange", () => { paintLogo(); render(); });
(async () => {
  await loadCSRFAndMe();
  paintLogo();
  render();
})();
