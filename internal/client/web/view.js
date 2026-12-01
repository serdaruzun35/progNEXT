"use strict";
const $ = (s, r = document) => r.querySelector(s);
const canvas = $("#screen"), ctx2d = canvas.getContext("2d", { alpha: false });
const stage = $("#stage"), rcursor = $("#rcursor");
let ws, connected = false, closed = false, screens = [], screenIdx = 0, remoteW = 0, remoteH = 0;
let frames = 0, bytes = 0, lastStat = performance.now();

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
function send(o) { if (ws && ws.readyState === 1) ws.send(JSON.stringify(o)); }
function overlay(text, spin = true, closeBtn = false) {
  $("#overlay").classList.toggle("hidden", !text);
  $("#ovText").textContent = text || "";
  $("#spin").classList.toggle("hidden", !spin);
  $("#ovClose").classList.toggle("hidden", !closeBtn);
}
const fmtId = (id) => (id || "").replace(/(\d{3})(?=\d)/g, "$1 ");
function setTitle(t) { document.title = t; try { window.pencereBasligi && window.pencereBasligi(t); } catch {} }

// ---- Bağlantı ----
function connect() {
  ws = new WebSocket(location.href.replace(/^http/, "ws").replace(/view\.html.*$/, "ws"));
  ws.binaryType = "arraybuffer";
  ws.onmessage = (ev) => {
    if (typeof ev.data !== "string") { onVideo(ev.data); return; }
    const m = JSON.parse(ev.data);
    switch (m.t) {
      case "status": overlay(m.text); break;
      case "auth":
        connected = true; overlay("");
        $("#title").textContent = (m.host || "") + "  ·  " + fmtId(m.id);
        setTitle("ProgNEXT – " + (m.host || m.id));
        setScreens(m.screens);
        localPath = m.local_home ? m.local_home + "\\Desktop" : "";
        sendSettings();
        stage.focus();
        break;
      case "info":
        setScreens(m.screens);
        $("#desk").classList.toggle("hidden", !m.desktop || m.desktop.toLowerCase() === "default");
        $("#desk").textContent = m.desktop === "Winlogon" ? "Güvenli masaüstü (oturum açma / UAC)" : m.desktop;
        break;
      case "closed":
        closed = true; connected = false;
        overlay(m.reason || "Bağlantı kapandı", false, true);
        $("#title").textContent = "Bağlantı yok";
        break;
      case "filelist": onFileList(m); break;
      case "fileop": onFileOp(m); break;
      case "xfer": onXfer(m); break;
    }
  };
  ws.onclose = () => { if (!closed) overlay("Yerel bağlantı kapandı", false, true); };
}

function setScreens(list) {
  if (!list || !list.length) return;
  screens = list;
  const sel = $("#screenSel"); sel.replaceChildren();
  list.forEach((s, i) => sel.append(el("option", { value: i }, `Ekran ${i + 1}${s.primary ? " (birincil)" : ""} – ${s.w}×${s.h}`)));
  if (screenIdx >= list.length) screenIdx = 0;
  sel.value = screenIdx;
  sel.classList.toggle("hidden", list.length < 2);
}
function sendSettings() {
  send({ t: "settings", screen: screenIdx, quality: +$("#qualSel").value, fps: +$("#fpsSel").value });
}
$("#screenSel").addEventListener("change", (e) => { screenIdx = +e.target.value; sendSettings(); });
$("#qualSel").addEventListener("change", sendSettings);
$("#fpsSel").addEventListener("change", sendSettings);
$("#scaleSel").addEventListener("change", (e) => { stage.classList.toggle("actual", e.target.value === "actual"); });
$("#cadBtn").addEventListener("click", () => { send({ t: "cad" }); stage.focus(); });
let clipOn = true;
$("#clipBtn").addEventListener("click", () => {
  clipOn = !clipOn; send({ t: "clipsync", on: clipOn });
  $("#clipBtn").textContent = "📋 Pano: " + (clipOn ? "açık" : "kapalı");
});
$("#closeBtn").addEventListener("click", () => { send({ t: "close" }); });
$("#ovClose").addEventListener("click", () => window.close());

