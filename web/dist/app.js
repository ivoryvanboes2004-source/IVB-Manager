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

views.dashboard = async () => {
  const d = await api("/api/dashboard").catch(() => ({ stats: null }));
  const t = d.stats || {};
  const srv = await api("/api/servers").catch(() => ({ servers: [] }));
  const top = (srv.servers || []).slice(0, 5);
  return `
<div class="pagehead">
  <div><h1>Dashboard</h1><p class="ph-sub">Live overzicht van je cluster</p></div>
</div>
<div class="statrow">
  <div class="glass-stat okglow"><div class="gs-top"><span class="gs-ico gs-svgwrap"><svg class="gs-svg" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/></svg></span><span class="gs-lab">VPS actief</span></div><b>${t.running ?? 0}<span style="font-size:13px;color:var(--mut2);font-weight:600"> / ${t.servers ?? 0}</span></b></div>
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico gs-svgwrap"><svg class="gs-svg" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 1.5V4M15 1.5V4M9 20v2.5M15 20v2.5M1.5 9H4M1.5 15H4M20 9h2.5M20 15h2.5"/></svg></span><span class="gs-lab">vCPU</span></div><b>${t.cores ?? 0}</b></div>
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico gs-svgwrap"><svg class="gs-svg" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="7" width="18" height="10" rx="2"/><path d="M7 7V4.5M11 7V4.5M15 7V4.5M19 7V4.5"/><path d="M7 13.5h.01M10.5 13.5h.01M14 13.5h.01"/></svg></span><span class="gs-lab">RAM</span></div><b>${t.memory_gb ?? 0}<span style="font-size:14px;color:var(--mut2);font-weight:600"> GB</span></b></div>
  <div class="glass-stat"><div class="gs-top"><span class="gs-ico gs-svgwrap"><svg class="gs-svg" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M22 12H2"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/><path d="M6 16h.01M10 16h.01"/></svg></span><span class="gs-lab">Disk</span></div><b>${t.disk_gb ?? 0}<span style="font-size:14px;color:var(--mut2);font-weight:600"> GB</span></b></div>
</div>
<div class="grid2 dash-grid">
  <div class="card">
    <h2>Node-status</h2>
    <div class="kv-row"><span class="mut kv-ico"><svg class="gs-svg" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3.5" y="3.5" width="9" height="9" rx="2"/><rect x="11.5" y="11.5" width="9" height="9" rx="2"/><path d="M13.5 6.5H18M6.5 13.5V18"/></svg></span><span class="mut">Nodes online</span><b>${t.nodes_online ?? 0} / ${t.nodes ?? 0}</b></div>
    <div class="kv-row"><span class="mut">Klanten</span><b>${t.customers ?? 0}</b></div>
    <a class="c-btn sec sm" href="#/nodes" style="margin-top:10px">Nodes beheren →</a>
  </div>
  <div class="card">
    <h2>Recente machines</h2>
    ${(top.length ? top.map((x) => `<div class="kv-row"><span>${esc(x.name || "vm-" + x.vmid)}</span>${pill(x.Status || x.status || "unknown")}</div>`).join("") : `<p class="hint">Nog geen machines gesynced.</p>`)}
    <a class="c-btn sec sm" href="#/servers" style="margin-top:10px">Alle servers →</a>
  </div>
</div>`;
};

