"use strict";
const $ = (s, r = document) => r.querySelector(s);
const canvas = $("#screen"), ctx2d = canvas.getContext("2d", { alpha: false });
const stage = $("#stage"), rcursor = $("#rcursor");
let ws, connected = false, closed = false, screens = [], screenIdx = 0, remoteW = 0, remoteH = 0;
let frames = 0, bytes = 0, lastStat = performance.now(), captureMethod = "", codecName = "", connKind = "";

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
    if (typeof ev.data !== "string") {
      const t = new Uint8Array(ev.data, 0, 1)[0];
      if (t === 103) playAudio(ev.data); else if (t === 104) onH264(ev.data); else onVideo(ev.data);
      return;
    }
    const m = JSON.parse(ev.data);
    switch (m.t) {
      case "status": overlay(m.text); break;
      case "auth":
        connected = true; closed = false; overlay(""); stopAutoReconnect();
        $("#ov2fa").classList.add("hidden"); $("#ovReconnect").classList.add("hidden");
        $("#title").textContent = (m.host || "") + "  ·  " + fmtId(m.id);
        setTitle("ProgNEXT – " + (m.host || m.id));
        setScreens(m.screens);
        localPath = m.local_home ? m.local_home + "\\Desktop" : "";
        connKind = m.direct ? "P2P" : "Röle";
        applyOptions(m.opt || {}, m.perms || { input: true, clipboard: true, files: true }, m.clip_on !== false);
        sendSettings();
        if (perms.audio) send({ t: "audio", on: !muted });
        stage.focus();
        break;
      case "info":
        setScreens(m.screens);
        $("#desk").classList.toggle("hidden", !m.desktop || m.desktop.toLowerCase() === "default");
        $("#desk").textContent = m.desktop === "Winlogon" ? "Güvenli masaüstü" : m.desktop;
        captureMethod = m.capture || "";
        codecName = m.codec || codecName;
        break;
      case "closed":
        closed = true; connected = false;
        $("#ov2fa").classList.add("hidden");
        overlay(m.reason || "Bağlantı kapandı", false, true);
        $("#ovReconnect").classList.remove("hidden");
        $("#title").textContent = "Bağlantı yok";
        setRec(false); playT = 0;
        if (m.restarting) autoReconnect(); else stopAutoReconnect();
        break;
      case "need2fa":
        overlay("Karşı tarafta iki faktörlü doğrulama açık. Doğrulama uygulamasındaki 6 haneli kodu girin.", false);
        $("#ov2fa").classList.remove("hidden");
        $("#code2fa").value = ""; $("#code2fa").focus();
        break;
      case "rec": setRec(m.on); break;
      case "termout": termWrite(m.id, m.data); break;
      case "sessions": setSessions(m.list || []); break;
      case "term": onTermEvent(m); break;
      case "rstatus":
        setPrivacy(!!m.privacy);
        blocked = !!m.block_input;
        setHost(!!m.host_no_audio, !!m.host_no_input);
        setHostRec(!!m.host_no_record);
        if (m.error) onClipToast({ state: "error", text: m.error });
        break;
      case "filelist": onFileList(m); break;
      case "fileop": onFileOp(m); break;
      case "xfer": onXfer(m); break;
      case "pasteReady": sendPasteKeys(); break;
      case "pasteFailed": pasteWait = false; break;
      case "cliptoast": onClipToast(m); break;
    }
  };
  ws.onclose = () => { if (!closed) overlay("Yerel bağlantı kapandı", false, true); };
}

function setScreens(list) {
  if (!list || !list.length) return;
  screens = list;
  const sel = $("#screenSel"); sel.replaceChildren();
  list.forEach((s, i) => sel.append(el("option", { value: i }, `Ekran ${i + 1}${s.primary ? " (birincil)" : ""} · ${s.w}×${s.h}`)));
  if (screenIdx >= list.length) screenIdx = 0;
  sel.value = screenIdx;
}
function sendSettings() {
  // Kare hızı ana penceredeki Ayarlar'dan gelir (arka uç ekler); 0 = otomatik
  send({ t: "settings", screen: screenIdx, quality: +$("#qualSel").value, codec: wantCodec() });
}
// Kodlayıcı: Ayarlar → Görüntüle → Varsayılan Kodlayıcı ("" otomatik). H.264 yalnızca bu pencere çözebiliyorsa.
function wantCodec() {
  const pref = (typeof opt !== "undefined" && opt.codec) || "";
  return pref !== "jpeg" && h264OK ? "h264" : "jpeg";
}
$("#screenSel").addEventListener("change", (e) => { screenIdx = +e.target.value; sendSettings(); });
$("#qualSel").addEventListener("change", sendSettings);
$("#scaleSel").addEventListener("change", (e) => { stage.classList.toggle("actual", e.target.value === "actual"); layoutCanvas(); });

