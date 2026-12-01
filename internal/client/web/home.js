"use strict";
const $ = (s) => document.querySelector(s);
let state = null, book = [], tab = "recent", shownConfirm = null;

async function api(method, path, body) {
  const opt = { method, headers: {} };
  if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
  const r = await fetch("api/" + path, opt);
  let d = null; try { d = await r.json(); } catch {}
  if (!r.ok) throw new Error((d && d.error) || ("Hata " + r.status));
  return d;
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
const fmtId = (id) => (id || "").replace(/\D/g, "").replace(/(\d{3})(?=\d)/g, "$1 ");
const ago = (t) => {
  if (!t) return ""; const s = Math.floor(Date.now() / 1000) - t;
  if (s < 90) return "az önce"; if (s < 3600) return Math.floor(s / 60) + " dk önce";
  if (s < 86400) return Math.floor(s / 3600) + " sa önce"; return Math.floor(s / 86400) + " gün önce";
};
function copy(t) { navigator.clipboard && navigator.clipboard.writeText(t).catch(() => {}); }

async function refresh() {
  try { state = await api("GET", "state"); } catch { return; }
  const me = state.me, svc = me.mode === "service";
  $("#myId").textContent = me.id ? fmtId(me.id) : "— — —";
  $("#tempBox").classList.toggle("hidden", svc);
  $("#permBox").classList.toggle("hidden", !svc);
  $("#tempPw").textContent = me.temp_password || "—";
  $("#modeBadge").textContent = svc ? "gözetimsiz" : "geçici";
  const dot = $("#statusDot");
  dot.className = "dot" + (me.online ? " on" : (me.error ? " bad" : ""));
  let st = me.online ? "Hazır — sunucuya bağlı" : (me.error ? me.error : "Sunucuya bağlanılıyor…");
  if (!state.settings.server) st = "Sunucu adresi ayarlanmadı — Ayarlar'dan girin";
  if (svc && !me.has_perm) st += " · kalıcı parola yok!";
  $("#statusText").textContent = st;
  $("#trustBox").classList.toggle("hidden", !me.untrusted);
  $("#trustFp").textContent = (me.untrusted || "").match(/.{1,2}/g)?.join(":") || "";

  const installed = me.service !== "yok";
  $("#svcInstall span").textContent = installed ? "Yeniden kur…" : "Kur…";
  $("#svcPass").classList.toggle("hidden", !installed);
  $("#svcRemove").classList.toggle("hidden", !installed);
  $("#svcText").textContent = installed
    ? (me.service === "çalışıyor" ? "Servis çalışıyor. Bu bilgisayara kalıcı parola ile her zaman bağlanılabilir." : "Servis kurulu ama çalışmıyor.")
    : "Kurulursa bu bilgisayara kimse başında yokken de, oturum açma ve UAC ekranları dahil bağlanılabilir.";

  // bağlı olanlar
  const sl = $("#sessList"); sl.replaceChildren();
  for (const s of state.sessions) {
    sl.append(el("div", { class: "row", style: "padding:4px 0" },
      el("span", { class: "dot on" }),
      el("span", { class: "grow" }, s.in.ClientName || "?", " ", el("span", { class: "muted" }, s.in.ClientIP)),
      el("button", { class: "fb sm" + (s.no_audio ? " off" : ""), "data-tip": s.no_audio ? "Ses paylaşılmıyor" : "Ses paylaşılıyor",
        "data-tipsub": "Bu bilgisayarda çalan ses destek verene gider. Tıklayın: " + (s.no_audio ? "paylaş" : "sessize al"),
        onclick: () => api("POST", "control", { session: s.in.Session, no_audio: !s.no_audio }).then(refresh) }, icon(s.no_audio ? "volume-x" : "volume")),
      el("button", { class: "fb sm" + (s.no_input ? " off" : ""), "data-tip": s.no_input ? "Kontrol durduruldu" : "Kontrol izni var",
        "data-tipsub": "Destek veren klavye ve farenizi kullanabilir. Tıklayın: " + (s.no_input ? "izin ver" : "durdur"),
        onclick: () => api("POST", "control", { session: s.in.Session, no_input: !s.no_input }).then(refresh) }, icon(s.no_input ? "mouse-off" : "mouse")),
      el("button", { class: "fb sm" + (s.no_record ? " off" : "") + (s.recording ? " recon" : ""), "data-tip": s.recording ? "Destek veren bu oturumu kaydediyor" : (s.no_record ? "Kayıt yasak" : "Kayda izin var"),
        "data-tipsub": "Destek veren oturumu video olarak kaydedebilir; kayıt sürerken ekranınızın üstünde kırmızı uyarı görünür. Tıklayın: " + (s.no_record ? "izin ver" : "yasakla"),
        onclick: () => api("POST", "control", { session: s.in.Session, no_record: !s.no_record }).then(refresh) }, icon("rec")),
      el("button", { class: "fb sm red", "data-tip": "Bağlantıyı kes", onclick: () => api("POST", "kick", { session: s.in.Session }) }, icon("x"))));
  }
  $("#sessBox").style.display = state.sessions.length ? "" : "none";

  // onay isteği
  const p = state.pending[0];
  if (p && shownConfirm !== p.Session) {
    shownConfirm = p.Session;
    $("#cfName").textContent = p.ClientName || "Bilinmeyen";
    $("#cfInfo").textContent = `(${p.ClientUser ? p.ClientUser + ", " : ""}${p.ClientIP})`;
    $("#confirmDlg").showModal();
  } else if (!p && $("#confirmDlg").open) { $("#confirmDlg").close(); shownConfirm = null; }

  $("#ver").textContent = "Sürüm " + state.version;
  applyTheme(state.settings.theme || "");
  if (svc && me.service_version && me.service_version !== state.version) {
    $("#svcText").textContent += ` (servis sürümü ${me.service_version})`;
  }
  renderUpdate(state.update);
  renderInstall(state.install);
  renderLists();
}

let installDismissed = false;
function renderInstall(i) {
  if (!i) return;
  const show = !i.running_installed && !installDismissed;
  $("#installBox").classList.toggle("hidden", !show);
  if (i.installed && !i.running_installed) {
    $("#installTitle").textContent = "Bu bilgisayarda kurulu bir ProgNEXT var" + (i.installed_version ? ` (sürüm ${i.installed_version})` : "");
    $("#installText").textContent = `Şu an kurulu olmayan bir kopyayı çalıştırıyorsunuz (sürüm ${state.version}). Kurulu sürümü bununla değiştirebilirsiniz; ayarlar ve ID korunur.`;
    $("#installBtn span").textContent = "Kurulu sürümü bununla değiştir";
  }
  $("#uninstallBox").classList.toggle("hidden", !i.running_installed);
  $("#installDir").textContent = "Kurulu: " + i.dir;
}
$("#installLater").addEventListener("click", () => { installDismissed = true; $("#installBox").classList.add("hidden"); });
// Lisans sözleşmesi penceresi. forInstall: onay kutusu ve "Kabul ediyorum, kur" gösterilir; kabul edilirse true döner.
async function showLicense(forInstall) {
  const dlg = $("#licDlg");
  if (!$("#licText").textContent) {
    try { $("#licText").textContent = await (await fetch("api/license?dil=" + (window.LANG || "tr"))).text(); } catch (e) { $("#licText").textContent = e.message; }
  }
  $("#licAccept").checked = false; $("#licOk").disabled = true;
  $("#licAcceptRow").classList.toggle("hidden", !forInstall);
  $("#licOk").classList.toggle("hidden", !forInstall);
  $("#licCancel").textContent = T(forInstall ? "Vazgeç" : "Kapat");
  $("#licText").scrollTop = 0;
  dlg.showModal();
  return new Promise((res) => dlg.addEventListener("close", () => res(forInstall && dlg.returnValue === "ok" && $("#licAccept").checked), { once: true }));
}
window.showLicense = showLicense;
$("#licAccept").addEventListener("change", (e) => { $("#licOk").disabled = !e.target.checked; });
$("#passLicLink").addEventListener("click", (e) => { e.preventDefault(); showLicense(false); });
// Kişisel veri bilgilendirmesi (KVKK)
async function showPrivacy() {
  if (!$("#privText").textContent) {
    try { $("#privText").textContent = await (await fetch("api/privacy?dil=" + (window.LANG || "tr"))).text(); } catch {}
  }
  $("#privDlg").showModal();
}
window.showPrivacy = showPrivacy;
document.querySelectorAll(".privLink").forEach(a => a.addEventListener("click", (e) => { e.preventDefault(); showPrivacy(); }));

$("#installBtn").addEventListener("click", async () => {
  $("#installErr").textContent = "";
  if (!(await showLicense(true))) { $("#installErr").textContent = T("Kurulum için lisans sözleşmesini kabul etmelisiniz."); return; }
  $("#installBtn").disabled = true; $("#installBtn span").textContent = "Kuruluyor…";
  try {
    await api("POST", "install", { desktop: $("#installDesktop").checked, accept_license: true });
    $("#installBtn span").textContent = "Kuruldu, açılıyor…";
  } catch (e) { $("#installErr").textContent = e.message; $("#installBtn").disabled = false; $("#installBtn span").textContent = "Bu bilgisayara kur"; }
});
$("#uninstallBtn").addEventListener("click", async () => {
  if (!confirm("ProgNEXT bu bilgisayardan kaldırılsın mı? Pencere kapanacak.")) return;
  const removeData = confirm("Ayarlarınız da silinsin mi?\n\nTamam: sunucu adresi, son bağlantılar, bu bilgisayarın geçici ID'si ve günlükler silinir.\nİptal: ayarlar korunur, yeniden kurulumda aynen kullanılır.");
  let note = "";
  if (state.me.service !== "yok") note = "\n\nGözetimsiz erişim servisi ayrıca kurulu; o çalışmaya devam eder (Gözetimsiz erişim → Kaldır ile kaldırılır).";
  if (note && !confirm("Dikkat:" + note + "\n\nDevam edilsin mi?")) return;
  try { await api("POST", "uninstall", { remove_data: removeData }); document.body.innerHTML = "<p style='padding:24px'>ProgNEXT kaldırıldı. Bu pencere kapanıyor…</p>"; }
  catch (e) { alert(e.message); }
});

function renderUpdate(u) {
  if (!u) return;
  $("#updBox").classList.toggle("hidden", !u.available && !(u.busy));
  $("#updVer").textContent = u.version || "";
  $("#updCur").textContent = u.current;
  $("#updBtn").disabled = !!u.busy;
  $("#updBtn span").textContent = u.busy ? "Güncelleniyor…" : "Güncelle";
  if (!updating) $("#updErr").textContent = u.available ? (u.error || "") : "";
}

let updating = false;
$("#updBtn").addEventListener("click", async () => {
  updating = true;
  $("#updBtn").disabled = true; $("#updBtn span").textContent = "İndiriliyor…"; $("#updErr").textContent = "";
  try {
    await api("POST", "update");
    $("#updBtn span").textContent = "Yeniden başlatılıyor…";
  } catch (e) {
    $("#updErr").textContent = e.message; $("#updBtn").disabled = false; $("#updBtn span").textContent = "Güncelle"; updating = false;
  }
});
$("#updCheck").addEventListener("click", async () => {
  $("#updCheck span").textContent = "Denetleniyor…";
  try {
    const u = await api("POST", "update/check");
    renderUpdate(u);
    $("#updCheck span").textContent = u.available ? "Yeni sürüm var" : (u.error ? "Denetlenemedi: " + u.error : (u.enabled ? "Güncel" : "Bu derlemede güncelleme kapalı"));
  } catch (e) { $("#updCheck span").textContent = "Denetlenemedi"; }
  setTimeout(() => { $("#updCheck span").textContent = "Güncellemeleri denetle"; }, 5000);
});

function renderLists() {
  if (!state) return;
  const q = $("#search").value.trim().toLowerCase();
  const match = (...f) => !q || f.join(" ").toLowerCase().includes(q);
  const lr = $("#listRecent"); lr.replaceChildren();
  for (const r of (state.recent || []).filter(r => match(r.id, r.name))) {
    lr.append(peerCard({ id: r.id, title: fmtId(r.id), sub: r.name, when: ago(r.last), recent: true }));
  }
  if (!lr.children.length) lr.append(el("p", { class: "muted" }, "Henüz bağlantı yok."));
  const lb = $("#listBook"); lb.replaceChildren();
  if (!state.settings.logged_in) {
    lb.append(el("p", { class: "muted" }, "Adres defteri için Ayarlar'dan sunucu hesabıyla giriş yapın."));
    return;
  }
  let lastGroup = null;
  for (const b of book.filter(b => match(b.id, b.alias, b.hostname, b.group))) {
    if (b.group !== lastGroup) { lastGroup = b.group; lb.append(el("h2", { style: "margin:10px 0 4px" }, b.group || "Grupsuz")); }
    lb.append(peerCard({ id: b.id, title: b.alias || fmtId(b.id), sub: b.alias ? fmtId(b.id) + " · " + (b.hostname || "") : b.hostname,
      when: b.online ? "çevrimiçi" : ago(b.last_seen), online: b.online }));
  }
  if (!lb.children.length) lb.append(el("p", { class: "muted" }, "Kayıt yok."));
}

function pick(id) { $("#rid").value = fmtId(id); $("#rpw").focus(); }

// Cihaz kartı (RustDesk'teki gibi): renkli kutuda baş harf, ID / ad, çevrimiçi noktası, ⋮ menüsü
const tileColors = ["#5b4bdb", "#b4235a", "#0f8f6f", "#c2410c", "#2563eb", "#7c3aed", "#0e7490", "#a16207"];
function tileColor(id) { let h = 0; for (const c of String(id)) h = (h * 31 + c.charCodeAt(0)) >>> 0; return tileColors[h % tileColors.length]; }
function peerCard(p) {
  const name = (p.sub || p.title || "?").trim();
  const more = el("button", { class: "icon pc-more", "data-tip": "Diğer", id: "pm-" + p.id + (p.recent ? "r" : "b"),
    onclick: (e) => { e.stopPropagation(); openMenu(e.currentTarget, "", [
      { label: "Bağlan", icon: "arrow-right", click: () => pick(p.id) },
      { label: "ID'yi kopyala", icon: "copy", click: () => navigator.clipboard && navigator.clipboard.writeText(p.id) },
      p.recent && { sep: true },
      p.recent && { label: "Listeden kaldır", icon: "trash", danger: true, click: async () => { await api("POST", "recent/remove", { id: p.id }); refresh(); } },
    ]); } }, icon("more"));
  return el("div", { class: "pcard", ondblclick: () => quick(p.id), onclick: () => pick(p.id), title: p.id },
    el("div", { class: "pc-tile", style: "background:" + tileColor(p.id) }, icon("monitor")),
    el("div", { class: "pc-body" },
      el("div", { class: "pc-title" }, p.online !== undefined ? el("span", { class: "dot" + (p.online ? " on" : "") }) : "", el("span", { class: "clip" }, p.title)),
      el("div", { class: "pc-sub muted clip" }, p.sub || ""),
      el("div", { class: "pc-when muted" }, p.when || "")),
    more);
}

// Bu bilgisayara gelen bağlantıların geçmişi
async function loadIncoming() {
  const box = $("#listIncoming");
  let list = [];
  try { list = await api("GET", "incoming-log"); } catch {}
  const q = $("#search").value.trim().toLowerCase();
  list = list.filter(e => !q || [e.name, e.user, e.ip].join(" ").toLowerCase().includes(q));
  const dur = (s) => { s = Math.max(0, s | 0); const h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60); return h ? `${h} ${T("sa")} ${m} ${T("dk")}` : m ? `${m} ${T("dk")} ${s % 60} ${T("sn")}` : `${s} ${T("sn")}`; };
  const when = (u) => new Date(u * 1000).toLocaleString(window.LANG === "en" ? "en-GB" : "tr-TR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" });
  box.replaceChildren(
    list.length ? el("table", { class: "inlog" },
      el("tr", {}, el("th", {}, "Bilgisayar"), el("th", {}, "IP"), el("th", {}, "Tarih"), el("th", {}, "Süre")),
      ...list.map(e => el("tr", {}, el("td", {}, el("b", {}, e.name || "Bilinmeyen"), e.user ? el("span", { class: "muted" }, " · " + e.user) : ""),
        el("td", { class: "mono" }, e.ip), el("td", {}, when(e.start)), el("td", {}, dur(e.end - e.start))))) : el("p", { class: "muted" }, "Kayıt yok."),
    list.length ? el("div", { class: "row", style: "margin-top:8px" }, el("span", { class: "grow" }),
      el("button", { class: "small ghost", onclick: async () => { if (confirm("Bağlantı geçmişi silinsin mi?")) { await api("POST", "incoming-log/clear"); loadIncoming(); } } }, icon("trash"), "Geçmişi temizle")) : "");
}
let cardView = true;
$("#viewMode").addEventListener("click", () => {
  cardView = !cardView;
  $("#listRecent").classList.toggle("cards", cardView); $("#listBook").classList.toggle("cards", cardView);
  $("#viewMode").querySelector("use").setAttribute("href", cardView ? "#i-list" : "#i-grid");
  $("#viewMode").dataset.tip = cardView ? "Liste görünümü" : "Kart görünümü";
  refreshTip($("#viewMode"));
});
function quick(id) { pick(id); }

