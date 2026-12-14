/* IVB Manager UI 0.1.0 */
"use strict";
const $ = (s, el) => (el || document).querySelector(s);
const $$ = (s, el) => Array.from((el || document).querySelectorAll(s));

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
    <p class="sub">Beheer je Proxmox-cluster vanaf één strak dashboard.</p>
    <div class="feats">
      <div class="feat"><div class="ico">🖥️</div><div><b>Proxmox-koppeling</b><p>VM's, power-acties en sync per cluster-member.</p></div></div>
      <div class="feat"><div class="ico">⚡</div><div><b>REST-API</b><p>Koppel je eigen automatisering.</p></div></div>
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
    <p class="sub">Account → licentie → node koppelen.</p>
    <div class="feats">
      <div class="feat"><div class="ico">1️⃣</div><div><b>Account aanmaken</b><p>Direct toegang tot het panel.</p></div></div>
      <div class="feat"><div class="ico">2️⃣</div><div><b>Licentie activeren</b><p>€2,50 per node per maand.</p></div></div>
      <div class="feat"><div class="ico">3️⃣</div><div><b>Node koppelen</b><p>Proxmox-token invullen en sync draait.</p></div></div>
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
  const st = (x) => x.Status || x.status || "unknown";
  const run = s.filter((x) => st(x) === "running").length;
  const stop = s.filter((x) => st(x) === "stopped").length;
  return `
<div class="pagehead">
  <div><h1>Servers</h1><p class="ph-sub">Alle VM's in je cluster</p></div>
  <button class="sec" id="b-sync">⟳ Sync nu</button>
</div>
<div class="statrow">
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico">🖥️</span><span class="gs-lab">Totaal</span></div><b>${s.length}</b></div>
  <div class="glass-stat okglow"><div class="gs-top"><span class="gs-ico">●</span><span class="gs-lab">Running</span></div><b>${run}</b></div>
  <div class="glass-stat warnglow"><div class="gs-top"><span class="gs-ico">○</span><span class="gs-lab">Gestopt</span></div><b>${stop}</b></div>
</div>
<div class="card nopad"><div class="tscroll"><table>
<thead><tr><th>VMID</th><th>Naam</th><th>Node</th><th>Status</th><th class="th-act">Power</th></tr></thead>
<tbody>${s.map((x) => `
<tr data-id="${x.id}">
  <td class="mono">${x.vmid}</td>
  <td class="tdname">${esc(x.name)}</td>
  <td class="mut">${esc(x.pve_member || ("node " + x.node_id))}</td>
  <td>${pill(st(x))}</td>
  <td class="actions">
    <button class="mini" data-act="start" title="Start">▶</button>
    <button class="mini" data-act="stop" title="Stop">■</button>
    <button class="mini" data-act="reboot" title="Reboot">⟳</button>
    <button class="mini warnm" data-act="shutdown" title="Shutdown">⏻</button>
  </td>
</tr>`).join("") || `<tr><td colspan="5" class="empty">Geen servers — koppel een node en sync</td></tr>`}</tbody></table></div></div>`;
};

views.nodes = async () => {
  const d = await api("/api/nodes");
  const n = d.nodes || [];
  return `
<div class="pagehead"><div><h1>Nodes</h1><p class="ph-sub">Proxmox- en BMC-koppelingen</p></div></div>
<div class="card">
  <h2>＋ Node koppelen</h2>
  <form id="f-node" class="grid">
    <div><label>Naam</label><input name="name" required placeholder="pve03"></div>
    <div><label>Host (ip:8006)</label><input name="host" required placeholder="10.0.0.5:8006"></div>
    <div><label>Token ID (PVE)</label><input name="token_id" placeholder="root@pam!ivbmanager"></div>
    <div><label>Token Secret (PVE)</label><input name="secret" type="password" autocomplete="off"></div>
    <div class="span2"><button>＋ Node toevoegen</button>
    <span class="hint">🔒 Voor BMC/IPMI: geef bmc_user + bmc_pass (alleen privé-IP's; publieke BMC's worden geweigerd)</span></div>
  </form>
</div>
<div class="card nopad"><div class="tscroll"><table>
<thead><tr><th>Naam</th><th>Type</th><th>Host</th><th>Status</th><th>PVE-versie</th><th>Laatste sync</th></tr></thead>
<tbody>${n.map((x) => `
<tr><td class="tdname">${esc(x.name)}</td><td><span class="typechip">${esc(x.node_type)}</span></td><td class="mono">${esc(x.host)}</td>
<td>${pill(x.status)}</td><td class="mono">${esc(x.pve_version || "—")}</td><td class="mono mut">${esc(x.last_sync || "nog niet")}</td></tr>`).join("") || `<tr><td colspan="6" class="empty">Nog geen nodes gekoppeld</td></tr>`}</tbody></table></div></div>`;
};

