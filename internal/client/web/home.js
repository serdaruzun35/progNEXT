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
  $("#svcInstall").textContent = installed ? "Yeniden kur…" : "Kur…";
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
      el("button", { class: "small danger", onclick: () => api("POST", "kick", { session: s.in.Session }) }, "Bağlantıyı kes")));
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
    $("#installBtn").textContent = "Kurulu sürümü bununla değiştir";
  }
  $("#uninstallBox").classList.toggle("hidden", !i.running_installed);
  $("#installDir").textContent = "Kurulu: " + i.dir;
}
$("#installLater").addEventListener("click", () => { installDismissed = true; $("#installBox").classList.add("hidden"); });
$("#installBtn").addEventListener("click", async () => {
  $("#installErr").textContent = ""; $("#installBtn").disabled = true; $("#installBtn").textContent = "Kuruluyor…";
  try {
    await api("POST", "install", { desktop: $("#installDesktop").checked });
    $("#installBtn").textContent = "Kuruldu, açılıyor…";
  } catch (e) { $("#installErr").textContent = e.message; $("#installBtn").disabled = false; $("#installBtn").textContent = "Bu bilgisayara kur"; }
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
  $("#updBtn").textContent = u.busy ? "Güncelleniyor…" : "Güncelle";
  if (!updating) $("#updErr").textContent = u.available ? (u.error || "") : "";
}

let updating = false;
$("#updBtn").addEventListener("click", async () => {
  updating = true;
  $("#updBtn").disabled = true; $("#updBtn").textContent = "İndiriliyor…"; $("#updErr").textContent = "";
  try {
    await api("POST", "update");
    $("#updBtn").textContent = "Yeniden başlatılıyor…";
  } catch (e) {
    $("#updErr").textContent = e.message; $("#updBtn").disabled = false; $("#updBtn").textContent = "Güncelle"; updating = false;
  }
});
$("#updCheck").addEventListener("click", async () => {
  $("#updCheck").textContent = "Denetleniyor…";
  try {
    const u = await api("POST", "update/check");
    renderUpdate(u);
    $("#updCheck").textContent = u.available ? "Yeni sürüm var" : (u.error ? "Denetlenemedi: " + u.error : (u.enabled ? "Güncel" : "Bu derlemede güncelleme kapalı"));
  } catch (e) { $("#updCheck").textContent = "Denetlenemedi"; }
  setTimeout(() => { $("#updCheck").textContent = "Güncellemeleri denetle"; }, 5000);
});

function renderLists() {
  if (!state) return;
  const q = $("#search").value.trim().toLowerCase();
  const match = (...f) => !q || f.join(" ").toLowerCase().includes(q);
  const lr = $("#listRecent"); lr.replaceChildren();
  for (const r of (state.recent || []).filter(r => match(r.id, r.name))) {
    lr.append(el("div", { class: "item", ondblclick: () => quick(r.id), onclick: () => pick(r.id) },
      el("span", { class: "mono" }, fmtId(r.id)), el("span", { class: "name grow" }, r.name),
      el("span", { class: "muted" }, ago(r.last))));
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
    lb.append(el("div", { class: "item", ondblclick: () => quick(b.id), onclick: () => pick(b.id) },
      el("span", { class: "dot" + (b.online ? " on" : "") }),
      el("span", { class: "mono" }, fmtId(b.id)),
      el("span", { class: "name grow" }, b.alias || b.hostname, b.alias ? el("span", { class: "muted" }, "  " + b.hostname) : ""),
      el("span", { class: "muted" }, b.online ? "çevrimiçi" : ago(b.last_seen))));
  }
  if (!lb.children.length) lb.append(el("p", { class: "muted" }, "Kayıt yok."));
}

function pick(id) { $("#rid").value = fmtId(id); $("#rpw").focus(); }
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
  if (tab === "book") loadBook();
}));
$("#search").addEventListener("input", renderLists);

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
$("#openSettings").addEventListener("click", () => {
  const f = $("#settingsForm"), s = state.settings;
  f.server.value = s.server || ""; f.pin.value = (s.pin || "").match(/.{1,2}/g)?.join(":") || "";
  f.client_name.value = s.client_name || ""; f.confirm.checked = !!s.confirm;
  $("#setMsg").textContent = "";
  $("#loginBox").classList.toggle("hidden", s.logged_in);
  $("#logoutBox").classList.toggle("hidden", !s.logged_in);
  $("#loggedUser").textContent = s.username || "";
  $("#settingsDlg").showModal();
});
$("#settingsForm").addEventListener("submit", async (e) => {
  if (e.submitter && e.submitter.value !== "save") return;
  e.preventDefault();
  const f = e.target;
  try {
    const r = await api("POST", "settings", { server: f.server.value, pin: f.pin.value, client_name: f.client_name.value, confirm: f.confirm.checked });
    if (r.untrusted) {
      if (confirm("Sunucu sertifikası tanınmıyor.\n\nParmak izi:\n" + r.untrusted.match(/.{1,2}/g).join(":") +
        "\n\nBu, sunucu yönetim panelinde (Ayarlar) görünen parmak iziyle aynı mı? Aynıysa Tamam'a basın.")) {
        await api("POST", "trust", { fingerprint: r.untrusted });
      } else { $("#setMsg").textContent = "Sertifika onaylanmadı; bağlantı kurulamaz."; refresh(); return; }
    } else if (r.warning) { $("#setMsg").textContent = r.warning; refresh(); return; }
    $("#settingsDlg").close();
    refresh();
  } catch (err) { $("#setMsg").textContent = err.message; }
});
$("#loginBtn").addEventListener("click", async () => {
  $("#loginMsg").textContent = "";
  try { await api("POST", "login", { username: $("#luser").value, password: $("#lpass").value }); $("#lpass").value = ""; $("#settingsDlg").close(); await refresh(); loadBook(); }
  catch (e) { $("#loginMsg").textContent = e.message; }
});
$("#logoutBtn").addEventListener("click", async () => { await api("POST", "logout"); $("#settingsDlg").close(); refresh(); });
$("#forgetBtn").addEventListener("click", async () => {
  if (!confirm("Bağlandığınız cihazların kayıtlı kimlik anahtarları silinsin mi? Bir sonraki bağlantıda yeniden kaydedilir.")) return;
  await api("POST", "forget-peers"); alert("Temizlendi.");
});

// Servis
let passAction = "install";
function askPass(action, title) {
  passAction = action; $("#passTitle").textContent = title; $("#passErr").textContent = "";
  $("#passForm").reset(); $("#passDlg").showModal();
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
  try { await api("POST", "service", { action: passAction, password: f.p1.value }); $("#passDlg").close(); }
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