async function loadBook() {
  if (!state || !state.settings.logged_in) { book = []; renderLists(); return; }
  try { book = await api("GET", "book"); } catch (e) { book = []; }
  renderLists();
}

document.querySelectorAll(".tabs button[data-tab]").forEach(b => b.addEventListener("click", () => {
  tab = b.dataset.tab;
  document.querySelectorAll(".tabs button[data-tab]").forEach(x => x.classList.toggle("active", x === b));
  $("#listRecent").classList.toggle("hidden", tab !== "recent");
  $("#listBook").classList.toggle("hidden", tab !== "book");
  $("#listIncoming").classList.toggle("hidden", tab !== "incoming");
  $("#viewMode").classList.toggle("hidden", tab === "incoming");
  if (tab === "book") loadBook();
  if (tab === "incoming") loadIncoming();
}));
$("#search").addEventListener("input", () => { renderLists(); if (tab === "incoming") loadIncoming(); });

$("#connectForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("#connErr").textContent = "";
  try {
    await api("POST", "connect", { id: $("#rid").value, password: $("#rpw").value });
    $("#rpw").value = "";
  } catch (err) { $("#connErr").textContent = err.message; }
});
$("#rid").addEventListener("input", (e) => {
  const c = e.target.selectionStart, before = e.target.value.length;
  e.target.value = fmtId(e.target.value).slice(0, 11);
  const d = e.target.value.length - before; e.target.setSelectionRange(c + d, c + d);
});