views.licentie = async () => {
  const t = await api("/api/license/status").catch((e) => ({ error: e.message }));
  const active = (t.status === "active");
  return `
<div class="pagehead"><div><h1>Licentie</h1><p class="ph-sub">Je IVB Manager-abonnement</p></div></div>
<div class="statrow">
  <div class="glass-stat ${active ? "okglow" : "warnglow"}"><div class="gs-top"><span class="gs-ico">📄</span><span class="gs-lab">Status</span></div><b style="font-size:20px">${esc(t.status || "onbekend")}</b></div>
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico">🖧</span><span class="gs-lab">Nodes in gebruik</span></div><b>${esc(t.nodes_in_use ?? "—")}</b><span class="gs-foot">${t.nodes_limit ? "limiet " + esc(t.nodes_limit) : "onbeperkt"}</span></div>
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico">💶</span><span class="gs-lab">Tarief</span></div><b style="font-size:20px">€2,50</b><span class="gs-foot">per node/maand</span></div>
</div>
<div class="card">
  <h2>🔑 Licentiesleutel activeren</h2>
  <form id="f-lic" class="row">
    <input class="grow mono" name="key" placeholder="nl_lic_…" required>
    <button>Activeren</button>
  </form>
  <p class="hint">Sleutels koop je via <a href="https://portal.ivb-netwerk.nl" target="_blank" rel="noopener">portal.ivb-netwerk.nl</a></p>
</div>`;
};

views.apikeys = async () => {
  const d = await api("/api/keys").catch((e) => ({ keys: [], error: e.message }));
  const k = d.keys || [];
  const newkey = (() => { const k = sessionStorage.getItem("nl_newkey"); if (!k) return ""; sessionStorage.removeItem("nl_newkey"); return `
<div class="card newkey"><div><h2>🎉 Nieuwe API-key</h2><p class="hint">Kopieer hem nu — dit is de enige keer dat hij volledig zichtbaar is.</p><div class="keybox">${esc(k)}<button class="mini" id="b-cp">kopieer</button></div></div></div>`; })();
  return `
<div class="pagehead"><div><h1>API-keys</h1><p class="ph-sub">Toegang voor externe systemen</p></div></div>
${newkey}
<div class="card">
  <h2>＋ Nieuwe key genereren</h2>
  <form id="f-key" class="row"><input class="grow" name="name" placeholder="naam (bijv. whmcs, facturatie…)" required><button>Genereer</button></form>
</div>
<div class="card nopad"><div class="tscroll"><table>
<thead><tr><th>Prefix</th><th>Naam</th><th>Aangemaakt</th><th>Laatst gebruikt</th></tr></thead>
<tbody>${k.map((x) => `<tr><td class="mono">${esc(x.prefix || x.Prefix || "")}</td><td class="tdname">${esc(x.name || x.Name || "")}</td><td class="mono mut">${esc((x.created_at || x.CreatedAt || "—").slice(0,16).replace("T"," "))}</td><td class="mono mut">${esc((x.last_used || x.LastUsed || "—").slice(0,16).replace("T"," "))}</td></tr>`).join("") || `<tr><td colspan="4" class="empty">Nog geen API-keys</td></tr>`}</tbody></table></div></div>
<div class="card"><h2>📖 API-gebruik</h2>
<p class="hint">Stuur <span class="mono">Authorization: Bearer nlk_…</span> mee naar:</p>
<div class="endpointrow"><span class="typechip">GET</span><span class="mono">/api/v1/nodes</span><span class="typechip">GET</span><span class="mono">/api/v1/servers</span><span class="typechip">POST</span><span class="mono">/api/v1/servers/action</span><span class="typechip">POST</span><span class="mono">/api/v1/bmc/action</span></div>
</div>`;
};

