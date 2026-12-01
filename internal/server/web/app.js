"use strict";
// ProgNEXT Web Console (sunucu yönetim paneli)
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const T = window.T || ((s) => s);
const LOC = window.LANG === "en" ? "en-GB" : "tr-TR";
let me = null, devices = [];

async function api(method, url, body) {
  const opt = { method, headers: { "X-Istek": "1" }, credentials: "same-origin" };
  if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
  const r = await fetch(url, opt);
  let data = null;
  try { data = await r.json(); } catch {}
  if (r.status === 401 && url !== "/api/admin/login") { showLogin(); throw new Error(T("oturum açın")); }
  if (!r.ok) throw new Error((data && data.error) || ("Hata " + r.status));
  return data;
}

function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else e.setAttribute(k, v);
  }
  for (const k of kids) e.append(k instanceof Node ? k : document.createTextNode(k ?? ""));
  return e;
}

function fmtTime(t) { return t ? new Date(t * 1000).toLocaleString(LOC) : "—"; }
function fmtDur(a, b) {
  if (!b) return T("devam ediyor");
  let s = b - a; if (s < 60) return s + " " + T("sn");
  const m = Math.floor(s / 60); if (m < 60) return m + " " + T("dk");
  return Math.floor(m / 60) + " " + T("sa") + " " + (m % 60) + " " + T("dk");
}
function ago(t) {
  if (!t) return "—";
  const s = Math.floor(Date.now() / 1000) - t;
  if (s < 90) return T("az önce");
  if (s < 3600) return Math.floor(s / 60) + " " + T("dk önce");
  if (s < 86400) return Math.floor(s / 3600) + " " + T("sa önce");
  return Math.floor(s / 86400) + " " + T("gün önce");
}
const fmtId = (id) => (id || "").replace(/^(\d{3})(\d{3})(\d{3})$/, "$1 $2 $3");

