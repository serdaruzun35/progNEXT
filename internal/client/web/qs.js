"use strict";
// ProgNEXT Quick Support penceresi
const $ = (s) => document.querySelector(s);
let st = null, sessKey = "";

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
const fmtId = (id) => (id || "").replace(/(\d{3})(?=\d)/g, "$1 ");
function copy(t, btn) {
  navigator.clipboard && navigator.clipboard.writeText(t).then(() => {
    btn.classList.add("ok"); setTimeout(() => btn.classList.remove("ok"), 900);
  }).catch(() => {});
}
function fmtDur(sec) {
  sec = Math.max(0, sec | 0);
  const h = Math.floor(sec / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60;
  return h ? `${h} ${T("sa")} ${m} ${T("dk")}` : m ? `${m} ${T("dk")} ${s} ${T("sn")}` : `${s} ${T("sn")}`;
}
function fmtWhen(unix) {
  return new Date(unix * 1000).toLocaleString(LANG === "en" ? "en-GB" : "tr-TR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

// Bağlantı paneli: destek veren bağlıyken büyük düğmelerle sesi / kontrolü kapat, bağlantıyı kes
function renderSessions(list) {
  const box = $("#sessBox");
  box.classList.toggle("hidden", !list.length);
  const key = JSON.stringify(list.map(s => [s.in.Session, s.no_audio, s.no_input, s.no_record, s.recording]));
  if (key === sessKey) { // yalnızca süreyi güncelle
    box.querySelectorAll("[data-started]").forEach(e => e.textContent = fmtDur(Date.now() / 1000 - +e.dataset.started));
    return;
  }
  sessKey = key;
  box.replaceChildren(...list.map(s => {
    const ctl = (body) => api("POST", "control", { session: s.in.Session, ...body }).then(refresh);
    const btn = (id, ic, on, tip, sub, onclick, cls = "") =>
      el("button", { class: "fb " + cls + (on === false ? " off" : ""), "data-tip": tip, "data-tipsub": sub, onclick }, icon(ic));
    return el("div", { class: "qs-card qs-active" },
      el("div", { class: "row" }, el("span", { class: "dot on" }),
        el("b", { class: "grow clip" }, T("Bilgisayarınıza bağlı"), ": ", s.in.ClientName || T("Destek")),
        el("span", { class: "muted small-text", "data-started": s.started }, fmtDur(Date.now() / 1000 - s.started))),
      el("div", { class: "muted small-text" }, s.in.ClientIP),
      s.recording ? el("div", { class: "qs-recnote" }, el("span", { class: "recdot" }), T("Destek veren bu oturumu kaydediyor")) : "",
      el("div", { class: "qs-ctl" },
        el("div", {}, btn("a", s.no_audio ? "volume-x" : "volume", !s.no_audio,
          s.no_audio ? "Ses paylaşılmıyor" : "Ses paylaşılıyor", "Bu bilgisayarda çalan ses destek verene gider. Tıklayın: " + (s.no_audio ? "paylaş" : "sessize al"),
          () => ctl({ no_audio: !s.no_audio })), el("span", {}, s.no_audio ? "Ses kapalı" : "Ses açık")),
        el("div", {}, btn("i", s.no_input ? "mouse-off" : "mouse", !s.no_input,
          s.no_input ? "Kontrol durduruldu" : "Kontrol izni var", "Destek veren klavye ve farenizi kullanabilir. Tıklayın: " + (s.no_input ? "izin ver" : "durdur"),
          () => ctl({ no_input: !s.no_input })), el("span", {}, s.no_input ? "Yalnız izleme" : "Kontrol açık")),
        el("div", {}, btn("r", "rec", !s.no_record,
          s.no_record ? "Kayıt yasak" : "Kayda izin var", "Destek veren oturumu video olarak kaydedebilir; kayıt sürerken ekranınızın üstünde kırmızı uyarı görünür. Tıklayın: " + (s.no_record ? "izin ver" : "yasakla"),
          () => ctl({ no_record: !s.no_record })), el("span", {}, s.no_record ? "Kayıt yasak" : (s.recording ? "Kaydediliyor" : "Kayıt izni"))),
        el("div", {}, btn("x", "x", undefined, "Bağlantıyı kes", "Destek oturumunu hemen sonlandırır", () => ctl({ disconnect: true }), "red"),
          el("span", {}, "Bağlantıyı kes"))));
  }));
}

function renderHistory(h) {
  const list = $("#histList");
  $("#histClear").classList.toggle("hidden", !h.length);
  if (!h.length) { list.replaceChildren(el("div", { class: "muted small-text" }, "Henüz bağlantı yok.")); return; }
  list.replaceChildren(...h.slice(0, 20).map(e => el("div", { class: "qs-hrow" },
    el("span", { class: "grow clip" }, el("b", {}, e.name || T("Destek")), " ", el("span", { class: "muted" }, e.ip)),
    el("span", { class: "muted" }, fmtWhen(e.start), " · ", fmtDur(e.end - e.start)))));
}

async function refresh() {
  try { st = await api("GET", "state"); } catch { return; }
  $("#qsId").textContent = st.id ? fmtId(st.id) : "— — —";
  $("#qsPw").textContent = st.password || "—";
  const dot = $("#dot");
  dot.className = "dot" + (st.online ? " on" : st.error ? " bad" : "");
  let text = st.online ? "Hazır — bağlantı bekleniyor" : st.error ? st.error : "Sunucuya bağlanılıyor…";
  if (!st.server) text = "Sunucu adresi girilmedi";
  if (st.sessions.length) text = "Destek oturumu sürüyor";
  $("#status").textContent = text;
  $("#trustBox").classList.toggle("hidden", !st.untrusted);
  $("#trustFp").textContent = (st.untrusted || "").match(/.{1,2}/g)?.join(":") || "";
  $("#serverForm").classList.toggle("hidden", !!st.server || st.server_fixed);
  renderSessions(st.sessions);
  renderHistory(st.history || []);
  $("#histBox").classList.toggle("hidden", st.sessions.length > 0);
  $("#ver").textContent = T("Sürüm") + " " + st.version;
}

$("#copyId").addEventListener("click", (e) => st && copy(st.id || "", e.currentTarget));
$("#copyPw").addEventListener("click", (e) => st && copy(st.password || "", e.currentTarget));
$("#newPw").addEventListener("click", async () => { await api("POST", "newpass"); refresh(); });
$("#trustBtn").addEventListener("click", async () => { await api("POST", "trust", { fingerprint: st.untrusted }); refresh(); });
$("#histClear").addEventListener("click", async () => { if (confirm(T("Bağlantı geçmişi silinsin mi?"))) { await api("POST", "history/clear"); refresh(); } });
$("#serverForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = e.target;
  try { await api("POST", "server", { server: f.server.value, pin: f.pin.value }); refresh(); }
  catch (err) { alert(err.message); }
});

// Kişisel veri bilgilendirmesi (KVKK)
async function showPrivacy() {
  if (!$("#privText").textContent) {
    try { $("#privText").textContent = await (await fetch("api/privacy?dil=" + (window.LANG || "tr"))).text(); } catch {}
  }
  $("#privDlg").showModal();
}
$("#privLink").addEventListener("click", (e) => { e.preventDefault(); showPrivacy(); });

refresh();
setInterval(refresh, 1000);