views.instellingen = async () => {
  const d = await api("/api/settings").catch((e) => ({ error: e.message }));
  return `
<div class="pagehead"><div><h1>Instellingen</h1><p class="ph-sub">Bedrijfsprofiel van dit panel</p></div></div>
<div class="card">
  <h2>🏢 Bedrijfsprofiel</h2>
  <form id="f-set">
    <label class="f-label">Bedrijfsnaam</label>
    <input name="tenant_name" required value="${esc(d.tenant_name || "")}">
    <label class="f-label">Omschrijving</label>
    <textarea name="tenant_desc" rows="5" placeholder="Korte omschrijving van je hostingbedrijf…"></textarea>
    <button class="btn-big" style="margin-top:18px">💾 Opslaan</button>
  </form>
  <p class="hint">De omschrijving zichtbaar op jouw panel-omgeving (later ook op klantportalen).</p>
</div>`;
};


views.klanten = async () => {
  const d = await api("/api/admin/customers").catch(() => ({ customers: [] }));
  const vps = await api("/api/servers").catch(() => ({ servers: [] }));
  const rows = (d.customers || []).map((c) => `
    <tr data-cid="${c.id}">
      <td class="tdname">${esc(c.name || "")}<span class="mut">${esc(c.company || "")}</span></td>
      <td>${esc(c.email || "")}</td>
      <td>${pill(c.status || "active")}</td>
      <td>${(c.vps_count || 0)}</td>
      <td class="actions"><button class="mini warnm" data-delc="${c.id}" title="Verwijderen">🗑</button></td>
    </tr>`).join("");
  const opts = (vps.servers || []).map((v) => `<option value="${v.id}">${esc(v.name || ("vmid " + v.vmid))} — ${esc(v.node_name || "")}</option>`).join("");
  return `
<div class="pagehead"><div><h1>Klanten</h1><p class="ph-sub">Klantenbeheer — geef klanten toegang tot hun eigen VPS'en</p></div></div>
<div class="statrow">
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico">👥</span></div><div class="gs-lab">Klanten</div><div class="gs-num">${(d.customers || []).length}</div></div>
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico">🗂️</span></div><div class="gs-lab">VPS-record</div><div class="gs-num">${(vps.servers || []).length}</div></div>
</div>
<div class="card">
  <h2>👤 Klant toevoegen</h2>
  <form id="f-cust">
    <div class="grid2">
      <div><label class="f-label">Naam</label><input name="name" required placeholder="Naam klant"></div>
      <div><label class="f-label">E-mailadres</label><input name="email" type="email" required placeholder="klant@bedrijf.nl"></div>
    </div>
    <div class="grid2">
      <div><label class="f-label">Bedrijf (optioneel)</label><input name="company" placeholder="Bedrijfsnaam"></div>
      <div><label class="f-label">Wachtwoord</label><input name="password" type="password" required minlength="8" placeholder="min. 8 tekens"></div>
    </div>
    <button class="btn-big" style="margin-top:14px">➕ Klant aanmaken</button>
  </form>
</div>
<div class="card nopad">
  <div class="c-toolbar" style="justify-content:space-between;padding:14px 18px">
    <h2 style="margin:0">🗂️ Klanten</h2><span class="hint">Klanten loggen in via <b>#/portal</b></span>
  </div>
  <div class="tscroll"><table>
    <thead><tr><th>Klant</th><th>E-mail</th><th>Status</th><th>VPS</th><th></th></tr></thead>
    <tbody>${rows || `<tr><td colspan="5"><div class="empty">Nog geen klanten — voeg je eerste klant toe</div></td></tr>`}</tbody>
  </table></div>
</div>
<div class="card">
  <h2>🔗 VPS aan klant koppelen</h2>
  <form id="f-assign">
    <div class="grid2">
      <div><label class="f-label">VPS</label><select name="vps_id" required>${opts}</select></div>
      <div><label class="f-label">Klant</label><select name="customer_id" required>${(d.customers || []).map((c) => `<option value="${c.id}">${esc(c.name)} — ${esc(c.email)}</option>`).join("")}</select></div>
    </div>
    <button class="btn-big" style="margin-top:14px">🔗 Koppelen</button>
  </form>
</div>`;
};