// ---- Video ----
let drawing = Promise.resolve();
function onVideo(buf) {
  const dv = new DataView(buf);
  if (dv.getUint8(0) !== 100) return;
  const seq = dv.getUint32(1, true), sw = dv.getUint16(5, true), sh = dv.getUint16(7, true);
  const cx = dv.getInt16(9, true), cy = dv.getInt16(11, true), n = dv.getUint16(13, true);
  let off = 15;
  const tiles = [];
  for (let i = 0; i < n; i++) {
    const x = dv.getUint16(off, true), y = dv.getUint16(off + 2, true);
    const len = dv.getUint32(off + 8, true);
    off += 12;
    tiles.push({ x, y, blob: new Blob([new Uint8Array(buf, off, len)], { type: "image/jpeg" }) });
    off += len;
  }
  frames++; bytes += buf.byteLength;
  drawing = drawing.then(async () => {
    if (sw !== remoteW || sh !== remoteH) { remoteW = canvas.width = sw; remoteH = canvas.height = sh; }
    const bmps = await Promise.all(tiles.map(t => createImageBitmap(t.blob).catch(() => null)));
    bmps.forEach((b, i) => { if (b) { ctx2d.drawImage(b, tiles[i].x, tiles[i].y); b.close(); } });
    drawCursor(cx, cy);
    send({ t: "ack", seq });
  });
}
let lastCursor = [-1, -1];
function drawCursor(cx, cy) {
  lastCursor = [cx, cy];
  if (cx < 0 || !remoteW) { rcursor.style.display = "none"; return; }
  const r = canvas.getBoundingClientRect(), sr = stage.getBoundingClientRect();
  const sx = r.width / remoteW, sy = r.height / remoteH;
  rcursor.style.display = "block";
  rcursor.style.left = (r.left - sr.left + stage.scrollLeft + cx * sx) + "px";
  rcursor.style.top = (r.top - sr.top + stage.scrollTop + cy * sy) + "px";
}
window.addEventListener("resize", () => drawCursor(...lastCursor));
stage.addEventListener("scroll", () => drawCursor(...lastCursor));

setInterval(() => {
  const now = performance.now(), dt = (now - lastStat) / 1000;
  if (connected) $("#stats").textContent = `${(frames / dt).toFixed(0)} kare/sn · ${(bytes * 8 / dt / 1e6).toFixed(1)} Mbit/sn`;
  frames = 0; bytes = 0; lastStat = now;
}, 1000);

// ---- Fare ----
let buttons = 0, pendingMove = null, moveTimer = null, lastPos = { x: 0, y: 0 };
function toRemote(e) {
  const r = canvas.getBoundingClientRect();
  return { x: Math.round((e.clientX - r.left) * remoteW / r.width), y: Math.round((e.clientY - r.top) * remoteH / r.height) };
}
function mouseSend(e, extra = {}) {
  if (!connected || !remoteW) return;
  const p = toRemote(e);
  lastPos = p;
  send({ t: "mouse", x: p.x, y: p.y, b: buttons, ...extra });
}
canvas.addEventListener("mousemove", (e) => {
  pendingMove = e;
  if (!moveTimer) moveTimer = setTimeout(() => { moveTimer = null; if (pendingMove) mouseSend(pendingMove); pendingMove = null; }, 16);
});
canvas.addEventListener("mousedown", (e) => { e.preventDefault(); stage.focus(); buttons = e.buttons & 7; mouseSend(e); });
window.addEventListener("mouseup", (e) => { if (buttons) { buttons = e.buttons & 7; if (e.target === canvas) mouseSend(e); else send({ t: "mouse", x: lastPos.x, y: lastPos.y, b: buttons }); } });
canvas.addEventListener("contextmenu", (e) => e.preventDefault());
canvas.addEventListener("wheel", (e) => {
  e.preventDefault();
  if (stage.classList.contains("actual") && e.ctrlKey) return;
  const wy = e.deltaY ? -Math.sign(e.deltaY) * 120 : 0, wx = e.deltaX ? Math.sign(e.deltaX) * 120 : 0;
  mouseSend(e, { wy, wx });
}, { passive: false });

// ---- Klavye ----
const down = new Set();
function keyEv(e, isDown) {
  if (!connected || !$("#files").classList.contains("hidden")) return;
  if (document.activeElement && document.activeElement.tagName === "SELECT") return;
  e.preventDefault();
  if (!e.code) return;
  if (isDown) down.add(e.code); else down.delete(e.code);
  send({ t: "key", code: e.code, down: isDown });
}
window.addEventListener("keydown", (e) => keyEv(e, true));
window.addEventListener("keyup", (e) => keyEv(e, false));
window.addEventListener("blur", () => { for (const c of down) send({ t: "key", code: c, down: false }); down.clear(); });

// ---- Dosyalar ----
let localPath = "", remotePath = "", reqId = 1;
const panes = { local: $("#paneLocal"), remote: $("#paneRemote") };
const paths = { local: () => localPath, remote: () => remotePath };
const pending = {};

$("#filesBtn").addEventListener("click", () => {
  $("#files").classList.remove("hidden");
  list("local", localPath); list("remote", remotePath);
});
$("#filesClose").addEventListener("click", () => { $("#files").classList.add("hidden"); stage.focus(); });

function list(side, path) {
  const id = reqId++; pending[id] = side;
  send({ t: "ls", side, path, req: id });
}
function join(dir, name) { return !dir ? name : (dir.endsWith("\\") ? dir + name : dir + "\\" + name); }
function parent(p) {
  if (!p || /^[A-Za-z]:\\?$/.test(p)) return "";
  const i = p.replace(/\\$/, "").lastIndexOf("\\");
  const r = p.slice(0, i);
  return /^[A-Za-z]:$/.test(r) ? r + "\\" : r;
}
function fmtSize(n) { if (n < 1024) return n + " B"; if (n < 1048576) return (n / 1024).toFixed(0) + " KB"; if (n < 1073741824) return (n / 1048576).toFixed(1) + " MB"; return (n / 1073741824).toFixed(2) + " GB"; }