// Sığdır: uzak ekranı pencereye en-boy oranını koruyarak sığdırır (büyütmez).
// Gerçek boyut: 1:1 gösterir; kaydırma çubuğu yoktur, fare kenara gidince görüntü kayar.
function layoutCanvas() {
  if (!remoteW) return;
  let w = remoteW, h = remoteH;
  if (!stage.classList.contains("actual")) {
    const r = stage.getBoundingClientRect();
    const s = Math.min(r.width / remoteW, r.height / remoteH, 1);
    w = Math.floor(remoteW * s); h = Math.floor(remoteH * s);
  }
  canvas.style.width = w + "px"; canvas.style.height = h + "px";
  drawCursor(...lastCursor);
}
new ResizeObserver(layoutCanvas).observe(stage);

let pan = { x: 0, y: 0, raf: 0 };
function panStep() {
  pan.raf = 0;
  if (!pan.x && !pan.y) return;
  stage.scrollLeft += pan.x; stage.scrollTop += pan.y;
  drawCursor(...lastCursor);
  pan.raf = requestAnimationFrame(panStep);
}
function edgePan(e) {
  if (!stage.classList.contains("actual") || opt.scroll === "bars") { pan.x = pan.y = 0; return; }
  if (opt.scroll !== "edge") { // otomatik kaydır: görüntü fareyi orantılı olarak izler
    const r = stage.getBoundingClientRect();
    const fx = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), fy = Math.min(1, Math.max(0, (e.clientY - r.top) / r.height));
    stage.scrollLeft = fx * (stage.scrollWidth - stage.clientWidth);
    stage.scrollTop = fy * (stage.scrollHeight - stage.clientHeight);
    return;
  }
  const r = stage.getBoundingClientRect(), E = 48, k = 0.45;
  const d = (v, lo, hi) => v < lo + E ? -(lo + E - v) * k : v > hi - E ? (v - (hi - E)) * k : 0;
  pan.x = Math.round(d(e.clientX, r.left, r.right)); pan.y = Math.round(d(e.clientY, r.top, r.bottom));
  if ((pan.x || pan.y) && !pan.raf) pan.raf = requestAnimationFrame(panStep);
}
stage.addEventListener("mousemove", edgePan);
stage.addEventListener("mouseleave", () => { pan.x = pan.y = 0; });
let clipOn = true;

// ---- Ayarlar'dan gelen varsayılanlar ve karşı tarafın izinleri ----
let opt = {}, perms = { input: true, clipboard: true, files: true };
function viewOnly() { return !!opt.view_only || !perms.input; }
function applyOptions(o, p, clipStart) {
  opt = o; perms = p;
  applyTheme(o.theme || "");
  if (o.scale === "actual") { $("#scaleSel").value = "actual"; stage.classList.add("actual"); }
  stage.classList.toggle("bars", o.scroll === "bars");
  const q = $("#qualSel");
  if (o.quality && ![...q.options].some(x => +x.value === o.quality)) q.append(el("option", { value: o.quality }, "Özel (" + o.quality + ")"));
  if (o.quality) q.value = String(o.quality);
  $("#stats").classList.toggle("hidden", !o.show_stats);
  $("#kbBtn").classList.toggle("hidden", viewOnly());
  $("#filesBtn").classList.toggle("hidden", !p.files);
  $("#recBtn").classList.toggle("hidden", p.record === false);
  $("#termBtn").classList.toggle("hidden", !p.terminal || !!o.view_only);
  $("#muteBtn").classList.toggle("hidden", !p.audio);
  canvas.style.cursor = viewOnly() ? "default" : "";
  if (viewOnly()) $("#title").textContent += o.view_only ? "  ·  Görünüm modu" : "  ·  Karşı taraf kontrole izin vermiyor";
  clipOn = clipStart;
  updateMute();
  layoutCanvas();
  requestAnimationFrame(placeFtb);
}
function toggleClip() { clipOn = !clipOn; send({ t: "clipsync", on: clipOn }); }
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
    if (sw !== remoteW || sh !== remoteH) { remoteW = canvas.width = sw; remoteH = canvas.height = sh; layoutCanvas(); }
    const bmps = await Promise.all(tiles.map(t => createImageBitmap(t.blob).catch(() => null)));
    bmps.forEach((b, i) => { if (b) { ctx2d.drawImage(b, tiles[i].x, tiles[i].y); b.close(); } });
    drawCursor(cx, cy);
    send({ t: "ack", seq });
  });
}
let lastCursor = [-1, -1];
function drawCursor(cx, cy) {
  lastCursor = [cx, cy];
  if (cx < 0 || !remoteW || opt.hide_cursor) { rcursor.style.display = "none"; return; }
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
  if (connected) $("#stats").textContent = `${(frames / dt).toFixed(0)} kare/sn · ${(bytes * 8 / dt / 1e6).toFixed(1)} Mbit/sn` + (codecName ? " · " + codecName : "") + (captureMethod ? " · " + captureMethod : "") + (connKind ? " · " + connKind : "");
  frames = 0; bytes = 0; lastStat = now;
}, 1000);