$("#copyId").addEventListener("click", () => state && copy(state.me.id || ""));
$("#copyPw").addEventListener("click", () => state && copy(state.me.temp_password || ""));
$("#newPw").addEventListener("click", async () => { await api("POST", "newpass"); refresh(); });
$("#trustBtn").addEventListener("click", async () => { await api("POST", "trust", { fingerprint: state.me.untrusted }); refresh(); });

// Ayarlar
$("#openSettings").addEventListener("click", () => openSettingsPage());
$("#forgetBtn").addEventListener("click", async () => {
  if (!confirm("Bağlandığınız cihazların kayıtlı kimlik anahtarları silinsin mi? Bir sonraki bağlantıda yeniden kaydedilir.")) return;
  await api("POST", "forget-peers"); alert("Temizlendi.");
});

// Servis
let passAction = "install";
function askPass(action, title) {
  passAction = action; $("#passTitle").textContent = title; $("#passErr").textContent = "";
  $("#passForm").reset(); $("#passLicRow").classList.toggle("hidden", action !== "install"); $("#passKvkk").classList.toggle("hidden", action !== "install"); $("#passDlg").showModal();
}
$("#svcInstall").addEventListener("click", () => {
  if (!state.settings.server) { alert("Önce Ayarlar'dan sunucu adresini girin."); return; }
  askPass("install", "Gözetimsiz erişimi kur");
});
$("#svcPass").addEventListener("click", () => askPass("password", "Kalıcı parolayı değiştir"));
$("#svcRemove").addEventListener("click", async () => {
  if (!confirm("Gözetimsiz erişim servisi kaldırılsın mı?")) return;
  const all = confirm("Tümü temizlensin mi?\n\nTamam: servisle birlikte kalıcı parola, cihaz kimliği (ID), günlükler ve " +
    "Program Files\\ProgNEXT de silinir. Yeniden kurulursa bu bilgisayar YENİ bir ID alır.\n\n" +
    "İptal: yalnızca servis kaldırılır, ayarlar ve ID korunur.");
  try { await api("POST", "service", { action: "uninstall", all }); } catch (e) { alert(e.message); }
});
$("#passForm").addEventListener("submit", async (e) => {
  if (e.submitter && e.submitter.value !== "ok") return;
  e.preventDefault();
  const f = e.target;
  if (f.p1.value !== f.p2.value) { $("#passErr").textContent = "Parolalar aynı değil."; return; }
  if (passAction === "install" && !f.lic.checked) { $("#passErr").textContent = "Kurulum için lisans sözleşmesini kabul etmelisiniz."; return; }
  try {
    if (passAction === "permpass") {
      const r = await api("POST", "prefs/permpass", { password: f.p1.value });
      $("#passDlg").close();
      openSettingsPage("guvenlik");
      if (r && r.elevated) alert("Yönetici izni penceresini onaylayın; kalıcı parola servise uygulanacak.");
    } else { await api("POST", "service", { action: passAction, password: f.p1.value, accept_license: passAction === "install" }); $("#passDlg").close(); }
  }
  catch (err) { $("#passErr").textContent = err.message; }
});

// Onay
async function answer(ok) {
  const p = state.pending[0]; $("#confirmDlg").close();
  if (p) await api("POST", "confirm", { session: p.Session, accept: ok });
}
$("#cfAccept").addEventListener("click", () => answer(true));
$("#cfReject").addEventListener("click", () => answer(false));

refresh();
setInterval(refresh, 1000);
setInterval(() => { if (tab === "book") loadBook(); }, 15000);