let vpsQ="",vpsSt="all",vpsSort="default",totalVps=0;
const netTag = (x) => {
  const t = String(x.tags || "").trim();
  if (!t) return "";
  const m = String(x.tags || "").match(/\b\d{1,3}(?:\.\d{1,3}){3}\b/);
  return m ? m[0] : "";
};
const SP_CPU='<svg class="sp-i" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 1.5V4M15 1.5V4M9 20v2.5M15 20v2.5M1.5 9H4M1.5 15H4M20 9h2.5M20 15h2.5"/></svg>';
const SP_RAM='<svg class="sp-i" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="7" width="18" height="10" rx="2"/><path d="M7 7V4.5M11 7V4.5M15 7V4.5M19 7V4.5"/><path d="M7 13.5h.01M10.5 13.5h.01M14 13.5h.01"/></svg>';
const SP_DISK='<svg class="sp-i" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M22 12H2"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/><path d="M6 16h.01M10 16h.01"/></svg>';
const SP_NET='<svg class="sp-i" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="13.5" width="6" height="6" rx="1.5"/><rect x="15.5" y="13.5" width="6" height="6" rx="1.5"/><path d="M5.5 13.5V9M18.5 13.5V9M8.5 8.5h7M5.5 9h3V6.5h7V9h3"/></svg>';
function applyVpsSort(){
  const g=$("#vps-grid"); if(!g) return;
  const cards=[...g.querySelectorAll(".srv-card")];
  const cmp={
    name:(a,b)=>a.dataset.name.localeCompare(b.dataset.name),
    name_desc:(a,b)=>b.dataset.name.localeCompare(a.dataset.name),
    ip:(a,b)=>(a.dataset.ip||"~").localeCompare(b.dataset.ip||"~"),
    cores:(a,b)=>(+b.dataset.cores)-(+a.dataset.cores)||a.dataset.name.localeCompare(b.dataset.name),
    mem:(a,b)=>(+b.dataset.mem)-(+a.dataset.mem)||a.dataset.name.localeCompare(b.dataset.name),
    disk:(a,b)=>(+b.dataset.disk)-(+a.dataset.disk)||a.dataset.name.localeCompare(b.dataset.name),
  }[vpsSort];
  if(!cmp) return;
  cards.sort(cmp).forEach(c=>g.appendChild(c));
}
function applyVps(){
  const g=$("#vps-grid"); if(!g) return;
  let vis=0;
  g.querySelectorAll(".srv-card").forEach((c)=>{
    const okSt=(vpsSt==="all")||(vpsSt==="ip"?!!c.dataset.ip:c.dataset.st===vpsSt);
    const okQ=!vpsQ||c.dataset.search.includes(vpsQ);
    const show=okSt&&okQ; c.style.display=show?"":"none"; if(show) vis++;
  });
  const n=$("#vps-none"); if(n) n.style.display=vis?"none":"";
  const cc=$("#vps-count"); if(cc) cc.textContent=`${vis} van ${totalVps}`;
}
views.servers = async () => {
  const d = await api("/api/servers");
  const s = d.servers || [];
  totalVps = s.length;
  const st = (x) => x.Status || x.status || "unknown";
  const run = s.filter((x) => st(x) === "running").length;
  const stop = s.filter((x) => st(x) === "stopped").length;
  const wip = s.filter((x) => x.ip_address || netTag(x)).length;
  const memGB = (x) => x.MemoryMB || x.memory_mb || 0;
  let jobs = [];
  let plans = [];
  try { jobs = (await api("/api/vps/jobs")).jobs || []; } catch {}
  try { plans = (await api("/api/vps/plans")).plans || []; } catch {}
  let accs = [];
  let pricing = { per_core: 1.5, per_gb_ram: 1, per_gb_disk: 0.15, per_ip: 1.5 };
  try { accs = (await api("/api/cloud/accounts")).accounts || []; } catch {}
  try { pricing = await api("/api/cloud/pricing"); } catch {}
  window.__pricing = pricing;
  window.__cloudaccs = accs;
  const jpill = (st) => `<span class="pill ${st === "done" ? "running" : st === "failed" ? "stopped" : "installing"}">${esc(st)}</span>`;
  const jobsHtml = jobs.length ? `
<div class="card" style="margin-top:16px">
  <h2>Provisioning-jobs</h2>
  ${jobs.map((j) => `<div class="kv-row"><span class="mono">#${j.id} ${esc(j.job_type)}${j.server_id ? ` · server ${j.server_id}` : ""}</span><span style="flex:1"><div style="height:5px;background:var(--mut);border-radius:3px;overflow:hidden"><div style="width:${j.progress||0}%;height:100%;background:var(--acc)"></div></div><span class="mut2" style="font-size:11px">${esc(j.message||"")}</span></span>${jpill(j.status)}</div>`).join("")}
</div>` : "";

  const cloudHtml = `
<div class="card" style="margin-top:16px">
  <h2>Cloud-accounts</h2>
  <p class="hint">Virtualizor-stijl: geeft een klant limieten (vCPU, RAM, disk, IP's). De klant maakt binnen die limieten zelf VPS'en aan en verdeelt zijn resources.</p>
  ${accs.length ? accs.map((a) => {
    const p = (v, m) => Math.min(100, m > 0 ? Math.round(v / m * 100) : 0);
    const bar = (v, m, lab) => `<div class="cloudbar"><span class="mut2" style="font-size:11px;width:52px">${lab}</span><div style="flex:1;height:6px;background:var(--mut);border-radius:3px;overflow:hidden"><div style="width:${p(v,m)}%;height:100%;background:${p(v,m) >= 100 ? "var(--warn)" : "var(--acc)"}"></div></div><span class="mono" style="font-size:11px;width:120px;text-align:right">${v} / ${m}${lab === "RAM" ? " MB" : lab === "Disk" ? " GB" : ""}</span></div>`;
    return `<div class="cloudacc" data-acc="${a.id}">
      <div class="kv-row"><span><b>${esc(a.customer_name)}</b> <span class="mut2" style="font-size:12px">· ${a.vm_count} VPS · ${esc(a.note || "")}</span></span>
        <span style="display:flex;gap:6px">
          <button class="mini" data-accedit="${a.id}">✎ Limieten</button>
          <button class="mini warnm" data-accdel="${a.id}">✕</button>
        </span></div>
      ${bar(a.used_cores, a.max_cores, "CPU")}
      ${bar(a.used_mem_mb, a.max_mem_mb, "RAM")}
      ${bar(a.used_disk_gb, a.max_disk_gb, "Disk")}
      ${bar(a.used_ips, a.max_ips, "IP's")}
    </div>`;
  }).join("") : `<p class="hint">Nog geen cloud-accounts.</p>`}
  <div style="display:grid;grid-template-columns:1.4fr 70px 90px 80px 70px 1fr auto;gap:6px;margin-top:10px;align-items:center">
    <select id="ca-cust" class="inp">${(await api("/api/admin/customers").catch(() => ({ customers: [] }))).customers.map((c) => `<option value="${c.id}">${esc(c.name || c.email)}</option>`).join("")}</select>
    <input id="ca-cores" class="inp" type="number" min="1" placeholder="vCPU">
    <input id="ca-mem" class="inp" type="number" min="512" placeholder="RAM MB">
    <input id="ca-disk" class="inp" type="number" min="10" placeholder="Disk GB">
    <input id="ca-ips" class="inp" type="number" min="0" placeholder="IP's">
    <input id="ca-note" class="inp" placeholder="Notitie (optioneel)">
    <button class="c-btn sec" id="ca-add">+ Account</button>
  </div>
</div>`;

  const eurA = (x) => "€" + Number(x).toFixed(2).replace(".", ",");
  const plansHtml = `
<div class="card" style="margin-top:16px">
  <h2>💶 Eénheidsprijzen cloud (betalen naar rato)</h2>
  <p class="hint">Klanten betalen per VPS: prijs = vCPU × tarief + GB RAM × tarief + GB disk × tarief + (IP × tarief). Wordt automatisch per VPS berekend en op de server vastgelegd.</p>
  <div style="display:grid;grid-template-columns:repeat(5,1fr) auto;gap:6px;align-items:center">
    <div><label class="mut2" style="font-size:11px">€ / vCPU</label><input id="cp-core" class="inp" type="number" step="0.01" min="0" value="${pricing.per_core}"></div>
    <div><label class="mut2" style="font-size:11px">€ / GB RAM</label><input id="cp-ram" class="inp" type="number" step="0.01" min="0" value="${pricing.per_gb_ram}"></div>
    <div><label class="mut2" style="font-size:11px">€ / GB disk</label><input id="cp-disk" class="inp" type="number" step="0.01" min="0" value="${pricing.per_gb_disk}"></div>
    <div><label class="mut2" style="font-size:11px">€ / IP</label><input id="cp-ip" class="inp" type="number" step="0.01" min="0" value="${pricing.per_ip}"></div>
    <div style="align-self:end"><button class="c-btn sec" id="cp-save">Opslaan</button></div>
    <div class="mut2" style="font-size:11px">bestaande cloud-VM's worden opnieuw berekend</div>
  </div>
  <div id="cp-preview" class="hint" style="margin-top:6px">Voorbeeld: 2 vCPU · 4 GB RAM · 40 GB · 1 IP = <b>€${(2*pricing.per_core + (4096/1024)*pricing.per_gb_ram + 40*pricing.per_gb_disk + pricing.per_ip).toFixed(2).replace(".", ",")}/mnd</b></div>
</div>
<div class="card" style="margin-top:16px">
  <h2>VPS-pakketten</h2>
  ${plans.length ? plans.map((pl) => `<div class="kv-row"><span>${esc(pl.name)} <span class="mut2" style="font-size:12px">(${pl.cores} vCPU · ${pl.memory_mb} MB · ${pl.disk_gb} GB · €${Number(pl.price_eur).toFixed(2)}/mnd)</span></span><button class="mini warnm" data-plandel="${pl.id}" title="Verwijderen">✕</button></div>`).join("") : `<p class="hint">Nog geen pakketten.</p>`}
  <div style="display:grid;grid-template-columns:1fr 70px 90px 80px 80px auto;gap:6px;margin-top:8px">
    <input id="pl-name" class="inp" placeholder="Naam (bijv. Basic)">
    <input id="pl-cores" class="inp" type="number" min="1" placeholder="vCPU">
    <input id="pl-mem" class="inp" type="number" min="128" placeholder="RAM MB">
    <input id="pl-disk" class="inp" type="number" min="5" placeholder="Disk GB">
    <input id="pl-price" class="inp" type="number" step="0.01" min="0" placeholder="€/mnd">
    <button class="c-btn sec" id="pl-add">+ Pakket</button>
  </div>
</div>`;
  return `
<div class="pagehead">
  <div><h1>VPS-overzicht</h1><p class="ph-sub">${s.length} virtuele servers · ${run} actief · ${wip} met IP · beheer en power-handelingen</p></div>
  <div style="display:flex;gap:10px">
    <a class="c-btn sec" href="#/cloud">+ Cloud VPS bouwen →</a>
    <button class="c-btn sec" id="b-sync"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M20 11a8 8 0 1 0-2.34 5.66"/><path d="M20 5v6h-6"/></svg> Sync nu</button>
  </div>
<a href="#/cloud" class="mut2" style="font-size:11px;display:block;text-align:center;margin-top:10px">Cloud-VPS bouwen, accounts en prijzen → #/cloud</a>
<div class="vps-toolbar">
  <div class="vps-search"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg><input id="vps-q" type="text" placeholder="Zoek op naam, VMID, IP of node…" autocomplete="off"><span class="vps-count" id="vps-count">${s.length} van ${s.length}</span></div>
  <div class="vps-chips">
    <button class="vps-chip on" data-st="all">Alle ${s.length}</button>
    <button class="vps-chip" data-st="running">Actief ${run}</button>
    <button class="vps-chip" data-st="stopped">Gestopt ${stop}</button>
    <button class="vps-chip" data-st="ip">Met IP ${wip}</button>
  </div>
  <select id="vps-sort" class="vps-sel">
    <option value="default">Standaard (node/VMID)</option>
    <option value="name">Naam A–Z</option>
    <option value="name_desc">Naam Z–A</option>
    <option value="cores">Meeste vCPU</option>
    <option value="mem">Meeste RAM</option>
    <option value="disk">Meeste disk</option>
    <option value="ip">IP-adres</option>
  </select>
</div>
<div class="srv-grid" id="vps-grid">
${s.map((x) => {
  const on = st(x) === "running";
  const ip = x.ip_address || netTag(x);
  const nm = (x.name || "vm-"+x.vmid);
  const search = (nm+" "+x.vmid+" "+ip+" "+(x.pve_member||("node "+x.node_id))).toLowerCase();
  return `
  <div class="srv-card${on ? " is-on" : ""}" data-id="${x.id}" data-open="${x.id}" data-name="${esc(nm.toLowerCase())}" data-st="${esc(st(x))}" data-ip="${esc(ip)}" data-cores="${x.cores||0}" data-mem="${memGB(x)||0}" data-disk="${x.disk_gb||0}" data-search="${esc(search)}">
    <div class="srv-head">
      <span class="srv-dot.${on ? "on" : "off"}"></span>
      <div class="srv-name">${esc(x.name || "vm-" + x.vmid)}<span class="srv-node">${esc(x.pve_member || ("node " + x.node_id))} · VMID ${x.vmid}</span></div>
      ${pill(st(x))}
    </div>
    <div class="srv-specs">
      <span class="sp">${SP_CPU}${x.cores || 0} vCPU</span>
      <span class="sp">${SP_RAM}${memGB(x) ? (memGB(x) / 1024).toFixed(1) : "0"} GB</span>
      <span class="sp">${SP_DISK}${x.disk_gb || 0} GB</span>
    </div>
    <div class="srv-net">${SP_NET}<span class="mono">${esc(ip)}</span>${ip ? `<button class="mini rdnsbtn" title="rDNS instellen" data-id="${x.id}" data-ip="${esc(ip)}" data-rdns="${esc(x.rdns || "")}"><svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M12 2a10 10 0 0 1 10 10M12 22A10 10 0 0 1 2 12"/><path d="M12 6v6l4 2"/></svg></button>` : `<span class="mut2">geen IP bekend</span>`}${x.rdns ? `<span class="rdnsv" title="rDNS">${esc(x.rdns)}</span>` : ""}</div>
    <div class="p-actions">
      <button class="mini" data-act="start" title="Start"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M7 5v14l12-7z"/></svg></button>
      <button class="mini" data-act="stop" title="Stop"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2"><rect x="6" y="6" width="12" height="12" rx="2"/></svg></button>
      <button class="mini" data-act="reboot" title="Reboot"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M20 11a8 8 0 1 0-2.34 5.66"/><path d="M20 5v6h-6"/></svg></button>
      <button class="mini warnm" data-act="shutdown" title="Shutdown"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 3v9"/><path d="M6.2 7.2a8 8 0 1 0 11.6 0"/></svg></button>
    </div>
  </div>`;
}).join("")}
</div>
<div id="vps-none" style="display:none" class="c-empty"><b>Geen servers gevonden</b><p class="hint">Pas je zoekopdracht of filter aan.</p></div>
${jobsHtml}
<a class="c-btn sec" href="#/cloud" style="margin-top:14px">Cloud-instellingen →</a>`;
};

views.cloud = async () => {
  const d = await api("/api/servers").catch(() => ({}));
  const s = d.servers || [];
  let jobs = [];
  try { jobs = (await api("/api/vps/jobs")).jobs || []; } catch {}
  let accs = [];
  let plans = [];
  let pricing = { per_core: 1.5, per_gb_ram: 1, per_gb_disk: 0.15, per_ip: 1.5 };
  try { accs = (await api("/api/cloud/accounts")).accounts || []; } catch {}
  try { plans = (await api("/api/vps/plans")).plans || []; } catch {}
  try { pricing = await api("/api/cloud/pricing"); } catch {}
  window.__pricing = pricing;
  window.__cloudaccs = accs;
  window.__hasplans = plans.length > 0;
  const eurA = (x) => "€" + Number(x).toFixed(2).replace(".", ",");
  const jpill = (st) => `<span class="pill ${st === "done" ? "running" : st === "failed" ? "stopped" : "installing"}">${esc(st)}</span>`;
  const jobHtml = jobs.length ? `
<div class="card" style="margin-top:16px">
  <h2>Provisioning-jobs</h2>
  ${jobs.map((j) => `<div class="kv-row"><span class="mono">#${j.id} ${esc(j.job_type)}${j.server_id ? ` · server ${j.server_id}` : ""}</span><span style="flex:1"><div style="height:5px;background:var(--mut);border-radius:3px;overflow:hidden"><div style="width:${j.progress||0}%;height:100%;background:var(--acc)"></div></div><span class="mut2" style="font-size:11px">${esc(j.message||"")}</span></span>${jpill(j.status)}</div>`).join("")}
</div>` : "";
  const cloudHtml = `
<div class="card" style="margin-top:16px">
  <h2>Cloud-accounts</h2>
  <p class="hint">Virtualizor-stijl: geeft een klant limieten (vCPU, RAM, disk, IP's). De klant maakt binnen die limieten zelf VPS'en aan in het klantportaal en verdeelt zelf zijn resources.</p>
  ${accs.length ? accs.map((a) => {
    const p = (v, m) => Math.min(100, m > 0 ? Math.round(v / m * 100) : 0);
    const bar = (v, m, lab) => `<div class="cloudbar"><span class="mut2" style="font-size:11px;width:52px">${lab}</span><div style="flex:1;height:6px;background:var(--mut);border-radius:3px;overflow:hidden"><div style="width:${p(v,m)}%;height:100%;background:${p(v,m) >= 100 ? "var(--warn)" : "var(--acc)"}"></div></div><span class="mono" style="font-size:11px;width:120px;text-align:right">${v} / ${m}${lab === "RAM" ? " MB" : lab === "Disk" ? " GB" : ""}</span></div>`;
    return `<div class="cloudacc" data-acc="${a.id}">
      <div class="kv-row"><span><b>${esc(a.customer_name)}</b> <span class="mut2" style="font-size:12px">· ${a.vm_count} VPS · ${esc(a.note || "")}</span></span>
        <span style="display:flex;gap:6px">
          <button class="mini" data-accedit="${a.id}">✎ Limieten</button>
          <button class="mini warnm" data-accdel="${a.id}">✕</button>
        </span></div>
      ${bar(a.used_cores, a.max_cores, "CPU")}
      ${bar(a.used_mem_mb, a.max_mem_mb, "RAM")}
      ${bar(a.used_disk_gb, a.max_disk_gb, "Disk")}
      ${bar(a.used_ips, a.max_ips, "IP's")}
    </div>`;
  }).join("") : `<p class="hint">Nog geen cloud-accounts — maak er hieronder één aan.</p>`}
  <div style="display:grid;grid-template-columns:1.4fr 70px 90px 80px 70px 1fr auto;gap:6px;margin-top:10px;align-items:center">
    <select id="ca-cust" class="inp">${(await api("/api/admin/customers").catch(() => ({ customers: [] }))).customers.map((c) => `<option value="${c.id}">${esc(c.name || c.email)}</option>`).join("")}</select>
    <input id="ca-cores" class="inp" type="number" min="1" placeholder="vCPU">
    <input id="ca-mem" class="inp" type="number" min="512" placeholder="RAM MB">
    <input id="ca-disk" class="inp" type="number" min="10" placeholder="Disk GB">
    <input id="ca-ips" class="inp" type="number" min="0" placeholder="IP's">
    <input id="ca-note" class="inp" placeholder="Notitie (optioneel)">
    <button class="c-btn sec" id="ca-add">+ Account</button>
  </div>
</div>`;
  const bvHtml = `
<div class="card" style="margin-top:16px">
  <h2>Nieuwe cloud-VPS bouwen</h2>
  <p class="hint">Kiest automatisch de eerste online Proxmox-node. "Geen account" = admin-direct, buiten cloud-limieten om.</p>
  <div style="display:grid;grid-template-columns:1.3fr 1fr;gap:12px;margin-top:6px">
    <div>
      <label class="mut2" style="font-size:12px">Cloud-account (klant)</label>
      <select id="bv-acc" class="inp" style="width:100%;margin-bottom:8px">
        <option value="">— geen (admin-direct, buiten limiet) —</option>
        ${accs.map((a) => `<option value="${a.id}">${esc(a.customer_name)} — vrij: ${a.max_cores - a.used_cores} vCPU · ${a.max_mem_mb - a.used_mem_mb} MB · ${a.max_disk_gb - a.used_disk_gb} GB · ${a.max_ips - a.used_ips} IP's</option>`).join("")}
      </select>
      <label class="mut2" style="font-size:12px">Pakket</label>
      <select id="bv-plan" class="inp" style="width:100%;margin-bottom:8px">
        <option value="">— custom (handmatig) —</option>
        ${plans.map((pl) => `<option value="${pl.id}" data-cores="${pl.cores}" data-mem="${pl.memory_mb}" data-disk="${pl.disk_gb}">${esc(pl.name)} · ${pl.cores} vCPU · ${(pl.memory_mb/1024).toFixed(pl.memory_mb%1024?1:0)} GB RAM · ${pl.disk_gb} GB · ${eurA(pl.price_eur)}/mnd</option>`).join("")}
      </select>
      <label class="mut2" style="font-size:12px">Naam (hostname)</label>
      <input id="bv-name" class="inp" placeholder="web01" style="width:100%;margin-bottom:8px">
      <div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:8px;margin-bottom:8px">
        <div><label class="mut2" style="font-size:12px">vCPU</label><input id="bv-cores" type="number" min="1" max="32" value="2" class="inp" style="width:100%"></div>
        <div><label class="mut2" style="font-size:12px">RAM (MB)</label><input id="bv-mem" type="number" min="512" step="512" value="4096" class="inp" style="width:100%"></div>
        <div><label class="mut2" style="font-size:12px">Disk (GB)</label><input id="bv-disk" type="number" min="5" value="40" class="inp" style="width:100%"></div>
      </div>
      <label class="mut2" style="font-size:12px">OS</label>
      <select id="bv-os" class="inp" style="width:100%;margin-bottom:8px">
        <option value="debian-12">Debian 12</option>
        <option value="ubuntu-24.04">Ubuntu 24.04</option>
        <option value="alpine-3.21">Alpine 3.21</option>
        <option value="rocky-9">Rocky 9</option>
      </select>
      <label class="mut2" style="font-size:12px">Bridge</label>
      <input id="bv-bridge" class="inp" value="vmbr0" style="width:100%;margin-bottom:8px">
      <button class="c-btn" id="bv-go">Bouw &amp; start →</button>
    </div>
    <div class="cloudacc" style="align-self:start">
      <div class="kv-row"><span><b>Verwachte prijs</b></span></div>
      <div style="font-size:26px;color:var(--acc);font-weight:700" id="bv-price-v">—</div>
      <p class="hint" style="margin-top:4px">naar de éénheidsprijzen hieronder · incl. 1 IPv4</p>
      <p class="hint">De build loopt als provisioning-job; voortgang zie je onderaan de VPS-pagina.</p>
    </div>
  </div>
  <div id="bv-build-form" style="display:none"></div>
</div>`;
  const plansHtml = `
<div class="card" style="margin-top:16px">
  <h2>💶 Eénheidsprijzen cloud (betalen naar rato)</h2>
  <p class="hint">Klanten betalen per VPS: prijs = vCPU × tarief + GB RAM × tarief + GB disk × tarief + (IP × tarief). Wordt automatisch per VPS berekend en op de server vastgelegd.</p>
  <div style="display:grid;grid-template-columns:repeat(5,1fr) auto;gap:6px;align-items:center">
    <div><label class="mut2" style="font-size:11px">€ / vCPU</label><input id="cp-core" class="inp" type="number" step="0.01" min="0" value="${pricing.per_core}"></div>
    <div><label class="mut2" style="font-size:11px">€ / GB RAM</label><input id="cp-ram" class="inp" type="number" step="0.01" min="0" value="${pricing.per_gb_ram}"></div>
    <div><label class="mut2" style="font-size:11px">€ / GB disk</label><input id="cp-disk" class="inp" type="number" step="0.01" min="0" value="${pricing.per_gb_disk}"></div>
    <div><label class="mut2" style="font-size:11px">€ / IP</label><input id="cp-ip" class="inp" type="number" step="0.01" min="0" value="${pricing.per_ip}"></div>
    <div style="align-self:end"><button class="c-btn sec" id="cp-save">Opslaan</button></div>
    <div class="mut2" style="font-size:11px">bestaande cloud-VM's worden opnieuw berekend</div>
  </div>
  <div id="cp-preview" class="hint" style="margin-top:6px">Voorbeeld: 2 vCPU · 4 GB RAM · 40 GB · 1 IP = <b>€${(2*pricing.per_core + (4096/1024)*pricing.per_gb_ram + 40*pricing.per_gb_disk + pricing.per_ip).toFixed(2).replace(".", ",")}/mnd</b></div>
</div>
<div class="card" style="margin-top:16px">
  <h2>VPS-pakketten</h2>
  <p class="hint">Vooraf berekende bundles; de build-form vult dan cores/RAM/disk automatisch in (custom blijft altijd mogelijk).</p>
  ${plans.length ? plans.map((pl) => `<div class="kv-row"><span>${esc(pl.name)} <span class="mut2" style="font-size:12px">(${pl.cores} vCPU · ${pl.memory_mb} MB · ${pl.disk_gb} GB · ${eurA(pl.price_eur)}/mnd)</span></span><button class="mini warnm" data-plandel="${pl.id}" title="Verwijderen">✕</button></div>`).join("") : `<p class="hint">Nog geen pakketten.</p>`}
  <div style="display:grid;grid-template-columns:1fr 70px 90px 80px 80px auto;gap:6px;margin-top:8px">
    <input id="pl-name" class="inp" placeholder="Naam (bijv. Basic)">
    <input id="pl-cores" class="inp" type="number" min="1" placeholder="vCPU">
    <input id="pl-mem" class="inp" type="number" min="128" placeholder="RAM MB">
    <input id="pl-disk" class="inp" type="number" min="5" placeholder="Disk GB">
    <input id="pl-price" class="inp" type="number" step="0.01" min="0" placeholder="€/mnd">
    <button class="c-btn sec" id="pl-add">+ Pakket</button>
  </div>
</div>`;
  return `
<div class="pagehead">
  <div><h1>Cloud VPS</h1><p class="ph-sub">${accs.length} cloud-accounts · ${plans.length} pakketten · betalen naar rato</p></div>
  <a class="c-btn sec" href="#/servers">Alle VPS'en →</a>
</div>
${jobHtml}
${cloudHtml}
${bvHtml}
${plansHtml}`;
};

views.rdns = async () => {
  const d = await api("/api/rdns/overview");
  const E = d.entries || [];
  const zones = d.zones || [];
  const hist = d.history || [];
  const zoneGroups = {};
  E.forEach((e) => { const z = e.zone || "onbekend"; (zoneGroups[z] = zoneGroups[z] || []).push(e); });
  const zShort = (z) => {
    if (z.endsWith(".in-addr.arpa.")) return z.slice(0, -14) + "/24";
    if (z.endsWith(".ip6.arpa.")) {
      const nib = z.slice(0, -10).split(".");
      const hx = nib.join(""); // low->high
      // eerste groepen: herconstrueer hex van de zone → hextets
      const full = hx.split("").reverse().join("");
      if (full.length === 12) {
        const gw = (i) => parseInt(full.slice(i, i + 4), 16).toString(16);
        return `${gw(0)}:${gw(4)}:${gw(8)}::/48`;
      }
      return z;
    }
    return z;
  };
  const ptrCell = (e) => `<td><span class="mono">${e.rdns ? esc(e.rdns) : '<span class="mut2">— (geen PTR)</span>'}</span> <button class="mini rdnsfree" data-ip="${esc(e.ip)}" data-rdns="${esc(e.rdns || "")}" title="Wijzigen"><svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg></button>${e.in_powerdns ? `<span class="rdns-tag ok">PDNS</span>` : `<span class="rdns-tag">lokaal</span>`}</td>`;
  return `
<div class="pagehead">
  <div><h1>rDNS / PTR-beheer</h1><p class="ph-sub">${E.length} records uit PowerDNS ${zones.map((z) => `· ${esc(zShort(z.zone))} (${z.count})`).join(" ")}</p></div>
  <div style="display:flex;gap:10px;flex-wrap:wrap">
    <select id="rdns-zonefilter" class="vps-sel"><option value="">Alle zones</option>${zones.map((z) => `<option value="${esc(z.zone)}">${esc(zShort(z.zone))} (${z.count})</option>`).join("")}</select>
    <button class="c-btn sec" id="b-subnet">+ Subnet toevoegen</button>
    <a class="c-btn sec" href="https://www.cloudflare.com/inspectdomain/" target="_blank" rel="noopener">Wereldcheck ↗</a>
  </div>
</div>
<div id="rdns-subnet-form" style="display:none">
  <div class="card" style="max-width:560px;margin:12px auto">
    <h2>Reverse-subnet in PowerDNS zetten</h2>
    <p class="hint">Maakt de zone (Master) aan met SOA + NS (ns1/ns2). Vul bijv. <span class="mono">89.23.84.0/24</span> of een IPv6-/48 <span class="mono">2a13:9500:1e3::/48</span>. Bestaande zones blijven onaangetast.</p>
    <label class="mut2" style="font-size:12px">CIDR (subnet)</label>
    <input id="sn-cidr" class="inp" placeholder="89.23.84.0/24" style="width:100%;margin-bottom:8px">
    <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;margin-bottom:8px">
      <div><label class="mut2" style="font-size:12px">NS 1</label><input id="sn-ns1" class="inp" value="ns1.ivb-netwerk.nl" style="width:100%"></div>
      <div><label class="mut2" style="font-size:12px">NS 2</label><input id="sn-ns2" class="inp" value="ns2.ivb-netwerk.nl" style="width:100%"></div>
    </div>
    <div style="display:flex;gap:10px">
      <button class="c-btn sec" id="sn-go">Zone aanmaken in PowerDNS</button>
      <button class="c-btn sec" id="sn-cancel">Annuleer</button>
    </div>
    <p class="hint" style="margin-top:8px">NS-IP's zet je als A/AAAA in de forward-zone <span class="mono">ivb-netwerk.nl</span>; IPXO-delegatie stuurt hierna het wereldwijde verkeer.</p>
  </div>
</div>
<div class="rdns-notice">Bron van waarheid: PowerDNS (ns1/ns2.ivb-netwerk.nl) — elk IP in de zones is hier vrij aanpasbaar, ook zonder VPS (ideaal voor GRE/WG-tunnels). De IPXO-delegatie (owner-stap in de IPXO-portal) stuurt wereldwijde reverse-queries hiernaartoe.</div>
${Object.keys(zoneGroups).sort().map((z) => `
<div class="zone-block" data-zone="${esc(z)}">
  <div class="zone-head"><h3>${esc(zShort(z))}</h3><span class="mut">${zoneGroups[z].length} PTR-records</span></div>
  <div class="card table-wrap"><table class="t">
    <thead><tr><th>IP</th><th>Host</th><th>VPS</th><th>Status</th><th>PTR-record</th></tr></thead>
    <tbody>
    ${zoneGroups[z].map((e) => `
      <tr>
        <td><span class="mono">${esc(e.ip)}</span></td>
        <td>${e.rdns ? `<span class="mono">${esc(e.rdns)}</span>` : `<span class="mut2">(geen pointer)</span>`}</td>
        <td>${e.server_id ? `${esc(e.name || "vm-" + e.vmid)} <span class="mut2">#${e.vmid}${e.node ? " · " + esc(e.node) : ""}</span>` : `<span class="mut2">— (vrij IP)</span>`}</td>
        <td>${e.status ? pill(e.status) : `<span class="mut2">—</span>`}</td>
        ${ptrCell(e)}
      </tr>`).join("")}
    </tbody>
  </table></div>
</div>`).join("")}
<div class="card">
  <h3>Recente wijzigingen</h3>
  <div class="t-wrap"><table class="t">
    <thead><tr><th>Wanneer</th><th>IP</th><th>Actie</th><th>Hostname</th><th>Server</th></tr></thead>
    <tbody>
    ${hist.length ? hist.map((h) => `
      <tr><td class="mono">${esc(h.at)}</td><td><span class="mono">${esc(h.ip)}</span></td><td><span class="pill ${h.action === "zet" ? "running" : "stopped"}">${esc(h.action)}</span></td><td><span class="mono">${esc(h.hostname || "(gewist)")}</span></td><td>${esc(h.server || "")} ${h.vmid ? `<span class="mut2">#${h.vmid}</span>` : ""}</td></tr>
    `).join("") : `<tr><td colspan="5" class="mut">Nog geen wijzigingen gelogd.</td></tr>`}
    </tbody>
  </table></div>
</div>`;
};

views.ipam = async () => {
  const d = await api("/api/ipam");
  const pools = d.pools || [];
  const loose = d.loose || [];
  return `
<div class="pagehead"><div><h1>IPAM</h1><p class="ph-sub">${pools.length} pools · adresbeheer voor VPS- en tunnelnetwerken</p></div></div>
<div class="card">
  <h2>＋ Pool toevoegen</h2>
  <form id="f-pool" class="grid">
    <div><label>Naam</label><input name="name" required placeholder="ivb-ipv4"></div>
    <div><label>CIDR</label><input name="cidr" required placeholder="89.23.83.0/24"></div>
    <div><label>Gateway</label><input name="gateway" placeholder="89.23.83.1"></div>
    <div><label>Doel</label><select name="purpose"><option value="vps">VPS</option><option value="tunnel">GRE/WG-tunnel</option><option value="management">Management</option><option value="reserve">Reserve</option></select></div>
    <label class="span2" style="display:flex;gap:8px;align-items:center"><input type="checkbox" name="seed" checked> automatisch vullen (/24 of kleiner)</label>
    <div class="span2"><button>＋ Toevoegen</button></div>
  </form>
</div>
${pools.map((p) => `
<div class="card">
  <div style="display:flex;justify-content:space-between;align-items:center;gap:10px">
    <div><h2 style="margin:0">${esc(p.name)}</h2><span class="mut mono">${esc(p.cidr)}${p.gateway ? " · gw " + esc(p.gateway) : ""} · ${esc(p.purpose)}</span></div>
    <div style="display:flex;gap:8px;align-items:center">
      <span class="pill running">${p.used} gebruikt</span>
      <span class="pill stopped">${p.free} vrij</span>
      <button class="mini" data-poolseed="${p.id}" title="Opnieuw vullen">↻ vullen</button>
      <button class="mini warnm" data-pooldel="${p.id}" title="Verwijderen">✕</button>
    </div>
  </div>
</div>`).join("")}
<div class="card">
  <h3>Losse adressen</h3>
  ${loose.length ? `<div class="table-wrap"><table class="t"><thead><tr><th>IP</th><th>Status</th><th>Hostname</th></tr></thead><tbody>
    ${loose.map((a) => `<tr><td class="mono">${esc(a.ip)}</td><td><span class="pill ${a.status === "free" ? "stopped" : "running"}">${esc(a.status)}</span></td><td class="mono">${esc(a.hostname || "—")}</td></tr>`).join("")}
  </tbody></table></div>` : `<p class="hint">Geen losse adressen.</p>`}
</div>`;
};

views.betalingen = async () => {
  const d = await api("/api/paymenter/payments");
  const pays = d.payments || [];
  return `
<div class="pagehead"><div><h1>Betalingen</h1><p class="ph-sub">Paymenter-koppeling ${d.configured ? '<span class="pill running">geconfigureerd</span>' : '<span class="pill stopped">niet geconfigureerd</span>'}</p></div></div>
${d.configured ? "" : `<div class="rdns-notice">Zet <span class="mono">PAYMENTER_URL</span>, <span class="mono">PAYMENTER_API_KEY</span> en <span class="mono">PAYMENTER_WEBHOOK_SECRET</span> als env-var bij het panel. Webhook-URL: <span class="mono">/api/paymenter/webhook</span></div>`}
<div class="card">
  <div class="table-wrap"><table class="t">
    <thead><tr><th>Wanneer</th><th>Factuur</th><th>Klant</th><th>Bedrag</th><th>Status</th><th>Service</th></tr></thead>
    <tbody>
    ${pays.length ? pays.map((x) => `
      <tr><td class="mono">${esc(x.at)}</td><td class="mono">${esc(x.invoice || "—")}</td><td>${esc(x.customer || "—")}</td><td class="mono">${esc(x.amount)}</td><td><span class="pill ${x.status === "paid" ? "running" : x.status === "failed" ? "stopped" : "unknown"}">${esc(x.status)}</span></td><td class="mono">${esc(x.service || "—")}</td></tr>
    `).join("") : `<tr><td colspan="6" class="mut">Nog geen betalingen ontvangen.</td></tr>`}
    </tbody>
  </table></div>
</div>`;
};


views.nodes = async () => {
  const d = await api("/api/nodes");
  const n = d.nodes || [];
  const px = n.filter((x) => x.node_type !== "bmc");
  const bmc = n.filter((x) => x.node_type === "bmc");
  return `
<div class="pagehead"><div><h1>Nodes</h1><p class="ph-sub">${px.length} Proxmox + ${bmc.length} BMC/IPMI</p></div></div>
<div class="card">
  <h2>＋ Proxmox-node</h2>
  <form id="f-node" class="grid">
    <div><label>Naam</label><input name="name" required placeholder="pve03"></div>
    <div><label>Host (ip:8006)</label><input name="host" required placeholder="10.0.0.5:8006"></div>
    <div><label>Token ID</label><input name="token_id" placeholder="root@pam!ivbmanager"></div>
    <div><label>Token Secret</label><input name="secret" type="password" autocomplete="off"></div>
    <div class="span2"><button>+ Toevoegen</button></div>
  </form>
</div>
<div class="card">
  <h2>＋ IPMI / BMC</h2>
  <form id="f-bmc" class="grid">
    <div><label>Naam</label><input name="name" required placeholder="dedi-r630-01"></div>
    <div><label>BMC-host (privé-IP)</label><input name="host" required placeholder="10.0.10.55"></div>
    <div><label>Gebruiker</label><input name="bmc_user" required autocomplete="off"></div>
    <div><label>Wachtwoord</label><input name="bmc_pass" required type="password" autocomplete="off"></div>
    <div><label>Server-label</label><input name="parent_server" placeholder="r630 rack 4"></div>
    <div class="span2"><button>+ Toevoegen</button><span class="hint">🔒 alleen privé-IP's; publieke BMC's worden geweigerd.</span></div>
  </form>
</div>
<div class="card nopad"><div class="tscroll"><table>
<thead><tr><th>Naam</th><th>Type</th><th>Host</th><th>Status</th><th>Info</th><th>Laatste sync</th><th>Acties</th></tr></thead>
<tbody>${n.map((x) => x.node_type === "bmc" ? `
<tr><td class="tdname">${esc(x.name)}</td><td><span class="typechip">ipmi</span></td><td class="mono">${esc(x.host)}</td>
<td>${pill(x.status)}</td><td class="mono mut">${esc(x.parent_server || "—")}</td><td class="mono mut">${esc(x.last_sync || "nog niet")}</td>
<td class="actions"><button class="mini" data-bmc="${x.id}" data-bmcact="status">status</button>
<button class="mini" data-bmc="${x.id}" data-bmcact="power-on">on</button>
<button class="mini warnm" data-bmc="${x.id}" data-bmcact="power-off">off</button>
<button class="mini warnm" data-bmc="${x.id}" data-bmcact="power-cycle">cycle</button>
<button class="mini" data-bmc="${x.id}" data-bmcact="sensors">sensors</button>
<button class="mini" data-bmc="${x.id}" data-bmcact="sdr">sdr</button>
<button class="mini" data-bmcdel="${x.id}" title="verwijderen">✕</button></td></tr>
<tr><td colspan="7" id="bmc-out-${x.id}" class="mono mut" style="white-space:pre-wrap;font-size:11.5px"></td></tr>` : `
<tr><td class="tdname">${esc(x.name)}</td><td><span class="typechip">${esc(x.node_type)}</span></td><td class="mono">${esc(x.host)}</td>
<td>${pill(x.status)}</td><td class="mono">${esc(x.pve_version || "—")}</td><td class="mono mut">${esc(x.last_sync || "nog niet")}</td>
<td class="actions"><button class="mini" data-sync="${x.id}">sync</button><button class="mini" data-nodedel="${x.id}" title="verwijderen">✕</button></td></tr>`).join("") || `<tr><td colspan="7" class="empty">Nog geen nodes gekoppeld</td></tr>`}</tbody></table></div></div>`;
};

views.server = async () => {
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  const id = Number(q.get("id") || 0);
  if (!id) { location.hash = "#/servers"; return `<div class="card">Geen server geselecteerd.</div>`; }
  const d = await api("/api/servers");
  const x = (d.servers || []).find((y) => Number(y.id) === id);
  if (!x) return `<div class="card center"><b>Server niet gevonden.</b><br><a class="c-btn sec" href="#/servers">← terug naar VPS</a></div>`;
  const st = x.status || "unknown";
  const ip = x.ip_address || netTag(x);
  const on = st === "running";
  const gb = (mb) => (mb / 1024).toFixed(1) + " GB";
  let live = null;
  try { live = await api("/api/servers/live?server_id=" + id); } catch (e) {}
  let smp = { samples: [] };
  try { smp = await api("/api/servers/samples?server_id=" + id); } catch (e) {}
  const S = (smp && smp.samples || []).slice().reverse();
  const dec = (x, d) => (x == null ? "—" : Number(x).toFixed(d == null ? 1 : d).replace(".", ","));
  const fmtBps = (b) => b >= 1048576 ? dec(b / 1048576) + " MB/s" : b >= 1024 ? dec(b / 1024) + " KB/s" : Math.round(b) + " B/s";
  const fmtSize = (mb) => mb >= 1024 ? dec(mb / 1024) + " GB" : Math.round(mb) + " MB";
  const fmtTimeLabel = (at) => (at || "").slice(11, 16) || "?";
  const cCpu = "#5B8CFF", cMem = "#8A5CFF", cRx = "#39D98A", cTx = "#FFB547";
  const spark = (series, opts = {}) => {
    const w = 560, h = 130, n = (series[0].vals.length) || 1;
    const mx = opts.max != null ? opts.max : Math.max(...series.flatMap((s) => s.vals), opts.eps || 1);
    const y = (v) => h - (v / mx) * (h - 12) - 4;
    const grid = [0.25, 0.5, 0.75].map((f) => `<line x1="0" y1="${y(mx * f)}" x2="${w}" y2="${y(mx * f)}" stroke="rgba(255,255,255,.07)" stroke-width="1" stroke-dasharray="3 5"/>`).join("");
    const body = series.map((s) => {
      const pts = s.vals.map((v, i) => `${(i / (n - 1 || 1)) * w},${y(v)}`);
      return (s.fill === false ? `` : `<polygon fill="${s.color}" opacity=".10" points="0,${h} ${pts.join(" ")} ${w},${h}"/>`)
        + `<polyline fill="none" stroke="${s.color}" stroke-width="2.5" points="${pts.join(" ")}"/>`;
    }).join("");
    const dots = series.map((s) => { const v = s.vals[s.vals.length - 1]; return v == null || !s.vals.length ? `` : `<circle cx="${w}" cy="${y(v)}" r="4" fill="${s.color}"/>`; }).join("");
    return `<svg class="chart ${opts.cls || ""}" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none">${grid}${body}${dots}</svg>`;
  };
  const stats = (vals) => ({ now: vals.length ? vals[vals.length - 1] : 0, avg: vals.filter((v) => v > 0).reduce((a, b) => a + b, 0) / Math.max(1, vals.filter((v) => v > 0).length), peak: Math.max(...vals, 0) });
  const cpuV = S.map((m) => +m.cpu_pct || 0);
  const memV = S.map((m) => +m.mem_pct || 0);
  const rxB = S.map((m) => +m.rx_bytes || 0);
  const txB = S.map((m) => +m.tx_bytes || 0);
  const bar = (pct, label, sub) => `<div class="meter"><div class="meter-top"><span>${label}</span><span class="mono">${sub}</span></div><div class="meter-bar"><i style="width:${Math.min(100, pct)}%"></i></div></div>`;
  const memUsed = live && live.mem_used_mb ? live.mem_used_mb : null;
  const memPct = live && live.mem_total_mb ? (live.mem_used_mb / live.mem_total_mb) * 100 : (memV.length ? memV[memV.length - 1] : 0);
  const cpuPct = live && live.cpu_pct != null ? (live.cpu_pct <= 1 ? live.cpu_pct * 100 : live.cpu_pct) : (cpuV.length ? cpuV[cpuV.length - 1] : 0);
  return `
<div class="pagehead">
  <div><h1>${esc(x.name || "vm-" + x.vmid)} <span class="mut2">#${x.vmid}</span></h1><p class="ph-sub">${esc(x.pve_member || "node " + x.node_id)} · ${x.cores || 0} vCPU · ${gb(x.memory_mb || 0)} RAM · ${x.disk_gb || 0} GB disk</p></div>
  <a class="c-btn sec" href="#/servers">← Overzicht</a>
</div>
<div class="detail-grid">
  <div class="card kpis">
    <div class="kp"><span class="k-l">Status</span><span class="k-v">${pill(st)}</span></div>
    <div class="kp"><span class="k-l">IP</span><span class="k-v mono">${esc(ip || "—")}</span></div>
    <div class="kp"><span class="k-l">rDNS</span><span class="k-v mono">${esc(x.rdns || "—")}</span></div>
    <div class="kp"><span class="k-l">Uptime</span><span class="k-v mono">${live && live.uptime_s ? Math.floor(live.uptime_s / 3600) + "u " + Math.floor((live.uptime_s % 3600) / 60) + "m" : "—"}</span></div>
  </div>
  <div class="card">
    <h3>Live gebruik</h3>
    ${bar(cpuPct, "CPU", cpuPct.toFixed(0) + "%")}
    ${bar(memPct, "Geheugen", memUsed ? memUsed.toFixed(0) + " / " + (live.mem_total_mb || 0) + " MB" : (memPct ? memPct.toFixed(0) + "%" : "—"))}
    ${live && live.net_in_mb != null ? bar(Math.min(100, (live.net_in_mb + live.net_out_mb) / 1024 / 10), "Netwerk (sessie)", (live.net_in_mb / 1024).toFixed(2) + " / " + (live.net_out_mb / 1024).toFixed(2) + " GB") : ""}
    ${live ? "" : `<span class="mut">Live-metrics niet beschikbaar (node offline?) — grafieken gebruiken de 5-min-sync.</span>`}
  </div>
  ${S.length ? (() => {
    const cu = stats(cpuV), me = stats(memV), rx = stats(rxB), tx = stats(txB);
    const memTotalMB = live && live.mem_total_mb ? live.mem_total_mb : ((x.memory_mb || 0));
    const memUsedNow = live && live.mem_used_mb ? live.mem_used_mb : (memTotalMB * me.now / 100);
    const memNowPct = memTotalMB ? me.now : 0;
    const head = (title, nowTxt) => `<div class="chart-head"><h3>${title}</h3><b class="chart-now">${nowTxt}</b></div>`;
    const axis = `<div class="chart-axis"><span>${fmtTimeLabel(S[0].at)}</span><span class="mut2">${S.length} punten · elke 5 min</span><span>${fmtTimeLabel(S[S.length - 1].at)}</span></div>`;
    const cpuCard = `<div class="card chartcard">${head("CPU", dec(cu.now) + "%")}<span class="chart-sub">gem ${dec(cu.avg)}% · piek ${dec(cu.peak)}%</span>${spark([{ vals: cpuV, color: cCpu }], { max: 100 })}${axis}</div>`;
    const memCard = `<div class="card chartcard">${head("Geheugen", `${fmtSize(memUsedNow)} van ${fmtSize(memTotalMB)}`)}<span class="chart-sub">nu ${dec(memNowPct, 0)}% · gem ${dec(me.avg, 0)}% · piek ${dec(me.peak, 0)}%</span>${spark([{ vals: memV, color: cMem }], { max: 100 })}${axis}</div>`;
    const netCard = `<div class="card chartcard">${head("Netwerk", `<span style="color:${cRx}">${fmtBps(rx.now)} ↓</span> · <span style="color:${cTx}">${fmtBps(tx.now)} ↑</span>`)}<span class="chart-sub">piek in ${fmtBps(rx.peak)} · piek uit ${fmtBps(tx.peak)} · <span style="color:${cRx}">■ in</span> <span style="color:${cTx}">■ uit</span></span>${spark([{ vals: rxB, color: cRx }, { vals: txB, color: cTx }])}${axis}</div>`;
    return cpuCard + memCard + netCard;
  })() : `<div class="card"><b class="mut">Nog geen grafiekdata.</b><p class="hint">De auto-sync verzamelt elke 5 minuten metingen — kom over een half uurtje terug.</p></div>`}
  <div class="card actions-card">
    <h3>⚡ Acties</h3>
    <div class="p-actions power-grid">
      <button class="pwbtn pw-start" data-act="start"><span class="pwi" style="color:${cRx}">▶</span><b>Start</b><span>VM aanzetten</span></button>
      <button class="pwbtn pw-reboot" data-act="reboot"><span class="pwi" style="color:${cTx}">⟳</span><b>Reboot</b><span>netjes herstarten</span></button>
      <button class="pwbtn pw-shutdown" data-act="shutdown"><span class="pwi" style="color:${cCpu}">⏻</span><b>Shutdown</b><span>netjes uitzetten</span></button>
      <button class="pwbtn pw-stop" data-act="stop"><span class="pwi" style="color:#FF5C7A">■</span><b>Force stop</b><span>direct uit</span></button>
    </div>
    ${ip ? `<button class="c-btn sec rdnsedit" data-id="${id}" data-ip="${esc(ip)}" data-rdns="${esc(x.rdns || "")}">rDNS instellen…</button>` : ""}
    <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
      <select id="sel-reins" class="mini" style="padding:6px 10px">
        <option value="debian-12">Debian 12</option>
        <option value="ubuntu-24.04">Ubuntu 24.04</option>
        <option value="alpine-3.21">Alpine 3.21</option>
        <option value="rocky-9">Rocky 9</option>
      </select>
      <button class="c-btn sec" id="b-reins" data-id="${id}">Herinstalleren</button>
      <button class="c-btn sec" id="b-pwreset" data-id="${id}">Root-wachtwoord resetten</button>
    </div>
  </div>
</div>`;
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

views.team = async () => {
  const d = await api("/api/team").catch((e) => ({ users: [], me: { role: "?" } }));
  const rows = (d.users || []).map((u) => `
    <tr data-uid="${u.id}">
      <td class="tdname">${esc(u.email)}${d.me && d.me.id === u.id ? ` <span class="typechip">jij</span>` : ""}</td>
      <td>${pill(u.role)}</td>
      <td class="mono mut">${esc(u.created_at || "—")}</td>
      <td class="mono mut">${esc(u.last_login || "—")}</td>
      <td class="actions">
        ${d.me && d.me.role !== "viewer" && u.id !== (d.me && d.me.id) ? `
        <select class="mini rolepick" data-uid="${u.id}" style="width:auto">
          ${["owner", "admin", "viewer"].map((r) => `<option value="${r}"${r === u.role ? " selected" : ""}>${r}</option>`).join("")}
        </select>
        <button class="mini" data-setpw="${u.id}" title="Wachtwoord resetten">🔑</button>
        <button class="mini warnm" data-delu="${u.id}" title="Verwijderen">🗑</button>` : `<span class="mut">—</span>`}
      </td>
    </tr>`).join("") || `<tr><td colspan="5" class="empty">Geen teamleden</td></tr>`;
  return `
<div class="pagehead"><div><h1>Team</h1><p class="ph-sub">Beheerders en kijkers van dit panel</p></div></div>
<div class="card">
  <h2>＋ Teamlid toevoegen</h2>
  <form id="f-team" class="row">
    <input class="grow" name="email" type="email" required placeholder="collega@ivb-netwerk.nl">
    <input name="password" type="password" minlength="10" required placeholder="tijdelijk wachtwoord (min. 10)" style="min-width:220px">
    <select name="role" style="width:auto">
      <option value="viewer">viewer (alleen kijken)</option>
      <option value="admin">admin (beheren)</option>
      <option value="owner">owner (eigenaar)</option>
    </select>
    <button>Toevoegen</button>
  </form>
</div>
<div class="card nopad"><div class="tscroll"><table>
<thead><tr><th>E-mail</th><th>Rol</th><th>Aangemaakt</th><th>Laatste login</th><th class="th-act">Acties</th></tr></thead>
<tbody>${rows}</tbody></table></div></div>
<p class="hint">owner = alles · admin = beheren (geen team-beheer) · viewer = alleen kijken. De laatste owner kan niet gedegradeerd of verwijderd worden.</p>`;
};

views.instellingen = async () => {
  const d = await api("/api/settings").catch((e) => ({ error: e.message }));
  return `
<div class="pagehead"><div><h1>Instellingen</h1><p class="ph-sub">Bedrijfsprofiel, licentie en API-toegang</p></div></div>
<div class="set-hub">
  <a class="set-tile" href="#/licentie"><span class="set-ico"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 9.5l8.5-5 8.5 5"/><path d="M5.5 10.8V17h13v-6.2"/><path d="M9.5 17v-3.6h5V17"/></svg></span><div><b>Licentie</b><p class="hint">Je abonnement beheren</p></div><span class="set-arrow">→</span></a>
  <a class="set-tile" href="#/team"><span class="set-ico"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="9" cy="8" r="3.5"/><path d="M2.8 19.5c.7-3.2 3.2-5 6.2-5s5.5 1.8 6.2 5"/><circle cx="17.5" cy="9.5" r="2.6"/><path d="M15.5 14.6c2.8.2 4.9 1.9 5.5 4.4"/></svg></span><div><b>Team</b><p class="hint">Beheerders &amp; rechten</p></div><span class="set-arrow">→</span></a>
  <a class="set-tile" href="#/apikeys"><span class="set-ico"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="10.5" cy="10.5" r="4.2"/><path d="M13.6 13.6l5.4 5.4"/><path d="M17.5 17.5l2-2"/></svg></span><div><b>API-keys</b><p class="hint">Toegang voor externe systemen</p></div><span class="set-arrow">→</span></a>
</div>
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


views.tickets = async () => {
  let list = [];
  try { list = (await api("/api/tickets")).tickets || []; } catch {}
  let custs = [];
  try { custs = (await api("/api/admin/customers")).customers || []; } catch {}
  const tpill = (st) => `<span class="pill ${st === "closed" ? "stopped" : st === "answered" ? "running" : "installing"}">${esc(st)}</span>`;
  const prio = (p) => p === "high" ? ` <span class="pill stopped">hoog</span>` : p === "low" ? ` <span class="mut2" style="font-size:12px">laag</span>` : "";
  const rows = list.map((t) => `
    <tr data-tid="${t.id}">
      <td class="tdname">#${t.id} ${esc(t.subject)}${prio(t.priority)}<span class="mut">${t.created_by === "admin" ? "door jou naar " + esc(t.cust_name || "?") : esc(t.cust_name || "?")}</span></td>
      <td>${esc(t.cust_email || "")}</td>
      <td>${tpill(t.status)}</td>
      <td class="mut2">${esc(t.updated)} · ${t.replies} bericht${t.replies === 1 ? "" : "en"}</td>
      <td class="actions"><button class="mini" data-topen="${t.id}">Open</button></td>
    </tr>`).join("");
  return `
<div class="pagehead"><div><h1>Tickets</h1><p class="ph-sub">${list.filter((t) => t.status === "open" || t.status === "customer_reply").length} wachten op jou · ${list.length} totaal</p></div></div>
<div class="card">
  <h2 style="margin:0 0 8px">✉️ Nieuw ticket naar klant</h2>
  <div style="display:grid;grid-template-columns:1.2fr 1fr 130px auto;gap:6px">
    <select id="tk-cust" class="inp">${custs.map((c) => `<option value="${c.id}">${esc(c.name || c.email)}</option>`).join("")}</select>
    <input id="tk-subject" class="inp" placeholder="Onderwerp">
    <select id="tk-prio" class="inp"><option value="normal">Normaal</option><option value="high">Hoog</option><option value="low">Laag</option></select>
    <button class="c-btn sec" id="tk-new">+ Ticket</button>
  </div>
  <textarea id="tk-body" class="inp" rows="2" placeholder="Eerste bericht (optioneel)…" style="margin-top:6px"></textarea>
</div>
<div class="card" style="margin-top:14px">
  <h2>Alle tickets</h2>
  ${list.length ? `<table class="c-table"><thead><tr><th>Ticket</th><th>Klant</th><th>Status</th><th>Laatste activiteit</th><th></th></tr></thead><tbody>${rows}</tbody></table>` : `<p class="hint">Nog geen tickets.</p>`}
  <div id="tk-detail" style="display:none;margin-top:12px"></div>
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
  try { sess = await api("/api/portal/me"); if (sess && sess.csrf) csrf = sess.csrf; } catch (e) { sess = null; }
  sess = (sess && sess.customer) ? sess : null;
  if (!sess) {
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
  let tickets = [];
  let cloud = { accounts: [], pricing: null };
  let subs = [];
  try { tickets = (await api("/api/portal/tickets")).tickets || []; } catch {}
  try { cloud = await api("/api/portal/cloud/accounts"); } catch {}
  try { subs = (await api("/api/portal/subcustomers")).sub_customers || []; } catch {}
  const P = cloud.pricing || { per_core: 1.5, per_gb_ram: 1, per_gb_disk: 0.15, per_ip: 1.5 };
  window.__pricing = P;
  const eur = (x) => "€" + Number(x).toFixed(2).replace(".", ",");
  window.__eur = eur;
  const vmPrice = (v) => P ? (v.cores * P.per_core + ((v.memory_mb || 0) / 1024) * P.per_gb_ram + (v.disk_gb || 0) * P.per_gb_disk + (v.ipv4 ? P.per_ip : 0)) : 0;
  const tpill = (st) => `<span class="pill ${st === "closed" ? "stopped" : st === "answered" ? "running" : "installing"}">${esc(st)}</span>`;
  const ticketsHtml = `
<div class="card" style="margin-top:16px">
  <h2>🎫 Support-tickets</h2>
  ${tickets.length ? tickets.map((t) => `
    <div class="kv-row" data-pticket="${t.id}" style="cursor:pointer">
      <span><b>#${t.id} ${esc(t.subject)}</b>${t.created_by === "admin" ? ` <span class="mut2" style="font-size:12px">(van je hoster)</span>` : ""}</span>
      <span style="display:flex;gap:8px;align-items:center"><span class="mut2" style="font-size:12px">${esc(t.updated)} · ${t.replies} bericht${t.replies === 1 ? "" : "en"}</span>${tpill(t.status)}</span>
    </div>`).join("") : `<p class="hint">Nog geen tickets.</p>`}
  <div id="pt-detail" style="display:none;margin-top:10px"></div>
  <h3 style="margin-top:14px">Nieuw ticket</h3>
  <div style="display:grid;gap:6px">
    <input id="pt-subject" class="inp" placeholder="Onderwerp">
    <textarea id="pt-body" class="inp" rows="3" placeholder="Beschrijf je vraag of probleem…"></textarea>
    <div style="display:flex;gap:8px;align-items:center">
      <select id="pt-prio" class="inp" style="width:auto"><option value="low">Lage prioriteit</option><option value="normal" selected>Normaal</option><option value="high">Hoog</option></select>
      <button class="c-btn sec" id="pt-new">Ticket openen</button>
    </div>
  </div>
</div>`;
  const cards = (d.vps || d.servers || []).map((v) => `
    <div class="card" data-pvps="${v.id}">
      <div class="row" style="display:flex;justify-content:space-between;align-items:center;gap:8px">
        <h2 style="margin:0">🖥️ ${esc(v.name || v.os || ("VPS " + (v.vmid || v.id)))}</h2>${pill(v.status || "onbekend")}
      </div>
      <div class="statrow" style="margin-top:12px">
        <div class="glass-stat"><div class="gs-lab">CPU</div><div class="gs-num">${v.cores || 1}<span class="mut" style="font-size:14px"> cores</span></div></div>
        <div class="glass-stat"><div class="gs-lab">RAM</div><div class="gs-num">${v.memory_gb || v.memory_mb || "—"}<span class="mut" style="font-size:14px">${v.memory_gb ? " GB" : " MB"}</span></div></div>
        <div class="glass-stat"><div class="gs-lab">Prijs/mand</div><div class="gs-num" style="font-size:20px;color:var(--acc)">${eur(vmPrice(v))}</div></div>
      </div>
      <p class="hint">🌍 ${esc(v.ipv4 || "geen IPv4 toegewezen")}</p>
      <div style="display:flex;gap:10px;flex-wrap:wrap" class="p-actions">
        <button class="sec" data-act="start">▶ Start</button>
        <button class="sec" data-act="stop">■ Stop</button>
        <button class="sec" data-act="restart">⟳ Herstart</button>
        <button class="sec warnm" data-act="reinstall">💾 Herinstallatie aanvragen</button>
      </div>
    </div>`).join("");
  const fmtQuota = (a) => `<span class="mut2" style="font-size:12px">${a.used_cores}/${a.max_cores} vCPU · ${Math.round(a.used_mem_mb/1024)}/${Math.round(a.max_mem_mb/1024)} GB RAM · ${a.used_disk_gb}/${a.max_disk_gb} GB disk · ${a.used_ips}/${a.max_ips} IP's</span>`;
  const accOpts = (cloud.accounts || []).map((a) => {
    const vCPUfree = Math.max(0, a.max_cores - a.used_cores), memFree = Math.max(0, a.max_mem_mb - a.used_mem_mb), diskFree = Math.max(0, a.max_disk_gb - a.used_disk_gb), ipFree = Math.max(0, a.max_ips - a.used_ips);
    return `<option value="${a.id}" data-cores="${vCPUfree}" data-mem="${memFree}" data-disk="${diskFree}" data-ip="${ipFree}">${esc(a.customer_name || "account " + a.id)} — vrij: ${vCPUfree} vCPU · ${Math.round(memFree/1024)} GB · ${diskFree} GB · ${ipFree} IP's</option>`;
  }).join("");
  const cloudsHtml = (cloud.accounts || []).length ? `
<div class="card" style="margin-top:16px">
  <h2>🌧️ cloud Mijn cloud-resources</h2>
  ${(cloud.accounts || []).map((a) => `<div class="kv-row"><span><b>Cloud-account</b> ${fmtQuota(a)}</span>${a.active ? `<span class="pill running">actief</span>` : `<span class="pill stopped">gepauzeerd</span>`}</div>`).join("")}
  <details style="margin-top:10px">
    <summary style="cursor:pointer;font-weight:600">➕ Nieuwe VPS bouwen (binnen je limiet)</summary>
    <div id="pv-build" style="margin-top:10px">
      <label class="mut2" style="font-size:12px">Cloud-account</label>
      <select id="pv-acc" class="inp" style="width:100%;margin-bottom:8px">${accOpts}</select>
      <label class="mut2" style="font-size:12px">Naam (hostname)</label>
      <input id="pv-name" class="inp" placeholder="mijn-server01" style="width:100%;margin-bottom:8px">
      <div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:8px;margin-bottom:8px">
        <div><label class="mut2" style="font-size:12px">vCPU</label><input id="pv-cores" type="number" min="1" max="32" value="1" class="inp" style="width:100%"></div>
        <div><label class="mut2" style="font-size:12px">RAM (MB)</label><input id="pv-mem" type="number" min="512" step="512" value="1024" class="inp" style="width:100%"></div>
        <div><label class="mut2" style="font-size:12px">Disk (GB)</label><input id="pv-disk" type="number" min="5" value="20" class="inp" style="width:100%"></div>
      </div>
      <div style="display:flex;gap:8px;align-items:center;margin-bottom:8px;flex-wrap:wrap">
        <label class="mut2" style="font-size:12px">OS</label>
        <select id="pv-os" class="inp" style="width:auto"><option value="debian-12">Debian 12</option><option value="ubuntu-24.04">Ubuntu 24.04</option><option value="alpine-3.21">Alpine 3.21</option><option value="rocky-9">Rocky 9</option></select>
        <label style="display:flex;gap:6px;align-items:center;font-size:13px"><input type="checkbox" id="pv-ip" checked> IPv4-adres (+${eur(P.per_ip)}/mnd)</label>
      </div>
      <div class="hint" style="margin-bottom:8px">Maandprijs: <b id="pv-price" style="color:var(--acc)">—</b> <span class="mut2">(${eur(P.per_core)}/vCPU · ${eur(P.per_gb_ram)}/GB RAM · ${eur(P.per_gb_disk)}/GB disk)</span></div>
      <button class="c-btn" id="pv-go">Bouw mijn VPS →</button>
    </div>
  </details>
</div>` : "";
  const subsHtml = `
<div class="card" style="margin-top:16px">
  <h2>👥 Mijn klanten (sub-accounts)</h2>
  <p class="hint">Sub-klanten kunnen inloggen (${subs.length ? "hun servers zijn van jou maar met hun eigen account zichtbaar" : "nog geen sub-klanten"}). Jouw cloud-limieten gelden voor iedereen samen.</p>
  ${subs.map((c) => `<div class="kv-row" data-pcid="${c.id}"><span><b>${esc(c.name || c.email)}</b> <span class="mut2" style="font-size:12px">${esc(c.email)}</span></span><span style="display:flex;gap:6px"><button class="mini" data-psubpw="${c.id}">🔑 wachtwoord</button><button class="mini warnm" data-psubdel="${c.id}">✕</button></span></div>`).join("")}
  <div style="display:grid;grid-template-columns:1.3fr 1fr auto;gap:6px;margin-top:10px">
    <input id="sc-email" class="inp" type="email" placeholder="e-mail sub-klant">
    <input id="sc-name" class="inp" placeholder="naam (optioneel)">
    <button class="c-btn sec" id="sc-add" style="display:grid;place-items:center">+ Sub-klant</button>
  </div>
  <div style="display:grid;grid-template-columns:1.3fr 1fr auto;gap:6px;margin-top:6px">
    <input id="sc-pw" class="inp" type="password" placeholder="wachtwoord (min. 8 tekens)">
    <span></span><span></span>
  </div>
</div>`;
  return `
<div class="pagehead"><div><h1>Mijn servers</h1><p class="ph-sub">Welkom ${esc((sess.customer && sess.customer.email) || sess.email || "")}</p></div>
<button class="sec" id="b-pout">Uitloggen</button></div>
${cards || `<div class="empty">Nog geen servers — bouw zelf je eerste VPS hieronder, of je hoster koppelt ze voor je.</div>`}
${cloudsHtml}
${subsHtml}
${ticketsHtml}`;
};

/* ---------- router ---------- */
async function render() {
  const route = (location.hash.replace(/^#\//, "") || "dashboard").split("?")[0];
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
  try { $("#view").innerHTML = await v(); bindRoute(route); window.scrollTo(0, 0); }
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
      location.hash = "#/dashboard"; render();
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
  return api("/api/servers/action", { method: "POST", body: JSON.stringify({ server_id: Number(id), action: a }) })
    .then((r) => { toast(`${a} ok (vmid ${r.vmid})`, "ok"); render(); })
    .catch((e) => toast(e.message, "bad"));
}
function bindServers() {
  const bSync = $("#b-sync");
  if (bSync) bSync.onclick = () => syncAll();
  const bm = $("#vps-build-modal") || $("#view");
  if (bm) {
    const psel = $("#bv-plan");
    if (psel) psel.onchange = () => {
      const o = psel.selectedOptions[0];
      if (o && o.value) {
        $("#bv-cores").value = o.dataset.cores;
        $("#bv-mem").value = o.dataset.mem;
        $("#bv-disk").value = o.dataset.disk;
      }
      bvPrice();
    };
    const bvPrice = () => {
      const el = $("#bv-price-v");
      if (!el || !window.__pricing) return;
      const p = window.__pricing;
      const price = Number($("#bv-cores").value || 0) * p.per_core + (Number($("#bv-mem").value || 0) / 1024) * p.per_gb_ram + Number($("#bv-disk").value || 0) * p.per_gb_disk + p.per_ip;
      el.textContent = "€" + price.toFixed(2).replace(".", ",");
    };
    ["#bv-cores", "#bv-mem", "#bv-disk"].forEach((sel) => { const e = $(sel); if (e) e.oninput = bvPrice; });
    window.__bvPrice = bvPrice;
    setTimeout(bvPrice, 60);
    const bvc = $("#bv-cancel");
    if (bvc) bvc.onclick = () => { location.hash = "#/cloud"; };
    const plAdd = $("#pl-add");
    if (plAdd) plAdd.onclick = async () => {
      try {
        const r = await api("/api/vps/plans", { method: "POST", body: JSON.stringify({ action: "add", name: $("#pl-name").value.trim(), cores: Number($("#pl-cores").value||0), memory_mb: Number($("#pl-mem").value||0), disk_gb: Number($("#pl-disk").value||0), price_eur: Number($("#pl-price").value||0) }) });
        toast(`Pakket toegevoegd (id ${r.id})`, "ok");
        render();
      } catch (e) { toast(e.message, "bad"); }
    };
    const bvGo = $("#bv-go");
    if (!bvGo) return;
    bvGo.onclick = async () => {
      const payload = {
        job_type: "build",
        name: $("#bv-name").value.trim(),
        cores: Number($("#bv-cores").value || 2),
        memory_mb: Number($("#bv-mem").value || 4096),
        disk_gb: Number($("#bv-disk").value || 40),
        os: $("#bv-os").value,
        bridge: $("#bv-bridge").value.trim() || "vmbr0",
      };
      if (!payload.name) { toast("Naam vereist", "bad"); return; }
      const accSel = $("#bv-acc");
      const accID = accSel && accSel.value ? Number(accSel.value) : 0;
      try {
        if (accID) {
          const r = await api("/api/cloud/vm", { method: "POST", body: JSON.stringify({ account_id: accID, name: payload.name, cores: payload.cores, memory_mb: payload.memory_mb, disk_gb: payload.disk_gb, os: payload.os, with_ip: true }) });
          toast(`Cloud-VPS ${payload.name} aangevraagd voor klant — job ${r.job_id} in de queue`, "ok");
        } else {
          const r = await api("/api/vps/job", { method: "POST", body: JSON.stringify(payload) });
          toast(`Build-job ${r.job_id} in de queue — de worker bouwt de VM`, "ok");
        }
        render();
      } catch (e) { toast(e.message, "bad"); }
    };
    const cpSave = $("#cp-save");
    if (cpSave) cpSave.onclick = async () => {
      try {
        const r = await api("/api/cloud/pricing", { method: "POST", body: JSON.stringify({ per_core: Number($("#cp-core").value || 0), per_gb_ram: Number($("#cp-ram").value || 0), per_gb_disk: Number($("#cp-disk").value || 0), per_ip: Number($("#cp-ip").value || 0) }) });
        toast("Eénheidsprijzen opgeslagen — VM-prijzen herberekend", "ok");
        const pv = $("#cp-preview");
        if (pv && r.pricing) pv.innerHTML = `Voorbeeld: 2 vCPU · 4 GB RAM · 40 GB · 1 IP = <b>€${(2*r.pricing.per_core + 4*r.pricing.per_gb_ram + 40*r.pricing.per_gb_disk + r.pricing.per_ip).toFixed(2).replace(".", ",")}/mnd</b>`;
      } catch (e) { toast(e.message, "bad"); }
    };
    const caAdd = $("#ca-add");
    if (caAdd) caAdd.onclick = async () => {
      try {
        const r = await api("/api/cloud/accounts", { method: "POST", body: JSON.stringify({ action: "add", customer_id: Number($("#ca-cust").value || 0), max_cores: Number($("#ca-cores").value || 0), max_mem_mb: Number($("#ca-mem").value || 0), max_disk_gb: Number($("#ca-disk").value || 0), max_ips: Number($("#ca-ips").value || 0), note: $("#ca-note").value.trim() }) });
        toast(`Cloud-account aangemaakt (id ${r.id})`, "ok");
        render();
      } catch (e) { toast(e.message, "bad"); }
    };
  }
  const q = $("#vps-q");
  if (q) q.oninput = (e) => { vpsQ = e.target.value.toLowerCase(); applyVps(); };
  $$("#view .vps-chip").forEach((c) => c.onclick = () => { vpsSt = c.dataset.st; $$("#view .vps-chip").forEach((x) => x.classList.toggle("on", x === c)); applyVps(); });
  const vsel = $("#vps-sort");
  if (vsel) vsel.onchange = (e) => { vpsSort = e.target.value; applyVpsSort(); };
  $$("#view [data-accdel]").forEach((b) => b.onclick = async () => {
    if (!confirm("Cloud-account verwijderen? VPS'en blijven bestaan.")) return;
    try { await api("/api/cloud/accounts", { method: "POST", body: JSON.stringify({ action: "delete", id: Number(b.dataset.accdel) }) }); toast("Cloud-account verwijderd", "ok"); render(); }
    catch (e) { toast(e.message, "bad"); }
  });
  $$("#view [data-accedit]").forEach((b) => b.onclick = async () => {
    const id = Number(b.dataset.accedit);
    const a = (window.__cloudaccs || []).find((x) => x.id === id);
    if (!a) return;
    const cores = Number(prompt(`Max vCPU (nu ${a.max_cores}, gebruikt ${a.used_cores}):`, a.max_cores) || 0);
    if (!cores) return;
    const mem = Number(prompt(`Max RAM MB (nu ${a.max_mem_mb}):`, a.max_mem_mb) || 0);
    if (!mem) return;
    const disk = Number(prompt(`Max disk GB (nu ${a.max_disk_gb}):`, a.max_disk_gb) || 0);
    if (!disk) return;
    const ips = Number(prompt(`Max IP's (nu ${a.max_ips}):`, a.max_ips) || 0);
    if (ips === null || Number.isNaN(ips)) return;
    try { await api("/api/cloud/accounts", { method: "POST", body: JSON.stringify({ action: "update", id, max_cores: cores, max_mem_mb: mem, max_disk_gb: disk, max_ips: ips }) }); toast("Limieten bijgewerkt", "ok"); render(); }
    catch (e) { toast(e.message, "bad"); }
  });
  $$("#view [data-plandel]").forEach((b) => b.onclick = async () => {
    if (!confirm("Pakket verwijderen?")) return;
    try { await api("/api/vps/plans", { method: "POST", body: JSON.stringify({ action: "delete", id: Number(b.dataset.plandel) }) }); toast("Pakket verwijderd", "ok"); render(); }
    catch (e) { toast(e.message, "bad"); }
  });
  $$("#view .srv-card").forEach((card) => {
    $$(".mini[data-act]", card).forEach((b) => b.onclick = () => act(card.dataset.id, b.dataset.act));
    card.onclick = (e) => {
      if (e.target.closest(".mini, .rdnsbtn, button")) return;
      const id = card.dataset.open || card.dataset.id;
      location.hash = "#/server?id=" + id;
    };
  });
  $$("#view .rdnsbtn").forEach((b) => b.onclick = async () => {
    const cur = b.dataset.rdns || "";
    const h = prompt(`rDNS voor ${b.dataset.ip}\n(leeg = standaard wissen, bijv. iets.ivb-netwerk.nl):`, cur);
    if (h === null) return;
    try { const r = await api("/api/servers/rdns", { method: "POST", body: JSON.stringify({ server_id: Number(b.dataset.id), hostname: h.trim() }) }); toast(`rDNS ${r.ip} → ${r.rdns}`, "ok"); render(); }
    catch (e) { toast(e.message, "bad"); }
  });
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
  if (route === "nodes") {
    const bindNodes = () => {
      const fn = $("#f-node");
      if (fn) fn.onsubmit = async (e) => {
        e.preventDefault();
        const f = new FormData(e.target);
        try { await api("/api/nodes", { method: "POST", body: JSON.stringify({ name: f.get("name"), host: f.get("host"), token_id: f.get("token_id"), secret: f.get("secret") }) }); toast("Node gekoppeld", "ok"); render(); }
        catch (err) { toast(err.message, "bad"); }
      };
      const fb = $("#f-bmc");
      if (fb) fb.onsubmit = async (e) => {
        e.preventDefault();
        const f = new FormData(e.target);
        try { await api("/api/nodes", { method: "POST", body: JSON.stringify({ name: f.get("name"), host: f.get("host"), bmc_user: f.get("bmc_user"), bmc_pass: f.get("bmc_pass"), parent_server: f.get("parent_server") }) }); toast("BMC gekoppeld", "ok"); render(); }
        catch (err) { toast(err.message, "bad"); }
      };
      $$("#view [data-sync]").forEach((b) => b.onclick = async () => {
        try { const r = await api("/api/nodes/sync", { method: "POST", body: JSON.stringify({ node_id: Number(b.dataset.sync) }) }); toast(`sync ${r.node}: ${r.vms_inserted} nieuw, ${r.vms_updated} bijgewerkt`, "ok"); render(); }
        catch (e2) { toast(e2.message, "bad"); }
      });
      $$("#view [data-nodedel]").forEach((b) => b.onclick = async () => { if (confirm("Node verwijderen?")) { try { await api("/api/nodes", { method: "DELETE", body: JSON.stringify({ id: Number(b.dataset.nodedel) }) }); toast("Node verwijderd", "ok"); render(); } catch (e2) { toast(e2.message, "bad"); } } });
      $$("#view [data-bmcact]").forEach((b) => b.onclick = async () => {
        const act2 = b.dataset.bmcact;
        b.disabled = true;
        const out = $("#bmc-out-" + b.dataset.bmc);
        try {
          const r = await api("/api/bmc/action", { method: "POST", body: JSON.stringify({ node_id: Number(b.dataset.bmc), action: act2 }) });
          const txt = String(r.output || r.power || r.ok || JSON.stringify(r)).slice(0, 400);
          if (out) out.textContent = act2 + ": " + txt;
          toast(`BMC ${act2} ✓`, "ok");
        } catch (e2) {
          const errTxt = String(e2.message || JSON.stringify(e2)).slice(0, 300);
          if (out) out.textContent = act2 + " ✗: " + errTxt;
          toast(`${act2}: ${e2.message}`, "bad");
        }
        b.disabled = false;
      });
      $$("#view [data-bmcdel]").forEach((b) => b.onclick = async () => { if (confirm("BMC verwijderen?")) { try { await api("/api/nodes", { method: "DELETE", body: JSON.stringify({ id: Number(b.dataset.bmcdel) }) }); toast("BMC verwijderd", "ok"); render(); } catch (e2) { toast(e2.message, "bad"); } } });
    };
    bindNodes();
    return;
  }
  if (route === "team") {
    $("#f-team").onsubmit = async (e) => {
      e.preventDefault();
      const f = new FormData(e.target);
      try { await api("/api/team", { method: "POST", body: JSON.stringify({ email: f.get("email"), password: f.get("password"), role: f.get("role") }) }); toast("Teamlid toegevoegd", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    };
    $$("#view [data-delu]").forEach((b) => b.onclick = async () => {
      if (!confirm("Teamlid verwijderen?")) return;
      try { await api("/api/team/" + b.dataset.delu, { method: "DELETE" }); toast("Teamlid verwijderd", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    });
    $$("#view [data-setpw]").forEach((b) => b.onclick = async () => {
      const pw = prompt("Nieuw wachtwoord (min. 10 tekens):");
      if (!pw || pw.length < 10) { if (pw !== null) toast("min. 10 tekens", "bad"); return; }
      try { await api("/api/team/" + b.dataset.setpw, { method: "PATCH", body: JSON.stringify({ password: pw }) }); toast("Wachtwoord gezet — sessies uitgelogd", "ok"); }
      catch (err) { toast(err.message, "bad"); }
    });
    $$("#view .rolepick").forEach((sel) => sel.onchange = async () => {
      try { await api("/api/team/" + sel.dataset.uid, { method: "PATCH", body: JSON.stringify({ role: sel.value }) }); toast("Rol bijgewerkt", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); render(); }
    });
  }
  if (route === "tickets") {
    $("#tk-new").onclick = async () => {
      try {
        await api("/api/tickets", { method: "POST", body: JSON.stringify({ action: "create", customer_id: Number($("#tk-cust").value || 0), subject: $("#tk-subject").value.trim(), priority: $("#tk-prio").value, body: $("#tk-body").value.trim() }) });
        toast("Ticket naar klant gestuurd", "ok"); render();
      } catch (err) { toast(err.message, "bad"); }
    };
    $$("#view [data-topen]").forEach((b) => b.onclick = async () => {
      const det = $("#tk-detail");
      if (det.dataset.open === b.dataset.topen) { det.style.display = "none"; det.dataset.open = ""; return; }
      try {
        const t = await api("/api/tickets?id=" + b.dataset.topen);
        det.dataset.open = b.dataset.topen;
        det.style.display = "block";
        det.innerHTML = `<div class="card"><h3>#${t.ticket.id} ${esc(t.ticket.subject)} <span class="mut2" style="font-size:12px">klant: ${esc(t.ticket.cust_name || "?")} (${esc(t.ticket.cust_email || "")})</span></h3>
          ${t.replies.map((r) => `<div class="kv-row"><span><b>${r.author === "admin" ? "🛠️ Jij" : "🧑 Klant"}</b> <span class="mut2" style="font-size:12px">${esc(r.created_at)}</span><br>${esc(r.body)}</span></div>`).join("") || `<p class="hint">Nog geen berichten.</p>`}
          ${t.ticket.status !== "closed" ? `<div style="display:grid;gap:6px;margin-top:8px"><textarea id="tk-reply" class="inp" rows="2" placeholder="Antwoord naar klant…"></textarea><div style="display:flex;gap:8px"><button class="c-btn sec" id="tk-send">Versturen</button><button class="c-btn sec" id="tk-close">Sluiten</button></div></div>` : `<p class="hint">Ticket gesloten. <button class="mini" id="tk-reopen">Heropenen</button></p>`}</div>`;
        const snd = $("#tk-send");
        if (snd) snd.onclick = async () => {
          try { await api("/api/tickets", { method: "POST", body: JSON.stringify({ action: "reply", id: t.ticket.id, body: $("#tk-reply").value.trim() }) }); toast("Antwoord verstuurd", "ok"); render(); }
          catch (err) { toast(err.message, "bad"); }
        };
        const cl = $("#tk-close");
        if (cl) cl.onclick = async () => {
          try { await api("/api/tickets", { method: "POST", body: JSON.stringify({ action: "status", id: t.ticket.id, status: "closed" }) }); toast("Ticket gesloten", "ok"); render(); }
          catch (err) { toast(err.message, "bad"); }
        };
        const ro = $("#tk-reopen");
        if (ro) ro.onclick = async () => {
          try { await api("/api/tickets", { method: "POST", body: JSON.stringify({ action: "status", id: t.ticket.id, status: "open" }) }); toast("Ticket heropend", "ok"); render(); }
          catch (err) { toast(err.message, "bad"); }
        };
      } catch (err) { toast(err.message, "bad"); }
    });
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
      try { const rr = await api("/api/portal/login", { method: "POST", body: JSON.stringify({ email: f.get("email"), password: f.get("password") }) }); csrf = rr.csrf || csrf; toast("Welkom!", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    };
    const po = $("#b-pout");
    if (po) po.onclick = async () => { try { await api("/api/portal/logout", { method: "POST" }); } catch (e) {} render(); };
    // ----- cloud: eigen VPS bouwen -----
    const eurB = window.__eur || ((x) => "€" + Number(x).toFixed(2).replace(".", ","));
    const pvPrice = () => {
      const el = $("#pv-price");
      if (!el) return;
      const PP = window.__pricing || { per_core: 1.5, per_gb_ram: 1, per_gb_disk: 0.15, per_ip: 1.5 };
      const cores = Number($("#pv-cores").value || 0), mem = Number($("#pv-mem").value || 0), disk = Number($("#pv-disk").value || 0), ip = $("#pv-ip") && $("#pv-ip").checked;
      const price = cores * PP.per_core + (mem / 1024) * PP.per_gb_ram + disk * PP.per_gb_disk + (ip ? PP.per_ip : 0);
      el.textContent = eurB(price);
    };
    ["#pv-cores", "#pv-mem", "#pv-disk", "#pv-ip"].forEach((sel) => { const e = $(sel); if (e) { e.oninput = pvPrice; e.onchange = pvPrice; } });
    const pvGo = $("#pv-go");
    if (pvGo) pvGo.onclick = async () => {
      const nm = $("#pv-name").value.trim();
      if (!nm) { toast("Naam vereist", "bad"); return; }
      try {
        const r = await api("/api/portal/cloud/vm", { method: "POST", body: JSON.stringify({ account_id: Number($("#pv-acc").value || 0), name: nm, cores: Number($("#pv-cores").value || 0), memory_mb: Number($("#pv-mem").value || 0), disk_gb: Number($("#pv-disk").value || 0), os: $("#pv-os").value, with_ip: $("#pv-ip").checked }) });
        toast(`VPS wordt gebouwd — ${eurB(r.price_eur)}/mnd. Je ziet hem zodra hij online is.`, "ok");
        render();
      } catch (err) { toast(err.message, "bad"); }
    };
    pvPrice();
    // ----- sub-klanten -----
    const scAdd = $("#sc-add");
    if (scAdd) scAdd.onclick = async () => {
      try {
        await api("/api/portal/subcustomers", { method: "POST", body: JSON.stringify({ action: "add", email: $("#sc-email").value.trim(), name: $("#sc-name").value.trim(), password: $("#sc-pw").value }) });
        toast("Sub-klant aangemaakt — kan nu inloggen", "ok");
        render();
      } catch (err) { toast(err.message, "bad"); }
    };
    $$("#view [data-psubdel]").forEach((b) => b.onclick = async () => {
      if (!confirm("Sub-klant verwijderen? Zijn servers blijven bestaan.")) return;
      try { await api("/api/portal/subcustomers", { method: "POST", body: JSON.stringify({ action: "delete", id: Number(b.dataset.psubdel) }) }); toast("Sub-klant verwijderd", "ok"); render(); }
      catch (err) { toast(err.message, "bad"); }
    });
    $$("#view [data-psubpw]").forEach((b) => b.onclick = async () => {
      const pw = prompt("Nieuw wachtwoord (min. 8 tekens):");
      if (!pw || pw.length < 8) { if (pw !== null) toast("min. 8 tekens", "bad"); return; }
      try { await api("/api/portal/subcustomers", { method: "POST", body: JSON.stringify({ action: "set_password", id: Number(b.dataset.psubpw), password: pw }) }); toast("Wachtwoord gezet", "ok"); }
      catch (err) { toast(err.message, "bad"); }
    });
    const ptn = $("#pt-new");
    if (ptn) ptn.onclick = async () => {
      try {
        await api("/api/portal/tickets", { method: "POST", body: JSON.stringify({ action: "create", subject: $("#pt-subject").value.trim(), body: $("#pt-body").value.trim(), priority: $("#pt-prio").value }) });
        toast("Ticket geopend", "ok"); render();
      } catch (err) { toast(err.message, "bad"); }
    };
    $$("#view [data-pticket]").forEach((row) => row.onclick = async () => {
      const det = $("#pt-detail");
      if (det.dataset.open === row.dataset.pticket) { det.style.display = "none"; det.dataset.open = ""; return; }
      try {
        const t = await api("/api/portal/tickets?id=" + row.dataset.pticket);
        det.dataset.open = row.dataset.pticket;
        det.style.display = "block";
        det.innerHTML = `
          <div class="card"><h3>#${t.ticket.id} ${esc(t.ticket.subject)}</h3>
          ${t.replies.map((r) => `<div class="kv-row"><span><b>${r.author === "admin" ? "🛠️ Host" : "🧑 Jij"}</b> <span class="mut2" style="font-size:12px">${esc(r.created_at)}</span><br>${esc(r.body)}</span></div>`).join("") || `<p class="hint">Nog geen berichten.</p>`}
          ${t.ticket.status !== "closed" ? `<div style="display:grid;gap:6px;margin-top:8px"><textarea id="pt-reply" class="inp" rows="2" placeholder="Antwoorden…"></textarea><button class="c-btn sec" id="pt-send">Versturen</button></div>` : `<p class="hint">Ticket gesloten.</p>`}</div>`;
        const snd = $("#pt-send");
        if (snd) snd.onclick = async () => {
          try { await api("/api/portal/tickets", { method: "POST", body: JSON.stringify({ action: "reply", id: t.ticket.id, body: $("#pt-reply").value.trim() }) }); toast("Verstuurd", "ok"); render(); }
          catch (err) { toast(err.message, "bad"); }
        };
      } catch (err) { toast(err.message, "bad"); }
    });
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
  if (route === "cloud") bindServers();
  if (route === "rdns") bindRdns();
  if (route === "ipam") bindIPAM();
  if (route === "betalingen") {} /* read-only */
  if (route === "server") bindServerDetail();
  if (route === "server") {
    // server-route is geen view-key: handmatig renderen (views.server heeft params nodig)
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

function bindRdns() {
  const zf = $("#rdns-zonefilter");
  if (zf) zf.onchange = () => {
    const z = zf.value;
    $$("#view .zone-block").forEach((b) => b.style.display = (!z || b.dataset.zone === z) ? "" : "none");
  };
  const sf = $("#rdns-subnet-form");
  if (sf) {
    $("#b-subnet").onclick = () => { sf.style.display = sf.style.display === "none" ? "block" : "none"; };
    $("#sn-cancel").onclick = () => { sf.style.display = "none"; };
    $("#sn-go").onclick = async () => {
      const cidr = $("#sn-cidr").value.trim();
      if (!cidr) { toast("Vul een CIDR in", "bad"); return; }
      try {
        const r = await api("/api/rdns/zone", { method: "POST", body: JSON.stringify({ cidr, ns1: $("#sn-ns1").value.trim(), ns2: $("#sn-ns2").value.trim() }) });
        toast(r.created ? `Zone ${r.zone} aangemaakt in PowerDNS` : r.msg || "Zone bestond al", "ok");
        sf.style.display = "none";
        render();
      } catch (e) { toast(e.message, "bad"); }
    };
  }
  $$("#view .rdnsfree").forEach((b) => b.onclick = async () => {
    const cur = b.dataset.rdns || "";
    const h = prompt(`PTR voor ${b.dataset.ip}\n(leeg = wissen → default hosted-by PTR):`, cur);
    if (h === null) return;
    try {
      const r = await api("/api/rdns/set", { method: "POST", body: JSON.stringify({ ip: b.dataset.ip, hostname: h.trim() }) });
      toast(`rDNS ${r.ip} → ${r.rdns}`, "ok");
      render();
    } catch (e) { toast(e.message || "rDNS-wijziging mislukt", "err"); }
  });
}

function bindIPAM() {
  const f = $("#f-pool");
  if (f) f.onsubmit = async (e) => {
    e.preventDefault();
    const fd = new FormData(f);
    try {
      const r = await api("/api/ipam/pool", { method: "POST", body: JSON.stringify({ name: fd.get("name"), cidr: fd.get("cidr"), gateway: fd.get("gateway"), purpose: fd.get("purpose"), seed: fd.get("seed") === "on", action: "add" }) });
      toast(`Pool toegevoegd${r.seeded ? ` · ${r.seeded} adressen gevuld` : ""}`, "ok");
      render();
    } catch (err) { toast(err.message, "bad"); }
  };
  $$("#view [data-poolseed]").forEach((b) => b.onclick = async () => {
    try { const r = await api("/api/ipam/pool", { method: "POST", body: JSON.stringify({ id: Number(b.dataset.poolseed), action: "seed" }) }); toast(`${r.seeded} adressen gevuld`, "ok"); render(); } catch (err) { toast(err.message, "bad"); }
  });
  $$("#view [data-pooldel]").forEach((b) => b.onclick = async () => {
    if (confirm("Pool verwijderen?")) { try { await api("/api/ipam/pool", { method: "POST", body: JSON.stringify({ id: Number(b.dataset.pooldel), action: "delete" }) }); toast("Pool verwijderd", "ok"); render(); } catch (err) { toast(err.message, "bad"); } }
  });
}
function bindServerDetail() {
  $$("#view .p-actions button").forEach((b) => b.onclick = () => {
    const a = b.dataset.act;
    const asks = { shutdown: "VM netjes uitzetten?? Klik OK om door te gaan.", reboot: "VM herstarten? Korte onderbreking. Doorgaan?", stop: "FORCE STOP: VM direct uit, niet netjes. Doorgaan?" };
    if (asks[a] && !confirm(asks[a])) return;
    act(new URLSearchParams(location.hash.split("?")[1] || "").get("id"), a);
  });
  $$("#view .rdnsedit").forEach((b) => b.onclick = async () => {
    const cur = b.dataset.rdns || "";
    const h = prompt(`rDNS voor ${b.dataset.ip}\n(leeg = wissen):`, cur);
    if (h === null) return;
    try {
      const r = await api("/api/servers/rdns", { method: "POST", body: JSON.stringify({ server_id: Number(b.dataset.id), hostname: h.trim() }) });
      toast(`rDNS ${r.ip} → ${r.rdns}`, "ok");
      render();
    } catch (e) { toast(e.message, "bad"); }
  });

  const pb = $("#b-pwreset");
  if (pb) pb.onclick = async () => {
    if (!confirm("Root-wachtwoord resetten via de guest-agent?")) return;
    try {
      const r = await api("/api/vps/job", { method: "POST", body: JSON.stringify({ server_id: Number(pb.dataset.id), job_type: "password_reset" }) });
      toast(`Reset-job ${r.job_id} in de queue`, "ok");
      render();
    } catch (e) { toast(e.message, "bad"); }
  };
  const rb = $("#b-reins");
  if (rb) rb.onclick = async () => {
    const sel = $("#sel-reins");
    const os = sel ? sel.value : "debian-12";
    if (!confirm(`Herinstalleer met ${os}? De VM wordt gestopt, de installer-ISO geboot. Data raakt weg!`)) return;
    try {
      const r = await api("/api/vps/job", { method: "POST", body: JSON.stringify({ server_id: Number(rb.dataset.id), job_type: "reinstall", os }) });
      toast(`Herinstallatie-job ${r.job_id} in de queue`, "ok");
      render();
    } catch (e) { toast(e.message, "bad"); }
  };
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