// ---- Fare ----
let buttons = 0, pendingMove = null, moveTimer = null, lastPos = { x: 0, y: 0 };
function toRemote(e) {
  const r = canvas.getBoundingClientRect();
  return { x: Math.round((e.clientX - r.left) * remoteW / r.width), y: Math.round((e.clientY - r.top) * remoteH / r.height) };
}
function mouseSend(e, extra = {}) {
  if (!connected || !remoteW || viewOnly()) return;
  const p = toRemote(e);
  lastPos = p;
  send({ t: "mouse", x: p.x, y: p.y, b: mapButtons(buttons), ...extra });
}
// sol-sağ fare tuşlarını değiştir (bit0 sol, bit1 sağ)
function mapButtons(b) { return opt.swap_buttons ? (b & ~3) | ((b & 1) << 1) | ((b & 2) >> 1) : b; }
canvas.addEventListener("mousemove", (e) => {
  pendingMove = e;
  if (!moveTimer) moveTimer = setTimeout(() => { moveTimer = null; if (pendingMove) mouseSend(pendingMove); pendingMove = null; }, 16);
});
canvas.addEventListener("mousedown", (e) => { e.preventDefault(); stage.focus(); buttons = e.buttons & 7; mouseSend(e); });
window.addEventListener("mouseup", (e) => { if (buttons) { buttons = e.buttons & 7; if (e.target === canvas) mouseSend(e); else if (!viewOnly()) send({ t: "mouse", x: lastPos.x, y: lastPos.y, b: mapButtons(buttons) }); } });
canvas.addEventListener("contextmenu", (e) => e.preventDefault());
canvas.addEventListener("wheel", (e) => {
  e.preventDefault();
  if (stage.classList.contains("actual") && e.ctrlKey) return;
  const rv = opt.reverse_wheel ? -1 : 1;
  const wy = e.deltaY ? -Math.sign(e.deltaY) * 120 * rv : 0, wx = e.deltaX ? Math.sign(e.deltaX) * 120 * rv : 0;
  mouseSend(e, { wy, wx });
}, { passive: false });