// CSV dışa aktarma (Excel Türkçe karakterleri doğru açsın diye BOM'lu, ; ayraçlı)
function downloadCSV(name, head, rows) {
  const q = (v) => '"' + String(v ?? "").replace(/"/g, '""') + '"';
  const csv = "﻿" + [head, ...rows].map(r => r.map(q).join(";")).join("\r\n");
  const a = el("a", { href: URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" })), download: name });
  document.body.append(a); a.click(); a.remove();
}

function showLogin() { $("#app").classList.add("hidden"); $("#login").classList.remove("hidden"); }

$("#loginForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = new FormData(e.target);
  $("#loginErr").textContent = "";
  try {
    await api("POST", "/api/admin/login", { username: f.get("username"), password: f.get("password") });
    e.target.reset();
    start();
  } catch (err) { $("#loginErr").textContent = err.message; }
});

$("#logout").addEventListener("click", async () => { await api("POST", "/api/admin/logout"); showLogin(); });

// Dil seçici (giriş ekranı ve yan menü)
$$(".langsw").forEach(sw => {
  for (const [l, n] of [["tr", "TR"], ["en", "EN"]]) {
    sw.append(el("button", { type: "button", class: "lang" + (window.LANG === l ? " on" : ""), onclick: () => window.setLang && window.setLang(l) }, n));
  }
});
$("#logsToggle").addEventListener("click", () => $("#side").classList.toggle("logs-closed"));
$("#sideToggle").addEventListener("click", () => $("#side").classList.toggle("open"));

async function start() {
  try { me = await api("GET", "/api/admin/me"); } catch { return; }
  $("#login").classList.add("hidden");
  $("#app").classList.remove("hidden");
  $("#meName").textContent = me.user.username + (me.user.role === "admin" ? " (" + T("yönetici") + ")" : "");
  $$(".adminOnly").forEach(x => x.classList.toggle("hidden", me.user.role !== "admin"));
  $("#srvVersion").textContent = me.version;
  $("#srvOnline").textContent = me.online;
  $("#srvFp").textContent = me.fingerprint.match(/.{1,2}/g).join(":");
  route();
  if (me.user.role === "admin") alarmBadge();
}

const TITLES = {
  hosgeldin: ["", "Hoş geldiniz"], cihazlar: ["", "Cihazlar"], gruplar: ["", "Gruplar"],
  kayitlar: ["Loglar / ", "Bağlantı"], dosya: ["Loglar / ", "Dosya"], alarm: ["Loglar / ", "Alarm"], console: ["Loglar / ", "Console"],
  kullanicilar: ["", "Kullanıcılar"], guncelleme: ["", "Güncelleme"], ayarlar: ["", "Ayarlar"],
};
function route() {
  let tab = location.hash.slice(1) || "hosgeldin";
  if (!TITLES[tab]) tab = "hosgeldin";
  if (me && me.user.role !== "admin" && tab !== "ayarlar") tab = "ayarlar";
  $$("main > section").forEach(s => s.classList.toggle("hidden", s.id !== "tab-" + tab));
  $$(".snav a").forEach(a => a.classList.toggle("active", a.dataset.tab === tab));
  $("#crumb1").textContent = T(TITLES[tab][0].replace(" / ", "")) + (TITLES[tab][0] ? " / " : "");
  $("#crumb2").textContent = T(TITLES[tab][1]);
  $("#side").classList.remove("open");
  if (tab === "hosgeldin") loadDash();
  if (tab === "cihazlar" || tab === "gruplar") loadDevices();
  if (tab === "kayitlar") loadLogs();
  if (tab === "dosya" || tab === "alarm" || tab === "console") loadEvents(tab);
  if (tab === "kullanicilar") loadUsers();
  if (tab === "ayarlar") loadSettings();
  if (tab === "guncelleme") loadUpdate();
}
window.addEventListener("hashchange", route);

// ---- Hoş geldiniz ----
async function loadDash() {
  try {
    const s = await api("GET", "/api/admin/summary");
    $("#stDevices").textContent = s.devices; $("#stOnline").textContent = s.online;
    $("#stSessions").textContent = s.sessions24; $("#stFiles").textContent = s.files24; $("#stAlarms").textContent = s.alarms24;
  } catch { return; }
  try {
    const ls = await api("GET", "/api/admin/logs?limit=8");
    $("#dashLogs").replaceChildren(...(ls.length ? ls.map(l => el("div", { class: "dline" },
      el("span", { class: "dot" + (l.status === "bağlandı" ? " on" : "") }),
      el("span", { class: "grow" }, el("b", {}, l.client_name || "?"), " → ", el("span", { class: "mono" }, fmtId(l.target_id)), " ", el("span", { class: "muted" }, l.target_name || "")),
      el("span", { class: "muted" }, ago(l.started)))) : [el("p", { class: "muted" }, "Kayıt yok.")]));
    const al = await api("GET", "/api/admin/events?kind=alarm&limit=8");
    $("#dashAlarms").replaceChildren(...(al.length ? al.map(a => el("div", { class: "dline" },
      el("span", { class: "dot bad" }),
      el("span", { class: "grow" }, el("b", {}, T(a.action)), " ", el("span", { class: "muted" }, [a.device && fmtId(a.device), a.actor, a.ip].filter(Boolean).join(" · "))),
      el("span", { class: "muted" }, ago(a.ts)))) : [el("p", { class: "muted" }, "Alarm yok.")]));
  } catch {}
}
async function alarmBadge() {
  try {
    const al = await api("GET", "/api/admin/events?kind=alarm&limit=100&since=" + (Math.floor(Date.now() / 1000) - 86400));
    $("#alarmBadge").textContent = al.length > 99 ? "99+" : al.length;
    $("#alarmBadge").classList.toggle("hidden", !al.length);
  } catch {}
}

// ---- Güncelleme ----
async function loadUpdate() {
  let u;
  try { u = await api("GET", "/api/admin/update"); } catch { return; }
  const m = u.manifest;
  $("#updCurrent").replaceChildren(m
    ? el("span", {}, el("b", {}, T("Sürüm") + " " + m.version), ` · ${(m.size / 1048576).toFixed(1)} MB · ${fmtTime(m.created)} · SHA-256 `, el("code", {}, m.sha256.slice(0, 16) + "…"))
    : "Yayımlanmış güncelleme yok.");
  $("#updAuto").checked = u.auto;
  const tb = $("#updVersions"); tb.replaceChildren();
  const entries = Object.entries(u.versions).sort((a, b) => b[0].localeCompare(a[0], "tr", { numeric: true }));
  if (!entries.length) tb.append(el("p", { class: "muted" }, "Kayıtlı cihaz yok."));
  for (const [v, n] of entries) {
    const old = m && v !== m.version;
    tb.append(el("div", { class: "row", style: "padding:3px 0; margin:0" },
      el("span", { class: "tag" + (old ? " bad" : "") }, v || "?"), el("span", {}, `${n} ${T("cihaz")}`),
      old ? el("span", { class: "muted" }, "güncelleme bekliyor") : ""));
  }
}
$("#updUpload").addEventListener("click", async () => {
  const f = $("#updFile").files[0];
  if (!f) { $("#updMsg").textContent = T("Önce .pnu dosyasını seçin."); return; }
  $("#updMsg").textContent = T("Yükleniyor…");
  try {
    const r = await fetch("/api/admin/update", { method: "POST", headers: { "X-Istek": "1", "Content-Type": "application/octet-stream" }, body: f });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(d.error || ("Hata " + r.status));
    $("#updMsg").textContent = T("Sürüm") + " " + d.manifest.version + " " + T("yayımlandı.");
    $("#updFile").value = "";
    loadUpdate();
  } catch (e) { $("#updMsg").textContent = e.message; }
});
$("#updDelete").addEventListener("click", async () => {
  if (!confirm("Yayımlanan güncelleme kaldırılsın mı? Cihazlar mevcut sürümlerinde kalır.")) return;
  try { await api("DELETE", "/api/admin/update"); $("#updMsg").textContent = T("Kaldırıldı."); loadUpdate(); } catch (e) { alert(e.message); }
});
$("#updAuto").addEventListener("change", async (e) => {
  try { await api("PUT", "/api/admin/update/auto", { auto: e.target.checked }); }
  catch (err) { alert(err.message); e.target.checked = !e.target.checked; }
});

// ---- Cihazlar ve gruplar ----
async function loadDevices() {
  try { devices = await api("GET", "/api/admin/devices"); } catch (e) { return; }
  const groups = [...new Set(devices.map(d => d.group).filter(Boolean))].sort((a, b) => a.localeCompare(b, "tr"));
  const gs = $("#devGroup"), cur = gs.value;
  gs.replaceChildren(el("option", { value: "" }, T("Tümü")), el("option", { value: "\u0000" }, T("Grupsuz")), ...groups.map(g => el("option", { value: g }, g)));
  gs.value = [...gs.options].some(o => o.value === cur) ? cur : "";
  $("#groupList").replaceChildren(...groups.map(g => el("option", { value: g })));
  renderDevices();
  renderGroups(groups);
}
function renderDevices() {
  const q = $("#devFilter").value.trim().toLowerCase();
  const onlyOn = $("#devOnlyOnline").checked, g = $("#devGroup").value;
  const rows = devices.filter(d => (!onlyOn || d.online) && (!g || (g === "\u0000" ? !d.group : d.group === g)) &&
    (!q || [d.id, d.alias, d.hostname, d.group, d.last_ip].join(" ").toLowerCase().includes(q)));
  const tb = $("#devRows"); tb.replaceChildren();
  for (const d of rows) {
    tb.append(el("tr", {},
      el("td", {}, el("span", { class: "dot" + (d.online ? " on" : ""), title: T(d.online ? "çevrimiçi" : "çevrimdışı") })),
      el("td", { class: "mono" }, fmtId(d.id)),
      el("td", {}, d.alias || "—", d.blocked ? el("span", { class: "tag bad" }, T("engelli")) : ""),
      el("td", {}, d.hostname),
      el("td", {}, d.group ? el("span", { class: "tag" }, d.group) : ""),
      el("td", {}, el("span", { class: "tag" }, T(d.service ? "gözetimsiz" : "geçici"))),
      el("td", { class: "mono" }, d.last_ip),
      el("td", { title: fmtTime(d.last_seen) }, d.online ? T("şimdi") : ago(d.last_seen)),
      el("td", {}, d.version),
      el("td", { class: "acts" }, el("a", { href: "#", onclick: (e) => { e.preventDefault(); editDevice(d); } }, T("Düzenle")),
        el("a", { href: "#kayitlar", onclick: () => { $("#logTarget").value = d.id; } }, T("Loglar")))
    ));
  }
  if (!rows.length) tb.append(el("tr", {}, el("td", { colspan: 10, class: "muted" }, T("Kayıt yok."))));
  const on = devices.filter(d => d.online).length;
  $("#devSummary").textContent = `${devices.length} ${T("cihaz")} · ${on} ${T("çevrimiçi")}`;
}
function renderGroups(groups) {
  const tb = $("#groupRows"); tb.replaceChildren();
  const rows = [...groups.map(g => [g, devices.filter(d => d.group === g)]), [null, devices.filter(d => !d.group)]].filter(r => r[1].length);
  for (const [g, ds] of rows) {
    tb.append(el("tr", {},
      el("td", {}, el("a", { href: "#cihazlar", onclick: () => { setTimeout(() => { $("#devGroup").value = g ?? "\u0000"; renderDevices(); }, 50); } }, g || T("Grupsuz"))),
      el("td", {}, ds.length), el("td", {}, ds.filter(d => d.online).length), el("td", {}, ds.filter(d => d.service).length)));
  }
  if (!rows.length) tb.append(el("tr", {}, el("td", { colspan: 4, class: "muted" }, T("Kayıt yok."))));
}
$("#devFilter").addEventListener("input", renderDevices);
$("#devOnlyOnline").addEventListener("change", renderDevices);
$("#devGroup").addEventListener("change", renderDevices);

let editing = null;
function editDevice(d) {
  editing = d;
  const f = $("#devForm");
  $("#devDlgId").textContent = fmtId(d.id);
  f.alias.value = d.alias; f.group.value = d.group; f.note.value = d.note; f.blocked.checked = d.blocked;
  $("#devDialog").showModal();
}
$("#devDialog").addEventListener("close", async () => {
  const v = $("#devDialog").returnValue, f = $("#devForm");
  try {
    if (v === "save") {
      await api("PATCH", "/api/admin/devices/" + editing.id, { alias: f.alias.value, group: f.group.value, note: f.note.value, blocked: f.blocked.checked });
    } else if (v === "delete") {
      if (!confirm(`${editing.id} ${T("silinsin mi? Cihaz tekrar bağlanırsa yeni bir ID alır.")}`)) return;
      await api("DELETE", "/api/admin/devices/" + editing.id);
    } else return;
    loadDevices();
  } catch (e) { alert(e.message); }
});

// ---- Bağlantı logları ----
let lastLogs = [];
async function loadLogs() {
  const t = $("#logTarget").value.trim().replace(/\s/g, "");
  try { lastLogs = await api("GET", "/api/admin/logs?limit=1000" + (t ? "&target=" + encodeURIComponent(t) : "")); } catch { return; }
  const tb = $("#logRows"); tb.replaceChildren();
  for (const l of lastLogs) {
    tb.append(el("tr", {},
      el("td", {}, fmtTime(l.started)),
      el("td", {}, fmtDur(l.started, l.ended)),
      el("td", {}, el("span", { class: "mono" }, fmtId(l.target_id)), " ", el("span", { class: "muted" }, l.target_name)),
      el("td", {}, l.client_name),
      el("td", {}, l.client_user || "—"),
      el("td", { class: "mono" }, l.client_ip),
      el("td", { title: l.error }, el("span", { class: "tag" + (l.status === "bağlandı" ? " ok" : l.status === "reddedildi" ? " bad" : "") }, T(l.status)), l.error ? " " + l.error : "")
    ));
  }
  if (!lastLogs.length) tb.append(el("tr", {}, el("td", { colspan: 7, class: "muted" }, T("Kayıt yok."))));
}
$("#logRefresh").addEventListener("click", loadLogs);
$("#logTarget").addEventListener("change", loadLogs);
$("#logCsv").addEventListener("click", () => downloadCSV("prognext-baglanti.csv",
  [T("Başlangıç"), T("Bitiş"), T("Hedef"), T("Hedef ad"), T("Bağlanan"), T("Kullanıcı"), "IP", T("Durum"), T("Hata")],
  lastLogs.map(l => [fmtTime(l.started), l.ended ? fmtTime(l.ended) : "", l.target_id, l.target_name, l.client_name, l.client_user, l.client_ip, l.status, l.error])));

// ---- Dosya / Alarm / Console logları ----
const evData = {};
function evSection(tab) {
  const sec = $("#tab-" + tab);
  if (!sec.querySelector(".evRows")) {
    sec.append($("#evTpl").content.cloneNode(true));
    $(".evRefresh", sec).addEventListener("click", () => loadEvents(tab));
    $(".evSince", sec).addEventListener("change", () => loadEvents(tab));
    $(".evQ", sec).addEventListener("change", () => loadEvents(tab));
    $(".evCsv", sec).addEventListener("click", () => downloadCSV("prognext-" + tab + ".csv",
      [T("Zaman"), T("İşlem"), T("Cihaz"), T("Kişi"), "IP", T("Ayrıntı")],
      (evData[tab] || []).map(e => [fmtTime(e.ts), e.action, e.device, e.actor, e.ip, e.detail])));
  }
  return sec;
}
async function loadEvents(tab) {
  const sec = evSection(tab), kind = sec.dataset.kind;
  const days = +$(".evSince", sec).value;
  const since = days ? Math.floor(Date.now() / 1000) - days * 86400 : 0;
  let ev;
  try { ev = await api("GET", `/api/admin/events?kind=${kind}&limit=1000&since=${since}&q=${encodeURIComponent($(".evQ", sec).value.trim())}`); } catch { return; }
  evData[tab] = ev;
  const tb = $(".evRows", sec); tb.replaceChildren();
  for (const e of ev) {
    tb.append(el("tr", {},
      el("td", {}, fmtTime(e.ts)),
      el("td", {}, kind === "alarm" ? el("span", { class: "tag bad" }, T(e.action)) : T(e.action)),
      el("td", { class: "mono" }, fmtId(e.device) || "—"),
      el("td", {}, e.actor || "—"),
      el("td", { class: "mono" }, e.ip || "—"),
      el("td", { class: "wrapcell" }, e.detail)));
  }
  if (!ev.length) tb.append(el("tr", {}, el("td", { colspan: 6, class: "muted" }, T("Kayıt yok."))));
  if (kind === "alarm") alarmBadge();
}

// ---- Kullanıcılar ----
async function loadUsers() {
  let us;
  try { us = await api("GET", "/api/admin/users"); } catch { return; }
  const tb = $("#userRows"); tb.replaceChildren();
  for (const u of us) {
    const role = el("select", {}, el("option", { value: "user" }, T("Kullanıcı")), el("option", { value: "admin" }, T("Yönetici")));
    role.value = u.role;
    const dis = el("input", { type: "checkbox" }); dis.checked = u.disabled;
    const save = async (pw) => {
      try { await api("PATCH", "/api/admin/users/" + u.id, { role: role.value, disabled: dis.checked, password: pw || "" }); loadUsers(); }
      catch (e) { alert(e.message); loadUsers(); }
    };
    role.addEventListener("change", () => save());
    dis.addEventListener("change", () => save());
    tb.append(el("tr", {},
      el("td", {}, el("b", {}, u.username)),
      el("td", {}, role),
      el("td", {}, el("label", { class: "inline" }, dis, T("devre dışı"))),
      el("td", {}, fmtTime(u.created)),
      el("td", { class: "acts" },
        el("a", { href: "#", onclick: (e) => { e.preventDefault(); const p = prompt("Yeni parola (en az 8 karakter):"); if (p) save(p); } }, T("Parola")),
        el("a", { href: "#", class: "danger", onclick: async (e) => {
          e.preventDefault();
          if (!confirm(u.username + " " + T("silinsin mi?"))) return;
          try { await api("DELETE", "/api/admin/users/" + u.id); loadUsers(); } catch (err) { alert(err.message); }
        } }, T("Sil")))
    ));
  }
}
$("#userForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = new FormData(e.target);
  try { await api("POST", "/api/admin/users", Object.fromEntries(f)); e.target.reset(); loadUsers(); }
  catch (err) { alert(err.message); }
});

// ---- Ayarlar ----
async function loadSettings() {
  if (me.user.role !== "admin") return;
  try {
    const s = await api("GET", "/api/admin/settings");
    $("#setRequireLogin").checked = s.require_login;
    $("#setRetention").value = String(s.retention_days || 365);
  } catch {}
}
$("#setRetention").addEventListener("change", async (e) => {
  try { await api("PUT", "/api/admin/settings", { retention_days: +e.target.value }); $("#purgeMsg").textContent = T("Kaydedildi"); }
  catch (err) { alert(err.message); loadSettings(); }
});
async function purge(all) {
  if (all && !confirm("Tüm bağlantı, dosya, alarm ve console günlükleri kalıcı olarak silinsin mi? Bu işlem geri alınamaz.")) return;
  try { const r = await api("POST", "/api/admin/logs/purge", { all }); $("#purgeMsg").textContent = r.deleted + " " + T("kayıt silindi."); }
  catch (err) { $("#purgeMsg").textContent = err.message; }
}
$("#purgeOld").addEventListener("click", () => purge(false));
$("#purgeAll").addEventListener("click", () => purge(true));
$("#setRequireLogin").addEventListener("change", async (e) => {
  try { await api("PUT", "/api/admin/settings", { require_login: e.target.checked }); }
  catch (err) { alert(err.message); e.target.checked = !e.target.checked; }
});
$("#pwForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = new FormData(e.target);
  try { await api("POST", "/api/admin/password", { old: f.get("old"), new: f.get("new") }); $("#pwMsg").textContent = T("Parola değiştirildi."); e.target.reset(); }
  catch (err) { $("#pwMsg").textContent = err.message; }
});

setInterval(() => {
  if ($("#app").classList.contains("hidden") || $("#devDialog").open) return;
  const h = location.hash || "#hosgeldin";
  if (h === "#cihazlar") loadDevices();
  if (h === "#hosgeldin") loadDash();
}, 10000);
start().catch(showLogin);
