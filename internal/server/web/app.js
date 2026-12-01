"use strict";
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
let me = null, devices = [];

async function api(method, url, body) {
  const opt = { method, headers: { "X-Istek": "1" }, credentials: "same-origin" };
  if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
  const r = await fetch(url, opt);
  let data = null;
  try { data = await r.json(); } catch {}
  if (r.status === 401 && url !== "/api/admin/login") { showLogin(); throw new Error("oturum açın"); }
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

function fmtTime(t) { return t ? new Date(t * 1000).toLocaleString("tr-TR") : "—"; }
function fmtDur(a, b) {
  if (!b) return "devam ediyor";
  let s = b - a; if (s < 60) return s + " sn";
  const m = Math.floor(s / 60); if (m < 60) return m + " dk";
  return Math.floor(m / 60) + " sa " + (m % 60) + " dk";
}
function ago(t) {
  if (!t) return "—";
  const s = Math.floor(Date.now() / 1000) - t;
  if (s < 90) return "az önce";
  if (s < 3600) return Math.floor(s / 60) + " dk önce";
  if (s < 86400) return Math.floor(s / 3600) + " sa önce";
  return Math.floor(s / 86400) + " gün önce";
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

async function start() {
  try { me = await api("GET", "/api/admin/me"); } catch { return; }
  $("#login").classList.add("hidden");
  $("#app").classList.remove("hidden");
  $("#meName").textContent = me.user.username + (me.user.role === "admin" ? " (yönetici)" : "");
  $$(".adminOnly").forEach(x => x.classList.toggle("hidden", me.user.role !== "admin"));
  $("#srvVersion").textContent = me.version;
  $("#srvOnline").textContent = me.online;
  $("#srvFp").textContent = me.fingerprint.match(/.{1,2}/g).join(":");
  route();
}

function route() {
  let tab = location.hash.slice(1) || "cihazlar";
  if (me && me.user.role !== "admin" && tab !== "ayarlar") tab = "ayarlar";
  $$("main > section").forEach(s => s.classList.toggle("hidden", s.id !== "tab-" + tab));
  $$("nav a").forEach(a => a.classList.toggle("active", a.dataset.tab === tab));
  if (tab === "cihazlar") loadDevices();
  if (tab === "kayitlar") loadLogs();
  if (tab === "kullanicilar") loadUsers();
  if (tab === "ayarlar") loadSettings();
  if (tab === "guncelleme") loadUpdate();
}

// ---- Güncelleme ----
async function loadUpdate() {
  let u;
  try { u = await api("GET", "/api/admin/update"); } catch { return; }
  const m = u.manifest;
  $("#updCurrent").replaceChildren(m
    ? el("span", {}, el("b", {}, "Sürüm " + m.version), ` · ${(m.size / 1048576).toFixed(1)} MB · ${fmtTime(m.created)} derlendi · SHA-256 `, el("code", {}, m.sha256.slice(0, 16) + "…"))
    : "Yayımlanmış güncelleme yok.");
  $("#updAuto").checked = u.auto;
  const tb = $("#updVersions"); tb.replaceChildren();
  const entries = Object.entries(u.versions).sort((a, b) => b[0].localeCompare(a[0], "tr", { numeric: true }));
  if (!entries.length) tb.append(el("p", { class: "muted" }, "Kayıtlı cihaz yok."));
  for (const [v, n] of entries) {
    const old = m && v !== m.version;
    tb.append(el("div", { class: "row", style: "padding:3px 0" },
      el("span", { class: "tag" + (old ? " bad" : "") }, v || "?"), el("span", {}, `${n} cihaz`),
      old ? el("span", { class: "muted" }, "güncelleme bekliyor") : ""));
  }
}
$("#updUpload").addEventListener("click", async () => {
  const f = $("#updFile").files[0];
  if (!f) { $("#updMsg").textContent = "Önce .pnu dosyasını seçin."; return; }
  $("#updMsg").textContent = "Yükleniyor…";
  try {
    const r = await fetch("/api/admin/update", { method: "POST", headers: { "X-Istek": "1", "Content-Type": "application/octet-stream" }, body: f });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(d.error || ("Hata " + r.status));
    $("#updMsg").textContent = "Sürüm " + d.manifest.version + " yayımlandı.";
    $("#updFile").value = "";
    loadUpdate();
  } catch (e) { $("#updMsg").textContent = e.message; }
});
$("#updDelete").addEventListener("click", async () => {
  if (!confirm("Yayımlanan güncelleme kaldırılsın mı? Cihazlar mevcut sürümlerinde kalır.")) return;
  try { await api("DELETE", "/api/admin/update"); $("#updMsg").textContent = "Kaldırıldı."; loadUpdate(); } catch (e) { alert(e.message); }
});
$("#updAuto").addEventListener("change", async (e) => {
  try { await api("PUT", "/api/admin/update/auto", { auto: e.target.checked }); }
  catch (err) { alert(err.message); e.target.checked = !e.target.checked; }
});
window.addEventListener("hashchange", route);

// ---- Cihazlar ----
async function loadDevices() {
  try { devices = await api("GET", "/api/admin/devices"); } catch (e) { return; }
  renderDevices();
}
function renderDevices() {
  const q = $("#devFilter").value.trim().toLowerCase();
  const onlyOn = $("#devOnlyOnline").checked;
  const rows = devices.filter(d => (!onlyOn || d.online) &&
    (!q || [d.id, d.alias, d.hostname, d.group, d.last_ip].join(" ").toLowerCase().includes(q)));
  const tb = $("#devRows"); tb.replaceChildren();
  for (const d of rows) {
    tb.append(el("tr", {},
      el("td", {}, el("span", { class: "dot" + (d.online ? " on" : ""), title: d.online ? "çevrimiçi" : "çevrimdışı" })),
      el("td", { class: "mono" }, d.id.replace(/(\d{3})(?=\d)/g, "$1 ")),
      el("td", {}, d.alias || "—", d.blocked ? el("span", { class: "tag bad" }, " engelli") : ""),
      el("td", {}, d.hostname),
      el("td", {}, d.group),
      el("td", {}, el("span", { class: "tag" }, d.service ? "gözetimsiz" : "geçici")),
      el("td", { class: "mono" }, d.last_ip),
      el("td", { title: fmtTime(d.last_seen) }, d.online ? "şimdi" : ago(d.last_seen)),
      el("td", {}, d.version),
      el("td", {}, el("button", { class: "small ghost", onclick: () => editDevice(d) }, "Düzenle"),
        " ", el("button", { class: "small ghost", onclick: () => { $("#logTarget").value = d.id; location.hash = "kayitlar"; } }, "Kayıtlar"))
    ));
  }
  const on = devices.filter(d => d.online).length;
  $("#devSummary").textContent = `${devices.length} cihaz · ${on} çevrimiçi`;
}
$("#devFilter").addEventListener("input", renderDevices);
$("#devOnlyOnline").addEventListener("change", renderDevices);

let editing = null;
function editDevice(d) {
  editing = d;
  const f = $("#devForm");
  $("#devDlgId").textContent = d.id;
  f.alias.value = d.alias; f.group.value = d.group; f.note.value = d.note; f.blocked.checked = d.blocked;
  $("#devDialog").showModal();
}
$("#devDialog").addEventListener("close", async () => {
  const v = $("#devDialog").returnValue, f = $("#devForm");
  try {
    if (v === "save") {
      await api("PATCH", "/api/admin/devices/" + editing.id, { alias: f.alias.value, group: f.group.value, note: f.note.value, blocked: f.blocked.checked });
    } else if (v === "delete") {
      if (!confirm(`${editing.id} silinsin mi? Cihaz tekrar bağlanırsa yeni bir ID alır.`)) return;
      await api("DELETE", "/api/admin/devices/" + editing.id);
    } else return;
    loadDevices();
  } catch (e) { alert(e.message); }
});

// ---- Kayıtlar ----
async function loadLogs() {
  const t = $("#logTarget").value.trim();
  let ls;
  try { ls = await api("GET", "/api/admin/logs?limit=500" + (t ? "&target=" + encodeURIComponent(t) : "")); } catch { return; }
  const tb = $("#logRows"); tb.replaceChildren();
  for (const l of ls) {
    tb.append(el("tr", {},
      el("td", {}, fmtTime(l.started)),
      el("td", {}, fmtDur(l.started, l.ended)),
      el("td", {}, el("span", { class: "mono" }, l.target_id), " ", el("span", { class: "muted" }, l.target_name)),
      el("td", {}, l.client_name),
      el("td", {}, l.client_user || "—"),
      el("td", { class: "mono" }, l.client_ip),
      el("td", { title: l.error }, l.status + (l.error ? " – " + l.error : ""))
    ));
  }
}
$("#logRefresh").addEventListener("click", loadLogs);
$("#logTarget").addEventListener("change", loadLogs);

// ---- Kullanıcılar ----
async function loadUsers() {
  let us;
  try { us = await api("GET", "/api/admin/users"); } catch { return; }
  const tb = $("#userRows"); tb.replaceChildren();
  for (const u of us) {
    const role = el("select", {}, el("option", { value: "user" }, "Kullanıcı"), el("option", { value: "admin" }, "Yönetici"));
    role.value = u.role;
    const dis = el("input", { type: "checkbox" }); dis.checked = u.disabled;
    const save = async (pw) => {
      try { await api("PATCH", "/api/admin/users/" + u.id, { role: role.value, disabled: dis.checked, password: pw || "" }); loadUsers(); }
      catch (e) { alert(e.message); loadUsers(); }
    };
    role.addEventListener("change", () => save());
    dis.addEventListener("change", () => save());
    tb.append(el("tr", {},
      el("td", {}, u.username),
      el("td", {}, role),
      el("td", {}, el("label", { class: "inline" }, dis, "devre dışı")),
      el("td", {}, fmtTime(u.created)),
      el("td", {},
        el("button", { class: "small ghost", onclick: () => { const p = prompt("Yeni parola (en az 8 karakter):"); if (p) save(p); } }, "Parola"), " ",
        el("button", { class: "small danger", onclick: async () => {
          if (!confirm(u.username + " silinsin mi?")) return;
          try { await api("DELETE", "/api/admin/users/" + u.id); loadUsers(); } catch (e) { alert(e.message); }
        } }, "Sil"))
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
  try { const s = await api("GET", "/api/admin/settings"); $("#setRequireLogin").checked = s.require_login; } catch {}
}
$("#setRequireLogin").addEventListener("change", async (e) => {
  try { await api("PUT", "/api/admin/settings", { require_login: e.target.checked }); }
  catch (err) { alert(err.message); e.target.checked = !e.target.checked; }
});
$("#pwForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = new FormData(e.target);
  try { await api("POST", "/api/admin/password", { old: f.get("old"), new: f.get("new") }); $("#pwMsg").textContent = "Parola değiştirildi."; e.target.reset(); }
  catch (err) { $("#pwMsg").textContent = err.message; }
});

setInterval(() => { if (!$("#app").classList.contains("hidden") && location.hash !== "#kayitlar" && !$("#devDialog").open) { if ((location.hash || "#cihazlar") === "#cihazlar") loadDevices(); } }, 10000);
start().catch(showLogin);