// ---- Klavye ----
const down = new Set();
function keyEv(e, isDown) {
  if (!connected || !$("#files").classList.contains("hidden") || !$("#term").classList.contains("hidden") || document.querySelector(".pop")) return;
  if (viewOnly()) return;
  if (document.activeElement && document.activeElement.tagName === "SELECT") return;
  e.preventDefault();
  if (!e.code) return;
  // Ctrl+V: önce bu bilgisayarın panosundaki dosyalar (varsa) uzağa aktarılır, sonra tuş gönderilir
  if (e.code === "KeyV" && (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && opt.clip_files) {
    if (isDown && !e.repeat && !pasteWait) { pasteWait = true; send({ t: "paste" }); }
    return;
  }
  if (!isDown && e.code === "KeyV" && !down.has("KeyV")) return;
  if (isDown) down.add(e.code); else down.delete(e.code);
  send({ t: "key", code: e.code, down: isDown });
}
let pasteWait = false;
function sendPasteKeys() {
  pasteWait = false;
  const held = down.has("ControlLeft") || down.has("ControlRight");
  if (!held) send({ t: "key", code: "ControlLeft", down: true });
  send({ t: "key", code: "KeyV", down: true });
  send({ t: "key", code: "KeyV", down: false });
  if (!held) send({ t: "key", code: "ControlLeft", down: false });
}

// ---- Pano dosya aktarımı bildirimi ----
let toastTimer = null;
function onClipToast(m) {
  const t = $("#toast");
  clearTimeout(toastTimer);
  t.className = "toast " + m.state;
  $("#toastText").textContent = m.text;
  const bar = $("#toastBar");
  bar.classList.toggle("hidden", m.state !== "run");
  if (m.state === "run") { if (m.pct != null) bar.value = m.pct; else bar.removeAttribute("value"); }
  if (m.state !== "run") toastTimer = setTimeout(() => t.classList.add("hidden"), m.state === "error" ? 10000 : 6000);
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
      el("span", {}, f.dir ? icon("folder", "dir") : icon("file")), el("span", {}, f.name),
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
    const cancel = el("button", { class: "small ghost", onclick: () => send({ t: "cancel", id: m.id }) }, icon("x"), "İptal");
    r = xferRows[m.id] = { row: el("div", { class: "xfer" }, el("span", {}, icon(m.dir === "up" ? "arrow-up" : "download")),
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
$("#toastClose").addEventListener("click", () => $("#toast").classList.add("hidden"));

// ---- Kayıt, girişi engelleme, yeniden başlatma, 2FA, yeniden bağlanma ----
let recording = false, blocked = false, reconTimer = null, reconTries = 0;
function setRec(on) {
  recording = !!on;
  $("#recBtn").innerHTML = '<span class="recdot"></span>' + (recording ? "KAYIT" : "REC");
  $("#recBtn").classList.toggle("on", recording);
  $("#recBtn").dataset.tip = recording ? "Kaydediliyor" : "Oturumu kaydet";
  $("#recBtn").dataset.tipsub = "Uzak ekranı video (AVI) olarak kaydeder. Tıklayın: " + (recording ? "durdur" : "başlat");
  refreshTip($("#recBtn"));
}
$("#recBtn").addEventListener("click", () => {
  if (hostNoRecord && !recording) { onClipToast({ state: "error", text: "Karşı taraf oturumun kaydedilmesine izin vermiyor." }); return; }
  send({ t: "record", on: !recording });
});
var hostNoRecord = false;
function setHostRec(no) {
  if (no === hostNoRecord) return;
  hostNoRecord = no;
  const b = $("#recBtn");
  b.classList.toggle("off", no);
  b.dataset.tip = no ? "Kayıt izni yok" : "Oturumu kaydet";
  b.dataset.tipsub = no ? "Karşı taraf oturumun kaydedilmesine izin vermiyor" : "Uzak ekranı video (AVI) olarak kaydeder. Karşı tarafın ekranında \"kaydediliyor\" uyarısı çıkar. Tıklayın: başlat";
  refreshTip(b);
  if (no) onClipToast({ state: "error", text: "Karşı taraf oturumun kaydedilmesine izin vermiyor." });
}
function askRestart() {
  if (confirm("Uzak bilgisayar şimdi yeniden başlatılsın mı?\n\nKaydedilmemiş işler kaybolabilir. Bilgisayar açıldığında kendiliğinden yeniden bağlanılır.")) send({ t: "restart" });
}
$("#ov2fa").addEventListener("submit", (e) => {
  e.preventDefault();
  const c = $("#code2fa").value.replace(/\s/g, "");
  if (!/^\d{6}$/.test(c)) { $("#code2fa").focus(); return; }
  $("#ov2fa").classList.add("hidden");
  overlay("Kod doğrulanıyor…");
  send({ t: "code2fa", code: c });
});
$("#ovReconnect").addEventListener("click", () => { stopAutoReconnect(); reconnectNow(); });
function reconnectNow() {
  $("#ovReconnect").classList.add("hidden");
  overlay("Yeniden bağlanılıyor…");
  send({ t: "reconnect" });
}
// Yeniden başlatmadan sonra: bilgisayar açılana kadar 15 sn'de bir dener (en fazla ~6 dk)
function autoReconnect() {
  stopAutoReconnect();
  reconTries = 0;
  $("#ovText").textContent = "Uzak bilgisayar yeniden başlatılıyor… Açıldığında kendiliğinden bağlanılacak.";
  reconTimer = setInterval(() => {
    if (connected) { stopAutoReconnect(); return; }
    if (++reconTries > 24) { stopAutoReconnect(); return; }
    send({ t: "reconnect" });
  }, 15000);
}
function stopAutoReconnect() { if (reconTimer) clearInterval(reconTimer); reconTimer = null; }

// ---- Gizlilik modu ----
let privacyOn = false;
function setPrivacy(on) { privacyOn = on; }

// ---- Terminal ----
let termId = 0, termNext = 1, termHist = [], termHistPos = 0;
const termOut = $("#termOut");
function termWrite(id, text) {
  if (id !== termId) return;
  const atEnd = termOut.scrollTop + termOut.clientHeight >= termOut.scrollHeight - 8;
  termOut.append(document.createTextNode(text.replace(/\r\n/g, "\n")));
  if (termOut.textContent.length > 400000) termOut.textContent = termOut.textContent.slice(-300000);
  if (atEnd) termOut.scrollTop = termOut.scrollHeight;
}
function termStart() {
  if (termId) send({ t: "term_close", id: termId });
  termId = termNext++;
  termOut.textContent = "";
  $("#termUser").textContent = " · başlatılıyor…";
  send({ t: "term_open", id: termId, shell: $("#termShell").value });
}
function onTermEvent(m) {
  if (m.id !== termId) return;
  if (m.error) { termOut.append(document.createTextNode("\n[Hata] " + m.error + "\n")); $("#termUser").textContent = ""; termId = 0; return; }
  if (m.opened) { $("#termUser").textContent = m.user ? " · " + m.user : ""; $("#termIn").focus(); }
  if (m.exited) { termOut.append(document.createTextNode("\n[Oturum sona erdi]\n")); $("#termUser").textContent = ""; termId = 0; }
}
$("#termBtn").addEventListener("click", () => {
  $("#term").classList.remove("hidden");
  if (!termId) termStart();
  setTimeout(() => $("#termIn").focus(), 50);
});
$("#termClose").addEventListener("click", () => { $("#term").classList.add("hidden"); stage.focus(); });
$("#termNew").addEventListener("click", termStart);
$("#termShell").addEventListener("change", termStart);
$("#termForm").addEventListener("submit", (e) => {
  e.preventDefault();
  const line = $("#termIn").value;
  if (!termId) termStart();
  if (line.trim()) { termHist.push(line); if (termHist.length > 200) termHist.shift(); }
  termHistPos = termHist.length;
  termWrite(termId, line + "\n");
  send({ t: "term_input", id: termId, data: line + "\r\n" });
  $("#termIn").value = "";
});
$("#termIn").addEventListener("keydown", (e) => {
  if (e.key === "ArrowUp" && termHistPos > 0) { termHistPos--; e.target.value = termHist[termHistPos]; e.preventDefault(); }
  else if (e.key === "ArrowDown") { termHistPos = Math.min(termHist.length, termHistPos + 1); e.target.value = termHist[termHistPos] || ""; e.preventDefault(); }
});

// ---- Windows oturumları (konsol / RDP) ----
let curSession = 0;
function setSessions(list) {
  const sel = $("#sessSel"); sel.replaceChildren();
  for (const x of list) {
    sel.append(el("option", { value: x.id }, `${x.user} — ${x.name === "Console" ? "Konsol" : x.name}`));
    if (x.current) curSession = x.id;
  }
  sel.value = String(curSession);
  sessCount = list.length;
}
$("#sessSel").addEventListener("change", (e) => {
  const id = +e.target.value;
  if (id && id !== curSession) { overlay("Oturum değiştiriliyor…"); send({ t: "switch_session", id }); }
});

// ---- Yüzen araç çubuğu: menüler ----
var sessCount = 0;
const selItems = (id) => [...$("#" + id).options].map(o => ({ label: o.text, on: o.selected, click: () => { $("#" + id).value = o.value; $("#" + id).dispatchEvent(new Event("change")); } }));
$("#actBtn").addEventListener("click", (e) => openMenu(e.currentTarget, "Eylemler", [
  !viewOnly() && { label: "Ctrl+Alt+Del gönder", icon: "keyboard", click: () => { send({ t: "cad" }); stage.focus(); } },
  perms.clipboard && { label: "Pano eşitleme", sub: "Metin ve dosyalar Ctrl+C / Ctrl+V ile paylaşılır", on: clipOn, click: toggleClip },
  perms.block_input && !viewOnly() && { label: "Kullanıcı girişini engelle", sub: "Uzaktaki kişinin klavye ve faresi kilitlenir", on: blocked, click: () => send({ t: "blockinput", on: !blocked }) },
  perms.privacy && !viewOnly() && { label: "Gizlilik modu", sub: "Uzak ekran karartılır, siz görmeye devam edersiniz", on: privacyOn, click: () => send({ t: "privacy", on: !privacyOn }) },
  { label: "Ekranı yenile", icon: "refresh", click: () => send({ t: "refresh" }) },
  sessCount > 1 && { head: "Windows oturumu" },
  ...(sessCount > 1 ? selItems("sessSel") : []),
  perms.restart && { sep: true },
  perms.restart && { label: "Uzak bilgisayarı yeniden başlat", icon: "power", danger: true, click: askRestart },
]));
$("#dispBtn").addEventListener("click", (e) => openMenu(e.currentTarget, "", [
  screens.length > 1 && { head: "Ekran" },
  ...(screens.length > 1 ? selItems("screenSel") : []),
  { head: "Görüntü kalitesi" }, ...selItems("qualSel"),
  { head: "Ölçek" }, ...selItems("scaleSel"),
  { sep: true },
  { label: "Bağlantı bilgisini göster", sub: "Kare hızı ve bant genişliği", on: !$("#stats").classList.contains("hidden"), click: () => { $("#stats").classList.toggle("hidden"); placeFtb(); } },
]));
function combo(...codes) {
  for (const c of codes) send({ t: "key", code: c, down: true });
  for (const c of codes.slice().reverse()) send({ t: "key", code: c, down: false });
  stage.focus();
}
$("#kbBtn").addEventListener("click", (e) => openMenu(e.currentTarget, "Tuş gönder", [
  { label: "Ctrl + Alt + Del", sub: "Kilit / oturum açma ekranı", icon: "keyboard", click: () => { send({ t: "cad" }); stage.focus(); } },
  { label: "Windows tuşu", sub: "Başlat menüsü", icon: "grid", click: () => combo("MetaLeft") },
  { label: "Alt + Tab", sub: "Pencereler arasında geçiş", icon: "copy", click: () => combo("AltLeft", "Tab") },
  { label: "Ctrl + Shift + Esc", sub: "Görev Yöneticisi", icon: "list", click: () => combo("ControlLeft", "ShiftLeft", "Escape") },
  { label: "Windows + D", sub: "Masaüstünü göster", icon: "monitor", click: () => combo("MetaLeft", "KeyD") },
  { label: "Windows + E", sub: "Dosya Gezgini", icon: "folder", click: () => combo("MetaLeft", "KeyE") },
  { label: "Alt + F4", sub: "Etkin pencereyi kapat", icon: "x", click: () => combo("AltLeft", "F4") },
  { label: "Print Screen", sub: "Ekran görüntüsü", icon: "image", click: () => combo("PrintScreen") },
]));
$("#recBtn").addEventListener("click", () => send({ t: "record", on: !recording }));

// ---- Ses ----
var muted = false, hostNoAudio = false, hostNoInput = false, actx = null, playT = 0;
try { muted = localStorage.getItem("pn_mute") === "1"; } catch {}
function updateMute() {
  const b = $("#muteBtn"), silent = muted || hostNoAudio;
  b.querySelector("use").setAttribute("href", silent ? "#i-volume-x" : "#i-volume");
  b.classList.toggle("off", silent);
  b.dataset.tip = hostNoAudio ? "Karşı taraf sesi kapattı" : muted ? "Ses kapalı" : "Ses açık";
  b.dataset.tipsub = hostNoAudio ? "Uzaktaki kişi bilgisayarının sesini paylaşmayı durdurdu" : "Uzak bilgisayarda çalan ses buradan duyulur. Tıklayın: " + (muted ? "sesi aç" : "sessize al");
  refreshTip(b);
}
$("#muteBtn").addEventListener("click", () => {
  muted = !muted;
  try { localStorage.setItem("pn_mute", muted ? "1" : "0"); } catch {}
  send({ t: "audio", on: !muted });
  if (!muted && actx) actx.resume();
  playT = 0;
  updateMute();
});
function playAudio(buf) {
  if (muted) return;
  const dv = new DataView(buf), rate = dv.getUint32(1, true), ch = dv.getUint8(5);
  const n = ch ? Math.floor((buf.byteLength - 6) / 2 / ch) : 0;
  if (!n || !rate) return;
  if (!actx) { try { actx = new AudioContext({ latencyHint: "interactive" }); } catch { return; } }
  if (actx.state === "suspended") actx.resume();
  const ab = actx.createBuffer(ch, n, rate);
  for (let c = 0; c < ch; c++) {
    const d = ab.getChannelData(c);
    for (let i = 0; i < n; i++) d[i] = dv.getInt16(6 + (i * ch + c) * 2, true) / 32768;
  }
  const src = actx.createBufferSource();
  src.buffer = ab; src.connect(actx.destination);
  const now = actx.currentTime;
  // küçük bir tampon (~80 ms) ile kesintisiz çal; gecikme birikirse sıfırla
  if (playT < now + 0.02 || playT > now + 0.6) playT = now + 0.08;
  src.start(playT); playT += ab.duration;
}
// Tarayıcı ses politikası: ilk tıklamada ses bağlamını etkinleştir
addEventListener("pointerdown", () => { if (actx && actx.state === "suspended") actx.resume(); }, true);
function setHost(noAudio, noInput) {
  hostNoAudio = noAudio; updateMute();
  if (noInput !== hostNoInput) onClipToast({ state: noInput ? "error" : "done", text: noInput ? "Karşı taraf uzaktan kontrolü durdurdu; yalnızca izleyebilirsiniz." : "Karşı taraf uzaktan kontrole yeniden izin verdi." });
  hostNoInput = noInput;
  const note = $("#hostNote");
  note.textContent = noInput ? "Kontrol durduruldu" : "";
  note.classList.toggle("hidden", !noInput);
  placeFtb();
}

// ---- Tutamak: taşı, tam ekran, gizle / sabitle ----
const ftb = $("#ftb");
var pinned = true, ftbX = 0.5;
try { pinned = localStorage.getItem("pn_pin") !== "0"; ftbX = +(localStorage.getItem("pn_ftbx") || 0.5); } catch {}
function placeFtb() {
  const half = ftb.offsetWidth / 2 / innerWidth;
  ftbX = half >= 0.5 ? 0.5 : Math.min(1 - half, Math.max(half, ftbX || 0.5));
  ftb.style.left = (ftbX * 100) + "%";
}
function setPinned(p) {
  pinned = p;
  try { localStorage.setItem("pn_pin", p ? "1" : "0"); } catch {}
  const b = $("#pinBtn");
  b.classList.toggle("on", p);
  b.dataset.tip = p ? "Araç çubuğu sabit" : "Araç çubuğu kendiliğinden gizlenir";
  b.dataset.tipsub = p ? "Tıklayın: fare uzaklaşınca kendiliğinden gizlensin" : "Fareyi üstteki tutamağa getirince açılır. Tıklayın: sabitle";
  refreshTip(b);
}
function setCollapsed(c) {
  ftb.classList.toggle("collapsed", c);
  $("#hideBtn").querySelector("use").setAttribute("href", c ? "#i-chevron-down" : "#i-chevron-up");
  $("#hideBtn").dataset.tip = c ? "Araç çubuğunu göster" : "Araç çubuğunu gizle";
  refreshTip($("#hideBtn"));
  requestAnimationFrame(placeFtb);
}
$("#pinBtn").addEventListener("click", () => setPinned(!pinned));
$("#hideBtn").addEventListener("click", () => setCollapsed(!ftb.classList.contains("collapsed")));
let autoHideTimer = null;
ftb.addEventListener("mouseenter", () => { clearTimeout(autoHideTimer); if (!pinned) setCollapsed(false); });
ftb.addEventListener("mouseleave", () => {
  clearTimeout(autoHideTimer);
  if (!pinned) autoHideTimer = setTimeout(() => { if (!document.querySelector(".pop")) setCollapsed(true); }, 1200);
});
$("#fsBtn").addEventListener("click", async () => {
  let on;
  try {
    if (window.tamEkran) on = await window.tamEkran();
    else { if (document.fullscreenElement) await document.exitFullscreen(); else await document.documentElement.requestFullscreen(); on = !!document.fullscreenElement; }
  } catch { return; }
  $("#fsBtn").querySelector("use").setAttribute("href", on ? "#i-minimize" : "#i-maximize");
  $("#fsBtn").dataset.tip = on ? "Tam ekrandan çık" : "Tam ekran";
  refreshTip($("#fsBtn"));
  stage.focus();
});
$("#dragBtn").addEventListener("mousedown", (e) => {
  e.preventDefault();
  const startX = e.clientX, start = ftbX;
  const mv = (ev) => { ftbX = start + (ev.clientX - startX) / innerWidth; placeFtb(); };
  const up = () => { removeEventListener("mousemove", mv); removeEventListener("mouseup", up); try { localStorage.setItem("pn_ftbx", String(ftbX)); } catch {} };
  addEventListener("mousemove", mv); addEventListener("mouseup", up);
});
addEventListener("resize", placeFtb);
setPinned(pinned);
placeFtb();
updateMute();
// Sabit değilse açıldıktan kısa süre sonra gizle
setTimeout(() => { if (!pinned && !ftb.matches(":hover")) setCollapsed(true); }, 2500);

// ---- H.264 (WebCodecs) ----
// Ajan H.264 Annex B kareleri gönderir; tarayıcının (WebView2) donanım hızlandırmalı çözücüsü çözer.
// Çözücü hata verirse veya ilk kare anahtar kare değilse yeniden anahtar kare istenir.
var h264OK = false, vdec = null, vdecNeedKey = true;
const h264Pending = new Map(); // seq → imleç
const H264_CONFIG = { codec: "avc1.42E033", optimizeForLatency: true, hardwareAcceleration: "prefer-hardware" };
(async () => {
  try {
    if (typeof VideoDecoder !== "undefined") {
      const r = await VideoDecoder.isConfigSupported(H264_CONFIG);
      h264OK = !!r.supported;
      if (!h264OK) { const r2 = await VideoDecoder.isConfigSupported({ codec: "avc1.42E033" }); h264OK = !!r2.supported; if (h264OK) delete H264_CONFIG.hardwareAcceleration; }
    }
  } catch { h264OK = false; }
  if (connected) sendSettings();
})();
function newDecoder() {
  if (vdec) { try { vdec.close(); } catch {} }
  h264Pending.clear();
  vdecNeedKey = true;
  vdec = new VideoDecoder({
    output: (frame) => {
      const seq = frame.timestamp, cur = h264Pending.get(seq) || { cx: -1, cy: -1 };
      h264Pending.delete(seq);
      const w = frame.displayWidth, h = frame.displayHeight;
      if (w !== remoteW || h !== remoteH) { remoteW = canvas.width = w; remoteH = canvas.height = h; layoutCanvas(); }
      ctx2d.drawImage(frame, 0, 0);
      frame.close();
      drawCursor(cur.cx, cur.cy);
      send({ t: "ack", seq });
    },
    error: () => { vdec = null; vdecNeedKey = true; h264Pending.clear(); send({ t: "refresh" }); },
  });
  vdec.configure(H264_CONFIG);
}
function onH264(buf) {
  const dv = new DataView(buf);
  const seq = dv.getUint32(1, true);
  const cx = dv.getInt16(9, true), cy = dv.getInt16(11, true), key = (dv.getUint8(13) & 1) === 1;
  frames++; bytes += buf.byteLength;
  if (!vdec || vdec.state === "closed") newDecoder();
  if (vdecNeedKey && !key) { send({ t: "ack", seq }); send({ t: "refresh" }); return; }
  vdecNeedKey = false;
  h264Pending.set(seq, { cx, cy });
  try {
    vdec.decode(new EncodedVideoChunk({ type: key ? "key" : "delta", timestamp: seq, data: new Uint8Array(buf, 14) }));
  } catch {
    h264Pending.delete(seq); send({ t: "ack", seq }); vdec = null; send({ t: "refresh" });
  }
}
