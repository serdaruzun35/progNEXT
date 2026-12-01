"use strict";
// ProgNEXT ikon seti: 24×24, çizgi (stroke) tabanlı, rengi yazı renginden alır.
// Kullanım (HTML): <svg class="ic"><use href="#i-monitor"/></svg>   (JS): icon("monitor")
// Bu betik <body>'nin ilk elemanı olarak yüklenir ve sembolleri sayfaya ekler.
(function () {
  const P = {
    monitor: '<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>',
    image: '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="9" cy="9" r="2"/><path d="M21 15l-5-5L5 21"/>',
    gauge: '<path d="M12 14l4-4"/><path d="M3.34 19a10 10 0 1 1 17.32 0"/>',
    scale: '<path d="M8 3H5a2 2 0 0 0-2 2v3M21 8V5a2 2 0 0 0-2-2h-3M3 16v3a2 2 0 0 0 2 2h3M16 21h3a2 2 0 0 0 2-2v-3"/>',
    keyboard: '<rect x="2" y="6" width="20" height="12" rx="2"/><path d="M6 10h.01M10 10h.01M14 10h.01M18 10h.01M7 14h10"/>',
    clipboard: '<rect x="8" y="2" width="8" height="4" rx="1"/><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"/>',
    folder: '<path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.7-.9l-.8-1.2A2 2 0 0 0 7.9 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2z"/>',
    "folder-plus": '<path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.7-.9l-.8-1.2A2 2 0 0 0 7.9 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2z"/><path d="M12 10v6M9 13h6"/>',
    file: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/>',
    power: '<path d="M18.36 6.64a9 9 0 1 1-12.73 0"/><path d="M12 2v10"/>',
    "arrow-up": '<path d="M12 19V5M5 12l7-7 7 7"/>',
    "arrow-right": '<path d="M5 12h14M13 6l6 6-6 6"/>',
    "arrow-left": '<path d="M19 12H5M11 6l-6 6 6 6"/>',
    refresh: '<path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><path d="M21 3v5h-5"/>',
    trash: '<path d="M3 6h18M8 6V4h8v2M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/>',
    x: '<path d="M18 6L6 18M6 6l12 12"/>',
    copy: '<rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
    sliders: '<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/>',
    download: '<path d="M12 3v12M7 10l5 5 5-5M5 21h14"/>',
    shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>',
    "shield-check": '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="M9 12l2 2 4-4"/>',
    key: '<circle cx="7.5" cy="15.5" r="4.5"/><path d="M10.7 12.3L21 2M17 6l3 3M15 8l2 2"/>',
    clock: '<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>',
    book: '<path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20V2H6.5A2.5 2.5 0 0 0 4 4.5z"/><path d="M6.5 17A2.5 2.5 0 0 0 4 19.5 2.5 2.5 0 0 0 6.5 22H20v-5"/>',
    search: '<circle cx="11" cy="11" r="7"/><path d="M21 21l-4.35-4.35"/>',
    login: '<path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4M10 17l5-5-5-5M15 12H3"/>',
    logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/>',
    save: '<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><path d="M17 21v-8H7v8M7 3v5h8"/>',
    check: '<path d="M20 6L9 17l-5-5"/>',
    rec: '<circle cx="12" cy="12" r="8"/><circle cx="12" cy="12" r="3.5" fill="currentColor"/>',
    terminal: '<rect x="2" y="4" width="20" height="16" rx="2"/><path d="M6 9l4 3-4 3M12 15h6"/>',
    "eye-off": '<path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19M1 1l22 22"/><path d="M14.12 14.12a3 3 0 1 1-4.24-4.24"/>',
    lock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
    link: '<path d="M10 14a5 5 0 0 0 7.07 0l3-3a5 5 0 0 0-7.07-7.07l-1 1"/><path d="M14 10a5 5 0 0 0-7.07 0l-3 3a5 5 0 0 0 7.07 7.07l1-1"/>',
    user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
    printer: '<path d="M6 9V2h12v7"/><rect x="2" y="9" width="20" height="9" rx="2"/><path d="M6 14h12v8H6z"/>',
    info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4M12 8h.01"/>',
    server: '<rect x="2" y="3" width="20" height="8" rx="2"/><rect x="2" y="13" width="20" height="8" rx="2"/><path d="M6 7h.01M6 17h.01"/>',
    globe: '<circle cx="12" cy="12" r="10"/><path d="M2 12h20M12 2a15 15 0 0 1 0 20M12 2a15 15 0 0 0 0 20"/>',
    eraser: '<path d="M7 21h10M5.6 15.4l8.5-8.5a2 2 0 0 1 2.8 0l2.2 2.2a2 2 0 0 1 0 2.8L12 19H8.4z"/>',
    pin: '<path d="M12 17v5M9 3h6l-1 6 4 3v2H6v-2l4-3z"/>',
    zap: '<path d="M13 2L4 14h7l-1 8 9-12h-7z"/>',
    volume: '<path d="M11 5L6 9H2v6h4l5 4z"/><path d="M15.5 8.5a5 5 0 0 1 0 7M19 5a10 10 0 0 1 0 14"/>',
    "volume-x": '<path d="M11 5L6 9H2v6h4l5 4z"/><path d="M22 9l-6 6M16 9l6 6"/>',
    maximize: '<path d="M8 3H3v5M21 8V3h-5M16 21h5v-5M3 16v5h5"/>',
    minimize: '<path d="M3 8h5V3M16 3v5h5M21 16h-5v5M8 21v-5H3"/>',
    "chevron-up": '<path d="M18 15l-6-6-6 6"/>',
    "chevron-down": '<path d="M6 9l6 6 6-6"/>',
    grip: '<circle cx="9" cy="6" r="1.2" fill="currentColor"/><circle cx="15" cy="6" r="1.2" fill="currentColor"/><circle cx="9" cy="12" r="1.2" fill="currentColor"/><circle cx="15" cy="12" r="1.2" fill="currentColor"/><circle cx="9" cy="18" r="1.2" fill="currentColor"/><circle cx="15" cy="18" r="1.2" fill="currentColor"/>',
    mouse: '<rect x="6" y="2" width="12" height="20" rx="6"/><path d="M12 6v4"/>',
    "mouse-off": '<rect x="6" y="2" width="12" height="20" rx="6"/><path d="M12 6v4M2 2l20 20"/>',
    grid: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
    list: '<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>',
    star: '<path d="M12 2l3.1 6.3 6.9 1-5 4.9 1.2 6.8L12 17.8 5.8 21l1.2-6.8-5-4.9 6.9-1z"/>',
    more: '<circle cx="12" cy="5" r="1.3" fill="currentColor"/><circle cx="12" cy="12" r="1.3" fill="currentColor"/><circle cx="12" cy="19" r="1.3" fill="currentColor"/>',
    home: '<path d="M3 11l9-8 9 8"/><path d="M5 10v10h14V10"/><path d="M10 20v-6h4v6"/>',
    layers: '<path d="M12 2l10 5-10 5L2 7z"/><path d="M2 12l10 5 10-5M2 17l10 5 10-5"/>',
    settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>',
    menu: '<path d="M3 6h18M3 12h18M3 18h18"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    history: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5M12 7v5l3 2"/>',
  };
  let s = '<svg xmlns="http://www.w3.org/2000/svg" style="display:none" aria-hidden="true">';
  for (const [k, v] of Object.entries(P)) s += `<symbol id="i-${k}" viewBox="0 0 24 24">${v}</symbol>`;
  document.body.insertAdjacentHTML("afterbegin", s + "</svg>");
  // ---- Açıklama baloncuğu: data-tip (başlık) + data-tipsub (açıklama) olan her öğede ----
  const tip = document.createElement("div");
  tip.className = "tip";
  document.body.appendChild(tip);
  let tipFor = null;
  function tipText(el) {
    let h = `<b>${esc(el.dataset.tip)}</b>`;
    const sel = el.dataset.menu && document.getElementById(el.dataset.menu);
    if (sel && sel.selectedIndex >= 0) h += ` <span class="tip-val">${esc(sel.options[sel.selectedIndex].text)}</span>`;
    if (el.dataset.tipsub) h += `<div>${esc(el.dataset.tipsub)}</div>`;
    return h;
  }
  function esc(s) { return String(s || "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c])); }
  function showTip(el) {
    tipFor = el;
    tip.innerHTML = tipText(el);
    tip.classList.add("on");
    const r = el.getBoundingClientRect(), t = tip.getBoundingClientRect();
    let x = r.left + r.width / 2 - t.width / 2, y = r.bottom + 8;
    if (y + t.height > innerHeight - 4) y = r.top - t.height - 8;
    x = Math.max(6, Math.min(x, innerWidth - t.width - 6));
    tip.style.left = x + "px"; tip.style.top = y + "px";
  }
  function hideTip() { tipFor = null; tip.classList.remove("on"); }
  document.addEventListener("mouseover", (e) => {
    const el = e.target.closest && e.target.closest("[data-tip]");
    if (el && el !== tipFor && !document.querySelector(".pop")) showTip(el);
    else if (!el && tipFor) hideTip();
  });
  document.addEventListener("mousedown", hideTip, true);
  window.addEventListener("blur", hideTip);
  window.refreshTip = (el) => { if (tipFor === el) showTip(el); };

  // ---- Açılır menü: data-menu="<select id>" olan düğme, gizli select'in seçeneklerini listeler ----
  let pop = null;
  function closeMenu() { if (pop) { pop.remove(); pop = null; } }
  window.closeMenu = closeMenu;
  document.addEventListener("click", (e) => {
    const btn = e.target.closest && e.target.closest("[data-menu]");
    if (pop && pop.dataset.for.startsWith("fn:")) return; // komut menüsü kendi işleyicisinde kapanır
    if (pop && (!btn || pop.dataset.for !== btn.dataset.menu) && !e.target.closest(".pop")) closeMenu();
    if (!btn || pop) return;
    const sel = document.getElementById(btn.dataset.menu);
    if (!sel) return;
    pop = document.createElement("div");
    pop.className = "pop";
    pop.dataset.for = btn.dataset.menu;
    const head = document.createElement("div");
    head.className = "pop-head";
    head.textContent = btn.dataset.tip;
    pop.appendChild(head);
    [...sel.options].forEach((o, i) => {
      const it = document.createElement("button");
      it.type = "button";
      it.className = "pop-item" + (i === sel.selectedIndex ? " on" : "");
      it.appendChild(window.icon("check", "pop-check"));
      it.appendChild(document.createTextNode(o.text));
      if (o.title) it.title = o.title;
      it.addEventListener("click", () => {
        sel.value = o.value;
        sel.dispatchEvent(new Event("change"));
        closeMenu();
      });
      pop.appendChild(it);
    });
    document.body.appendChild(pop);
    const r = btn.getBoundingClientRect(), p = pop.getBoundingClientRect();
    pop.style.left = Math.max(6, Math.min(r.left, innerWidth - p.width - 6)) + "px";
    pop.style.top = (r.bottom + 6) + "px";
    hideTip();
  });
  // openMenu: düğmenin altında komut menüsü. items: {head} | {sep:true} |
  // {label, icon, sub, on (true/false = onay işareti, undefined = yok), danger, disabled, click, keep}
  window.openMenu = function (btn, title, items) {
    if (pop && pop.dataset.for === "fn:" + btn.id) { closeMenu(); return; }
    closeMenu();
    pop = document.createElement("div");
    pop.className = "pop";
    pop.dataset.for = "fn:" + btn.id;
    if (title) { const h = document.createElement("div"); h.className = "pop-head"; h.textContent = title; pop.appendChild(h); }
    for (const it of items) {
      if (!it) continue;
      if (it.sep) { const d = document.createElement("div"); d.className = "pop-sep"; pop.appendChild(d); continue; }
      if (it.head) { const h = document.createElement("div"); h.className = "pop-head"; h.textContent = it.head; pop.appendChild(h); continue; }
      const b = document.createElement("button");
      b.type = "button";
      b.className = "pop-item" + (it.on ? " on" : "") + (it.danger ? " danger" : "") + (it.on === undefined && it.icon ? " has-ic" : "");
      if (it.disabled) b.disabled = true;
      b.appendChild(window.icon(it.on === undefined && it.icon ? it.icon : "check", it.on === undefined && it.icon ? "pop-ic" : "pop-check"));
      const t = document.createElement("span"); t.className = "pop-txt"; t.textContent = it.label;
      if (it.sub) { const sm = document.createElement("small"); sm.textContent = it.sub; t.appendChild(sm); }
      b.appendChild(t);
      b.addEventListener("click", (e) => { e.stopPropagation(); if (!it.keep) closeMenu(); it.click && it.click(); });
      pop.appendChild(b);
    }
    document.body.appendChild(pop);
    const r = btn.getBoundingClientRect(), p = pop.getBoundingClientRect();
    pop.style.left = Math.max(6, Math.min(r.left + r.width / 2 - p.width / 2, innerWidth - p.width - 6)) + "px";
    pop.style.top = Math.min(r.bottom + 6, innerHeight - p.height - 6) + "px";
    hideTip();
  };
  document.addEventListener("click", (e) => {
    if (pop && pop.dataset.for.startsWith("fn:") && !e.target.closest(".pop") && !(e.target.closest("button") && "fn:" + e.target.closest("button").id === pop.dataset.for)) closeMenu();
  }, true);
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && pop) { closeMenu(); e.stopPropagation(); } }, true);
  window.addEventListener("resize", closeMenu);

  // Tema: "" (sisteme uy) | "light" | "dark" — Ayarlar → Genel → Tema
  window.applyTheme = function (t) {
    if (t) document.documentElement.dataset.theme = t; else delete document.documentElement.dataset.theme;
  };
  const qt = new URLSearchParams(location.search).get("tema");
  if (qt === "light" || qt === "dark") window.applyTheme(qt);

  window.icon = function (name, cls) {
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    svg.setAttribute("class", "ic" + (cls ? " " + cls : ""));
    svg.setAttribute("aria-hidden", "true");
    const use = document.createElementNS(ns, "use");
    use.setAttribute("href", "#i-" + name);
    svg.appendChild(use);
    return svg;
  };
})();