views.portal = async () => {
  let sess = null;
  try { sess = await api("/api/portal/me"); } catch (e) { sess = null; }
  if (!sess || !sess.customer_id) {
    return `
<div class="auth">
  <div class="auth-form">
    <div class="auth-card">
      <h2>Klantportaal</h2>
      <p class="lead">Log in en beheer jouw servers.</p>
      <form id="f-plogin">
        <label class="f-label">E-mailadres</label>
        <input name="email" type="email" required placeholder="jij@bedrijf.nl">
        <label class="f-label">Wachtwoord</label>
        <input name="password" type="password" required placeholder="••••••••••">
        <button class="btn-big">Inloggen →</button>
      </form>
    </div>
  </div>
</div>`;
  }
  const d = await api("/api/portal/overview").catch((e) => ({ error: e.message }));
  if (d.error) return `<div class="card"><b class="mut">Fout:</b> ${esc(d.error)}</div>`;
  const cards = (d.vps || d.servers || []).map((v) => `
    <div class="card" data-pvps="${v.id}">
      <div class="row" style="display:flex;justify-content:space-between;align-items:center;gap:8px">
        <h2 style="margin:0">🖥️ ${esc(v.name || v.os || ("VPS " + (v.vmid || v.id)))}</h2>${pill(v.status || "onbekend")}
      </div>
      <div class="statrow" style="margin-top:12px">
        <div class="glass-stat"><div class="gs-lab">CPU</div><div class="gs-num">${v.cores || 1}<span class="mut" style="font-size:14px"> cores</span></div></div>
        <div class="glass-stat"><div class="gs-lab">RAM</div><div class="gs-num">${v.memory_gb || v.memory_mb || "—"}<span class="mut" style="font-size:14px">${v.memory_gb ? " GB" : " MB"}</span></div></div>
        <div class="glass-stat"><div class="gs-lab">Schijf</div><div class="gs-num">${v.disk_gb || "—"}<span class="mut" style="font-size:14px"> GB</span></div></div>
      </div>
      <p class="hint">🌍 ${esc(v.ipv4 || "geen IPv4 toegewezen")}</p>
      <div style="display:flex;gap:10px;flex-wrap:wrap" class="p-actions">
        <button class="sec" data-act="start">▶ Start</button>
        <button class="sec" data-act="stop">■ Stop</button>
        <button class="sec" data-act="restart">⟳ Herstart</button>
        <button class="sec warnm" data-act="reinstall">💾 Herinstallatie aanvragen</button>
      </div>
    </div>`).join("");
  return `
<div class="pagehead"><div><h1>Mijn servers</h1><p class="ph-sub">Welkom ${esc(sess.email || sess.name || "")}</p></div>
<button class="sec" id="b-pout">Uitloggen</button></div>
${cards || `<div class="empty">Nog geen servers toegewezen — je hoster koppelt ze voor je.</div>`}`;
};