function onFileList(m) {
  const side = m.side, pane = panes[side];
  if (m.error) { alert(m.path + ": " + m.error); return; }
  if (side === "local") localPath = m.path; else remotePath = m.path;
  $(".path", pane).value = m.path || "(sürücüler)";
  const rows = $(".rows", pane); rows.replaceChildren();
  for (const f of m.entries) {
    const r = el("div", { class: "frow", "data-name": f.name, "data-dir": f.dir ? "1" : "" },
      el("span", {}, f.dir ? "📁" : "📄"), el("span", {}, f.name),
      el("span", { class: "sz" }, f.dir ? "" : fmtSize(f.size)),
      el("span", { class: "tm" }, f.mtime ? new Date(f.mtime * 1000).toLocaleString("tr-TR") : ""));
    r.addEventListener("click", (e) => {
      if (!e.ctrlKey && !e.shiftKey) rows.querySelectorAll(".sel").forEach(x => x.classList.remove("sel"));
      r.classList.toggle("sel");
    });
    r.addEventListener("dblclick", () => { if (f.dir) list(side, m.path ? join(m.path, f.name) : f.name); });
    rows.append(r);
  }
}
for (const side of ["local", "remote"]) {
  const pane = panes[side];
  $(".up", pane).addEventListener("click", () => list(side, parent(paths[side]())));
  $(".reload", pane).addEventListener("click", () => list(side, paths[side]()));
  $(".path", pane).addEventListener("keydown", (e) => { if (e.key === "Enter") list(side, e.target.value.replace("(sürücüler)", "")); });
  $(".mk", pane).addEventListener("click", () => {
    const n = prompt("Klasör adı:"); if (!n || !paths[side]()) return;
    send({ t: "fileop", side, op: "mkdir", path: join(paths[side](), n), req: reqId++ });
  });
  $(".del", pane).addEventListener("click", () => {
    const sel = selected(side); if (!sel.length) return;
    if (!confirm(sel.length + " öğe kalıcı olarak silinsin mi?")) return;
    for (const s of sel) send({ t: "fileop", side, op: "delete", path: join(paths[side](), s.name), req: reqId++ });
  });
}
function selected(side) {
  return [...panes[side].querySelectorAll(".frow.sel")].map(r => ({ name: r.dataset.name, dir: !!r.dataset.dir }));
}
function onFileOp(m) {
  if (!m.ok) alert("İşlem başarısız: " + m.error);
  list(m.side, paths[m.side]());
}
$("#sendBtn").addEventListener("click", () => {
  if (!remotePath) { alert("Önce uzak tarafta bir klasör açın."); return; }
  const sel = selected("local").filter(s => !s.dir);
  if (!sel.length) { alert("Gönderilecek dosyaları soldan seçin (klasörler henüz desteklenmiyor)."); return; }
  for (const s of sel) send({ t: "upload", local: join(localPath, s.name), remote: remotePath });
});
$("#recvBtn").addEventListener("click", () => {
  if (!localPath) { alert("Önce bu bilgisayarda bir klasör açın."); return; }
  const sel = selected("remote").filter(s => !s.dir);
  if (!sel.length) { alert("İndirilecek dosyaları sağdan seçin (klasörler henüz desteklenmiyor)."); return; }
  for (const s of sel) send({ t: "download", remote: join(remotePath, s.name), local: localPath });
});

const xferRows = {};
function onXfer(m) {
  let r = xferRows[m.id];
  if (m.state === "start") {
    const bar = el("progress", { max: 100, value: 0 });
    const st = el("span", { class: "muted" }, "başlıyor");
    const cancel = el("button", { class: "small ghost", onclick: () => send({ t: "cancel", id: m.id }) }, "İptal");
    r = xferRows[m.id] = { row: el("div", { class: "xfer" }, el("span", {}, m.dir === "up" ? "⬆" : "⬇"),
      el("span", { title: m.from + " → " + m.to }, m.name), bar, el("span", {}, st, " ", cancel)), bar, st, cancel, dir: m.dir };
    $("#xfers").prepend(r.row);
    return;
  }
  if (!r) return;
  if (m.state === "run") {
    if (m.total) { r.bar.max = m.total; r.bar.value = m.done; r.st.textContent = Math.floor(m.done * 100 / m.total) + "%"; }
    else { r.bar.removeAttribute("value"); r.st.textContent = fmtSize(m.done); }
  } else if (m.state === "done") {
    r.bar.max = 1; r.bar.value = 1; r.st.textContent = "tamam"; r.cancel.remove();
    list(r.dir === "up" ? "remote" : "local", r.dir === "up" ? remotePath : localPath);
  } else if (m.state === "error") {
    r.st.textContent = "hata: " + m.error; r.st.className = "err"; r.cancel.remove();
  }
}

connect();
