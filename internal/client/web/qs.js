"use strict";
// ProgNEXT Quick Support penceresi
const $ = (s) => document.querySelector(s);
let st = null;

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
  const box = $("#sessBox"), list = $("#sessList");
  box.classList.toggle("hidden", !st.sessions.length);
  list.replaceChildren(...st.sessions.map(s => el("div", { class: "row qs-sess" },
    el("span", { class: "dot on" }),
    el("span", { class: "grow clip" }, s.in.ClientName || "Destek", " ", el("span", { class: "muted small-text" }, s.in.ClientIP)),
    el("button", { class: "small danger", onclick: () => api("POST", "kick", { session: s.in.Session }).then(refresh) },
      icon("power"), "Bağlantıyı kes"))));
  $("#ver").textContent = "Sürüm " + st.version;
}

$("#copyId").addEventListener("click", (e) => st && copy(st.id || "", e.currentTarget));
$("#copyPw").addEventListener("click", (e) => st && copy(st.password || "", e.currentTarget));
$("#newPw").addEventListener("click", async () => { await api("POST", "newpass"); refresh(); });
$("#trustBtn").addEventListener("click", async () => { await api("POST", "trust", { fingerprint: st.untrusted }); refresh(); });
$("#serverForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = e.target;
  try { await api("POST", "server", { server: f.server.value, pin: f.pin.value }); refresh(); }
  catch (err) { alert(err.message); }
});

refresh();
setInterval(refresh, 1000);