/* ---------- router ---------- */
async function render() {
  const route = (location.hash.replace(/^#\//, "") || "servers").split("?")[0];
  document.body.classList.toggle("auth", !me || route === "registreer");
  if (!me) {
    if (route === "portal") { $("#view").innerHTML = await views.portal(); bindRoute("portal"); return; }
    if (route === "registreer") { $("#view").innerHTML = await views.registreer(); bindReg(); return; }
    $("#view").innerHTML = await views.login(); bindLogin(); return;
  }
  $$("#nav a, .c-nav a").forEach((a) => a.classList.toggle("on", a.getAttribute("href") === "#/" + route));
  $("#userinfo").innerHTML = `
    <div class="c-user">
      <span class="c-avatar">${esc((me.user && me.user.email || "u")[0].toUpperCase())}</span>
      <span class="c-user__meta">
        <span class="c-user__mail">${esc(me.user && me.user.email || "")}</span>
        ${me.tenant_name ? `<span class="c-user__plan">${esc(me.tenant_name)}</span>` : ""}
      </span>
      <button class="c-iconbtn" id="b-out" title="Uitloggen" aria-label="Uitloggen">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M15 12H5"/><path d="M9 8l-4 4 4 4"/><path d="M13 4h5v16h-5"/></svg>
      </button>
    </div>
    ${me.tenant_desc ? `<div class="c-tenantsub">${esc(me.tenant_desc)}</div>` : ""}
  `;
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
  if (route === "instellingen") {
    const ta = $("#f-set textarea");
    if (ta && !ta.value) ta.value = (me && me.tenant_desc) || "";
    $("#f-set").onsubmit = async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try {
        await api("/api/settings", { method: "POST", body: JSON.stringify({ tenant_name: f.get("tenant_name"), tenant_desc: f.get("tenant_desc") }) });
        toast("Instellingen opgeslagen", "ok"); render();
      } catch (err) { toast(err.message, "bad"); }
    };
  }
  if (route === "klanten") {
    $("#f-cust").onsubmit = async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try { await api("/api/admin/customers", { method: "POST", body: JSON.stringify({ name: f.get("name"), email: f.get("email"), company: f.get("company"), password: f.get("password") }) }); toast("Klant aangemaakt", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    };
    $$("#view [data-delc]").forEach((b) => b.onclick = async () => {
      if (!confirm("Klant verwijderen?")) return;
      try { await api("/api/admin/customers/" + b.dataset.delc, { method: "DELETE" }); toast("Klant verwijderd", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    });
    $("#f-assign").onsubmit = async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try { await api("/api/admin/vps", { method: "POST", body: JSON.stringify({ vps_id: Number(f.get("vps_id")), customer_id: Number(f.get("customer_id")) }) }); toast("VPS gekoppeld", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    };
  }
  if (route === "portal") {
    const pl = $("#f-plogin");
    if (pl) pl.onsubmit = async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try { await api("/api/portal/login", { method: "POST", body: JSON.stringify({ email: f.get("email"), password: f.get("password") }) }); toast("Welkom!", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    };
    const po = $("#b-pout");
    if (po) po.onclick = async () => { try { await api("/api/portal/logout", { method: "POST" }); } catch (e) {} render(); };
    $$("#view .p-actions button").forEach((b) => b.onclick = async () => {
      const id = b.closest("[data-pvps]").dataset.pvps;
      const act_ = b.dataset.act;
      try {
        if (act_ === "reinstall") { await api("/api/portal/reinstall", { method: "POST", body: JSON.stringify({ vps_id: Number(id) }) }); toast("Herinstallatie aangevraagd", "ok"); }
        else { await api("/api/portal/power", { method: "POST", body: JSON.stringify({ vps_id: Number(id), action: act_ }) }); toast(act_ + " uitgevoerd", "ok"); }
        render();
      } catch (err) { toast(err.message, "bad"); }
    });
  }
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
    const c = $("#b-cp");
    if (c) c.onclick = () => { navigator.clipboard.writeText(c.parentElement.textContent.replace("kopieer","")).then(() => toast("Gekopieerd!", "ok")).catch(() => {}); };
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
