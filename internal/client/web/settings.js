"use strict";
// Ayarlar sayfası — RustDesk'in Ayarlar menüsüyle aynı düzen: Genel, Güvenlik, Ağ, Görüntüle, Hesap, Yazıcı, Hakkında.
// Henüz ProgNEXT'te olmayan seçenekler devre dışı ve "Yakında" etiketiyle gösterilir.
(function () {
  const S = { prefs: null, pol: null, polDirty: false, sec: "genel" };
  const page = document.getElementById("settingsPage");
  const content = document.getElementById("scontent");
  const msgBox = document.getElementById("smsg");

  const h = (tag, attrs = {}, ...kids) => el(tag, attrs, ...kids);
  const soonTag = () => h("span", { class: "soon" }, "Yakında");
  function flash(text, bad) {
    msgBox.textContent = text; msgBox.className = "smsg on" + (bad ? " bad" : "");
    clearTimeout(flash.t); flash.t = setTimeout(() => msgBox.className = "smsg", bad ? 6000 : 2500);
  }

  // ---- Kaydetme ----
  async function saveClient(patch) {
    try { await api("POST", "prefs/client", patch); Object.assign(S.prefs, patch); flash("Kaydedildi"); if (patch.opt) applyTheme(S.prefs.opt.theme); }
    catch (e) { flash(e.message, true); }
  }
  const setOpt = (k, v) => { S.prefs.opt[k] = v; saveClient({ opt: S.prefs.opt }); };
  function setPol(k, v) { S.pol[k] = v; S.polDirty = true; render(); }

  // ---- Yapı taşları ----
  function card(title, ...kids) { return h("section", { class: "scard" }, h("h3", {}, title), ...kids); }
  function check(label, checked, onchange, opts = {}) {
    const inp = h("input", { type: "checkbox" });
    inp.checked = !!checked;
    if (opts.soon) inp.disabled = true;
    else inp.addEventListener("change", () => onchange(inp.checked));
    return h("label", { class: "srow" + (opts.soon ? " dis" : "") }, inp, h("span", {}, label), opts.soon ? soonTag() : "", opts.extra || "");
  }
  function radios(name, value, items, onchange) {
    return h("div", { class: "sradios" }, ...items.map(it => {
      const inp = h("input", { type: "radio", name });
      inp.checked = value === it.v;
      if (it.soon) inp.disabled = true;
      else inp.addEventListener("change", () => onchange(it.v));
      return h("label", { class: "srow" + (it.soon ? " dis" : "") }, inp, h("span", {}, it.label), it.soon ? soonTag() : "");
    }));
  }
  function button(label, onclick, cls = "", soon = false) {
    const b = h("button", { type: "button", class: "small " + cls }, label);
    if (soon) { b.disabled = true; return h("span", { class: "srow dis" }, b, soonTag()); }
    b.addEventListener("click", onclick);
    return b;
  }
  function field(label, value, placeholder, onsave, opts = {}) {
    const inp = h("input", { placeholder: placeholder || "", class: opts.mono ? "mono" : "" });
    inp.value = value || "";
    const b = button("Kaydet", () => onsave(inp.value.trim(), inp));
    return h("div", { class: "sfield" }, h("label", {}, label), h("div", { class: "row" }, inp, b), opts.note ? h("p", { class: "muted small-text" }, opts.note) : "");
  }

  // ---- Bölümler ----
  const sections = {
    genel() {
      const P = S.prefs, o = P.opt;
      const svc = P.service;
      return [
        card("Hizmet",
          svc === "yok"
            ? h("div", {}, h("p", { class: "muted" }, "Gözetimsiz erişim servisi kurulu değil. Kurulursa bu bilgisayara kimse başında yokken de bağlanılabilir."),
                button("Gözetimsiz erişimi kur…", () => { hide(); $("#svcInstall").click(); }))
            : h("div", { class: "row" }, h("span", { class: "grow" }, "Gözetimsiz erişim servisi: ", h("b", {}, svc)),
                button(svc === "çalışıyor" ? "Durdur" : "Başlat", async () => {
                  try { await api("POST", "service/ctl", { action: svc === "çalışıyor" ? "stop" : "start" }); flash("Yönetici izni penceresini onaylayın"); setTimeout(load, 4000); }
                  catch (e) { flash(e.message, true); }
                }, svc === "çalışıyor" ? "danger" : ""))),
        card("Tema", radios("theme", o.theme || "", [{ v: "light", label: "Açık" }, { v: "dark", label: "Koyu" }, { v: "", label: "Sisteme Uy" }], v => setOpt("theme", v))),
        card("Dil", h("label", { class: "srow" }, (() => {
          const sel = h("select", { class: "fullsel", onchange: async (e) => {
            S.prefs.opt.lang = e.target.value;
            await saveClient({ opt: S.prefs.opt });
            // sayfayı yeni dilde yeniden aç (Ayarlar açık kalsın)
            const q = new URLSearchParams(location.search);
            const sys = (navigator.language || "tr").toLowerCase().startsWith("tr") ? "tr" : "en";
            q.set("dil", e.target.value || sys);
            location.href = location.pathname + "?" + q.toString() + "#ayarlar";
          } }, h("option", { value: "" }, "Windows diline uy"), h("option", { value: "tr" }, "Türkçe"), h("option", { value: "en" }, "English"));
          sel.value = o.lang || "";
          return sel;
        })())),
        card("Donanımsal Codec", check("Donanımsal codec aktif et", false, null, { soon: true })),
        card("Ses Giriş Aygıtı", h("label", { class: "srow dis" }, h("select", { class: "fullsel", disabled: "" }, h("option", {}, "Sistem Sesi")), soonTag())),
        card("Kaydediliyor",
          check("Gelen oturumları otomatik olarak kaydet", S.pol.record_incoming, v => setPolNow("record_incoming", v)),
          check("Giden oturumları otomatik olarak kaydet", o.record_outgoing, v => setOpt("record_outgoing", v)),
          h("table", { class: "kv" },
            h("tr", {}, h("td", {}, "Gelen:"), h("td", {}, h("a", { href: "#", class: "plink", onclick: (e) => { e.preventDefault(); api("POST", "prefs/open", { which: "in" }); } }, P.record_in_dir))),
            h("tr", {}, h("td", {}, "Giden:"), h("td", {}, h("a", { href: "#", class: "plink", onclick: (e) => { e.preventDefault(); api("POST", "prefs/open", { which: "out" }); } }, P.record_out_dir)),
              h("td", {}, button("Değiştir", () => {
                const v = prompt("Giden oturum kayıtlarının klasörü (boş bırakılırsa Videolar\\ProgNEXT):", o.record_dir || P.record_out_dir);
                if (v !== null) { setOpt("record_dir", v.trim()); setTimeout(load, 300); }
              }, "primary")))),
          h("label", { class: "srow" }, h("span", { class: "grow" }, "Kayıtları otomatik sil:"), (() => {
            const sel = h("select", { class: "fullsel", style: "width:auto", onchange: (e) => setOpt("record_keep_days", +e.target.value) },
              h("option", { value: "0" }, "Silme"), h("option", { value: "30" }, "30 gün sonra"), h("option", { value: "90" }, "90 gün sonra"),
              h("option", { value: "180" }, "180 gün sonra"), h("option", { value: "365" }, "1 yıl sonra"));
            sel.value = String(o.record_keep_days || 0);
            return sel;
          })()),
          h("p", { class: "muted small-text" }, "Kayıtlar AVI (MJPEG) videodur; Filmler ve TV, Windows Media Player veya VLC ile açılır. Uzak ekrandaki kırmızı düğmeyle de kayıt başlatılabilir."),
          h("p", { class: "notice small-text" }, "KVKK: Kayıtlarda ekranda görünen kişisel veriler (müşteri bilgileri, yazışmalar vb.) bulunabilir. Kaydı yalnızca gerekli olduğunda alın, karşı tarafı bilgilendirin ve kayıtları gereğinden uzun saklamayın. Kayıt sürerken karşı tarafın ekranında kırmızı \"Oturum kaydediliyor\" uyarısı görünür; karşı taraf kayda izin vermeyebilir.")),
        card("Diğer",
          check("Çoklu sekmeleri kapatmadan önce onayla", false, null, { soon: true }),
          check("Uyarlanabilir Bit Hızı (kare hızını bağlantı hızına göre ayarla)", P.fps === 0, v => { P.fps = v ? 0 : 15; saveClient({ fps: P.fps }); render(); }),
          check("Başlangıçta yazılım güncellemesini kontrol et", !o.no_update_check, v => setOpt("no_update_check", !v)),
          check("Otomatik güncelleme", o.auto_update, v => setOpt("auto_update", v)),
          check("DirectX kullanarak ekran görüntüsü al", !S.pol.no_dxgi, v => setPolNow("no_dxgi", !v)),
          check("TCP delik açmayı etkinleştir", false, null, { soon: true }),
          check("UDP delik açmayı etkinleştir", false, null, { soon: true }),
          check("IPv6 P2P bağlantısını etkinleştir", false, null, { soon: true }),
          check("WebRTC P2P bağlantısını etkinleştir", false, null, { soon: true }),
          check("Oturumlar arasında panoyu senkronize et", !o.no_clip_sync, v => setOpt("no_clip_sync", !v)),
          check("Giden oturumlar süresince ekranı açık tutun", o.keep_awake, v => setOpt("keep_awake", v)),
          check("Gelen bağlantıda onay iste (geçici parola modunda)", P.confirm, v => saveClient({ confirm: v })),
          check("Bağlantı bittiğinde not sorulsun", false, null, { soon: true })),
        card("Bu bilgisayar",
          field("Görünen ad (bağlandığınız tarafta görünür)", P.client_name, "", (v) => v ? saveClient({ client_name: v }) : flash("Ad boş olamaz", true)),
          P.install.running_installed
            ? h("div", { class: "sfield" }, h("label", {}, "Kurulum"), h("p", { class: "muted small-text" }, P.install.dir),
                button("ProgNEXT'i kaldır…", () => $("#uninstallBtn").click(), "danger"))
            : h("p", { class: "muted small-text" }, "ProgNEXT bu bilgisayara kurulu değil (ana ekrandaki şeritten kurabilirsiniz).")),
      ];
    },

    guvenlik() {
      const p = S.pol, svcMode = S.prefs.policy_service;
      const perm = (label, key) => check(label, !p[key], v => setPol(key, !v));
      const ipBox = h("textarea", { rows: 3, class: "mono", placeholder: "Her satıra bir IP veya ağ: 192.168.1.20  10.0.0.0/8" });
      ipBox.value = (p.ip_whitelist || []).join("\n");
      ipBox.addEventListener("input", () => { S.pol.ip_whitelist = ipBox.value.split(/\s+/).filter(Boolean); S.polDirty = true; saveBar(); });
      const idle = h("input", { type: "number", min: 1, max: 1440, class: "num" });
      idle.value = p.idle_minutes || 30;
      idle.addEventListener("change", () => { S.pol.idle_minutes = Math.max(1, Math.min(1440, +idle.value || 30)); S.polDirty = true; saveBar(); });
      return [
        h("p", { class: "snote" }, icon("info"), " Bu bölüm ",
          h("b", {}, "bu bilgisayara gelen"), " bağlantılar içindir.",
          svcMode ? " Gözetimsiz servis kurulu olduğundan kaydederken yönetici izni istenir." : ""),
        card("İzinler",
          h("label", { class: "srow dis" }, h("select", { class: "fullsel", disabled: "" }, h("option", {}, "Özel"))),
          perm("Klavye ve Fareye izin ver", "no_input"),
          check("Uzak yazıcıyı etkinleştir", false, null, { soon: true }),
          perm("Kopyalanan geçici veriye izin ver", "no_clipboard"),
          perm("Dosya Transferine izin ver", "no_files"),
          perm("Sesi Aktif Et", "no_audio"),
          check("Kamerayı etkinleştir", false, null, { soon: true }),
          perm("Terminali etkinleştir", "no_terminal"),
          check("TCP Tüneline izin ver", false, null, { soon: true }),
          perm("Uzaktan yeniden başlatmayı aktif et", "no_restart"),
          perm("Kayıt Oturumunu Aktif Et", "no_record"),
          perm("Kullanıcı girişini engellemeyi etkinleştir", "no_block"),
          perm("Gizlilik modunu etkinleştir", "no_privacy"),
          check("Uzaktan yapılandırma değişikliğini etkinleştir", false, null, { soon: true })),
        card("Parola",
          h("label", { class: "srow" }, (() => {
            const sel = h("select", { class: "fullsel", onchange: (e) => saveClient({ confirm: e.target.value === "confirm" }) },
              h("option", { value: "pass" }, "Parola aracılığıyla oturumları kabul edin"),
              h("option", { value: "confirm" }, "Parola ve tıklama (onay) ile oturumları kabul edin"));
            sel.value = S.prefs.confirm ? "confirm" : "pass";
            if (svcMode) sel.disabled = true; // gözetimsiz serviste onay penceresi yok
            return sel;
          })()),
          radios("passmode", p.pass_mode, [
            { v: "temp", label: "Tek seferlik parola kullanın" + (svcMode ? " (gözetimsiz serviste yok)" : ""), soon: svcMode },
            { v: "perm", label: "Kalıcı parola kullan" }, { v: "both", label: "İki parolayı da kullan" }], v => setPol("pass_mode", v)),
          h("div", { class: "srow indent" }, h("span", {}, "Tek seferlik parola uzunluğu:"),
            ...[6, 8, 10].map(n => { const r = h("input", { type: "radio", name: "tlen" }); r.checked = p.temp_len === n; r.addEventListener("change", () => setPol("temp_len", n)); return h("label", { class: "inline" }, r, String(n)); })),
          h("div", { class: "indent" }, check("Sayısal tek seferlik parola", p.temp_numeric, v => setPol("temp_numeric", v))),
          h("div", { class: "row" }, button(S.prefs.has_perm ? "Kalıcı parolayı değiştir" : "Kalıcı parola oluştur", () => { hide(); askPass("permpass", S.prefs.has_perm ? "Kalıcı parolayı değiştir" : "Kalıcı parola oluştur"); }, "primary"),
            S.prefs.has_perm ? h("span", { class: "muted small-text" }, "Kalıcı parola tanımlı") : h("span", { class: "muted small-text" }, "Kalıcı parola yok"))),
        card("2FA", ...twoFA()),
        card("Kimlik", h("div", { class: "row" }, h("span", { class: "grow" }, "Bu bilgisayarın ID'si: ", h("b", { class: "mono" }, S.prefs.id || "—")),
          button("ID Değiştir", changeID, "primary"))),
        card("Güvenlik",
          check("RDP oturum paylaşımını etkinleştir (gözetimsiz serviste Uzak Masaüstü oturumlarına bağlanılabilir)", p.allow_rdp, v => setPol("allow_rdp", v)),
          check("Yerel Ağ Keşfine İzin Verme", false, null, { soon: true }),
          check("Doğrudan IP Erişimini Etkinleştir (aynı ağdan P2P bağlantı, TCP 21118)", !p.no_direct, v => setPol("no_direct", !v)),
          check("IP Beyaz Listeyi Kullan", (p.ip_whitelist || []).length > 0, v => { S.pol.ip_whitelist = v ? (S.pol.ip_whitelist.length ? S.pol.ip_whitelist : []) : []; S.showIP = v; S.polDirty = true; render(); }),
          (S.showIP || (p.ip_whitelist || []).length) ? h("div", { class: "indent" }, ipBox) : "",
          check("İzinli ID listesini kullan", false, null, { soon: true }),
          check("Kullanıcı etkin olmadığında gelen oturumları otomatik olarak kapat", p.idle_minutes > 0,
            v => setPol("idle_minutes", v ? (+idle.value || 30) : 0), { extra: p.idle_minutes > 0 ? h("span", { class: "inline" }, idle, " dk") : "" }),
          check("Gelen oturumlar süresince ekranı açık tut", p.keep_awake, v => setPol("keep_awake", v)),
          check("Yalnızca ProgNEXT penceresi açıksa bağlantıya izin ver", false, null, { soon: true }),
          check("PIN ile kilidi açın", false, null, { soon: true }),
          h("div", { class: "row", style: "margin-top:10px" }, button("Bilinen cihaz anahtarlarını temizle", () => $("#forgetBtn").click(), "ghost"))),
      ];
    },

    ag() {
      const P = S.prefs;
      return [card("Ağ",
        h("div", { class: "sitem" }, icon("server", "lg"), h("b", {}, "ID/Relay Sunucusu")),
        field("Sunucu adresi", P.server, "uzak.firma.com:8443", (v) => saveServer(v, pinInp.value), { mono: true }),
        h("div", { class: "sfield" }, h("label", {}, "Sunucu sertifika parmak izi (kendi imzalı sertifikada)"), pinInp = Object.assign(h("input", { class: "mono", placeholder: "AB:CD:…" }), { value: (P.pin || "").match(/.{1,2}/g)?.join(":") || "" })),
        h("div", { class: "sitem" }, icon("globe", "lg"), h("b", {}, "Socks5/Http(s) Proxy")),
        field("Vekil sunucu", P.proxy, "socks5://10.0.0.1:1080  veya  http://vekil:3128", (v) => saveClient({ proxy: v }).then(() => load()),
          { mono: true, note: "Boş bırakılırsa doğrudan bağlanılır. Kullanıcı adı/parola gerekiyorsa: socks5://kullanici:parola@host:port" }),
        h("div", { class: "sitem" }, icon("link", "lg"), h("b", { class: "grow" }, "WebSocket'i kullan"),
          h("label", { class: "switch on dis", "data-tip": "ProgNEXT her zaman WebSocket + TLS kullanır (tek port, güvenlik duvarı dostu)" }, h("span", {}))),
        h("div", { class: "sitem" }, icon("zap", "lg"), h("b", {}, "Doğrudan bağlantı (P2P)")),
        check("Mümkünse doğrudan bağlan (aynı ağdaki bilgisayarlara röle yerine)", !P.opt.no_p2p, v => { P.opt.no_p2p = !v; saveClient({ opt: P.opt }); }),
        h("p", { class: "muted small-text" }, "Karşı taraf aynı yerel ağdaysa (veya VPN / port yönlendirmesiyle erişilebiliyorsa) görüntü sunucu üzerinden değil doğrudan gider; daha hızlıdır ve sunucuya yük bindirmez. Bağlantı yine uçtan uca şifrelidir, parola ve sunucu kayıtları aynen geçerlidir. Doğrudan bağlanılamazsa kendiliğinden röle kullanılır.")),
      ];
    },

    goruntule() {
      const o = S.prefs.opt, P = S.prefs;
      const qv = o.quality || 65;
      const qPreset = [85, 65, 40].includes(qv) ? qv : "custom";
      const slider = h("input", { type: "range", min: 10, max: 95, step: 5, value: qv });
      const sval = h("span", { class: "mono" }, String(qv));
      slider.addEventListener("input", () => sval.textContent = slider.value);
      slider.addEventListener("change", () => setOpt("quality", +slider.value));
      return [
        card("Varsayılan Görünüm Stili", radios("vstyle", o.view_style === "actual" ? "actual" : "", [
          { v: "actual", label: "Orijinal ölçekte" }, { v: "", label: "Uyarlanabilir ölçekte" }], v => setOpt("view_style", v))),
        card("Varsayılan Kaydırma Stili", radios("sstyle", o.scroll_style || "", [
          { v: "", label: "Otomatik Kaydır" }, { v: "bars", label: "Kaydırma çubuğu" }, { v: "edge", label: "Kaydırma kenarı" }], v => setOpt("scroll_style", v))),
        card("Varsayılan Görüntü Kalitesi", radios("quality", qPreset, [
          { v: 85, label: "İyi görüntü kalitesi" }, { v: 65, label: "Dengelenmiş" }, { v: 40, label: "Tepki süresini optimize et" }, { v: "custom", label: "Özel" }],
          v => { if (v === "custom") { setOpt("quality", 50); render(); } else setOpt("quality", v); }),
          qPreset === "custom" ? h("div", { class: "srow indent" }, h("span", {}, "Kalite"), slider, sval) : ""),
        card("Varsayılan Kare Hızı (FPS)", h("select", { class: "fullsel", onchange: (e) => { P.fps = +e.target.value; saveClient({ fps: P.fps }); } },
          ...[[0, "Otomatik — bağlantı hızına göre (önerilen)"], [5, "5 kare/sn"], [10, "10 kare/sn"], [15, "15 kare/sn"], [20, "20 kare/sn"], [30, "30 kare/sn"]]
            .map(([v, t]) => { const op = h("option", { value: v }, t); if (P.fps === v) op.selected = true; return op; }))),
        card("Varsayılan Kodlayıcı", radios("codec", o.codec || "", [
          { v: "", label: "Otomatik" }, { v: "h264", label: "H264" }, { v: "jpeg", label: "JPEG" },
          { v: "vp8", label: "VP8", soon: true }, { v: "vp9", label: "VP9", soon: true }, { v: "av1", label: "AV1", soon: true }, { v: "h265", label: "H265", soon: true }],
          v => setOpt("codec", v)),
          h("p", { class: "muted small-text" }, "Otomatik ve H264: karşı taraf ve bu bilgisayar destekliyorsa H.264 video kullanılır (çok daha az bant genişliği); desteklenmiyorsa veya oturum kaydedilirken JPEG kullanılır.")),
        card("Gizlilik modu", radios("priv", "", [{ v: "1", label: "Mod 1", soon: true }, { v: "2", label: "Mod 2", soon: true }], () => {})),
        card("Diğer Varsayılan Seçenekler",
          check("Görünüm Modu (yalnızca izle, kontrol etme)", o.view_only, v => setOpt("view_only", v)),
          check("Monitörleri araç çubuğunda göster", false, null, { soon: true }),
          check("Araç çubuğunu daralt", false, null, { soon: true }),
          check("Uzaktaki fare imlecini göster", !o.hide_cursor, v => setOpt("hide_cursor", !v)),
          check("Uzak imleci takip et", false, null, { soon: true }),
          check("Uzak pencere odağını takip et", false, null, { soon: true }),
          check("Yakınlaştırma imleci", false, null, { soon: true }),
          check("Kalite monitörünü göster", o.show_stats, v => setOpt("show_stats", v)),
          check("Sustur", false, null, { soon: true }),
          check("Dosya kopyalamaya ve yapıştırmaya izin ver", !o.no_clip_files, v => setOpt("no_clip_files", !v)),
          check("Hafızadaki kopyalanmışları engelle", false, null, { soon: true }),
          check("Bağlantıdan sonra kilitle", o.lock_after, v => setOpt("lock_after", v)),
          check("Gizlilik modu", false, null, { soon: true }),
          check("Gerçek renk (4:4:4)", false, null, { soon: true }),
          check("Ters fare tekerleği", o.reverse_wheel, v => setOpt("reverse_wheel", v)),
          check("Sol-sağ fare tuşlarını değiştir", o.swap_buttons, v => setOpt("swap_buttons", v)),
          check("Ekranları ayrı pencereler olarak göster", false, null, { soon: true }),
          check("Uzak oturum için tüm ekranlarımı kullan", false, null, { soon: true }),
          check("Bağlantı kesildiğinde terminal oturumlarını açık tut", false, null, { soon: true }),
          check("Terminal uygulamalarının panoya kopyalamasına izin ver", false, null, { soon: true })),
      ];
    },

    hesap() {
      const P = S.prefs;
      if (P.logged_in) {
        return [card("Hesap", h("div", { class: "row" }, icon("user", "lg"), h("span", { class: "grow" }, "Giriş yapıldı: ", h("b", {}, P.username)),
          button("Çıkış", async () => { await api("POST", "logout"); await load(); refresh(); }, "ghost")),
          h("p", { class: "muted small-text" }, "Sunucudaki cihazlar ana ekrandaki Adres defteri sekmesinde listelenir."))];
      }
      const u = h("input", { placeholder: "Kullanıcı adı", autocomplete: "username" }), pw = h("input", { type: "password", placeholder: "Parola", autocomplete: "current-password" });
      const m = h("span", { class: "err" });
      return [card("Hesap", h("p", { class: "muted" }, "Sunucu yönetim panelinde tanımlı bir kullanıcıyla giriş yapın; sunucudaki cihazlar Adres defterinde görünür."),
        h("div", { class: "row" }, u, pw),
        h("div", { class: "row", style: "margin-top:8px" }, button("Giriş yap", async () => {
          m.textContent = "";
          try { await api("POST", "login", { username: u.value, password: pw.value }); await load(); refresh(); loadBook(); }
          catch (e) { m.textContent = e.message; }
        }, "primary"), m))];
    },

    yazici() {
      return [card("Yazıcı", h("p", { class: "muted" }, "Uzak bilgisayardan bu bilgisayarın yazıcısına yazdırma."), check("Uzak yazıcıyı etkinleştir", false, null, { soon: true }))];
    },

    hakkinda() {
      const P = S.prefs;
      return [card("Hakkında",
        h("div", { class: "row about" }, h("img", { src: "logo.svg", width: 56, height: 56 }),
          h("div", { class: "grow" }, h("div", { class: "brand" }, h("span", {}, "Prog", h("span", { class: "next" }, "NEXT"))), h("div", { class: "muted" }, "Sürüm " + P.version)),
          h("img", { src: "progress-logo.png", alt: "Progress", class: "about-corp" })),
        h("table", { class: "kv" },
          h("tr", {}, h("td", {}, "Bu bilgisayarın ID'si"), h("td", { class: "mono" }, P.id || "—")),
          h("tr", {}, h("td", {}, "Sunucu"), h("td", { class: "mono" }, P.server || "—")),
          h("tr", {}, h("td", {}, "Gözetimsiz servis"), h("td", {}, P.service))),
        h("p", { class: "muted small-text" }, "Kendi sunucunuzda çalışan, uçtan uca şifreli uzak masaüstü."),
        h("div", { class: "row" }, button("Güncellemeleri denetle", () => { $("#updCheck").click(); flash("Denetleniyor…"); }),
          button("Lisans sözleşmesi", () => window.showLicense(false), "ghost"),
          button("Kişisel veriler (KVKK)", () => window.showPrivacy(), "ghost")),
        h("p", { class: "muted small-text about-copy" }, "Geliştiren", ": PROGRESS YAZILIM A.Ş. · İzmir · ", h("a", { href: "mailto:info@progress.tr", class: "plink" }, "info@progress.tr"), h("br"),
          "© 2026 PROGRESS YAZILIM A.Ş. ", "Tüm hakları saklıdır."))];
    },
  };

  let pinInp;

  // Gelen oturum kaydı gibi Genel'deki politika seçenekleri hemen kaydedilir
  function setPolNow(k, v) { S.pol[k] = v; savePolicy(); }

  async function changeID() {
    const v = prompt("Yeni ID (6-16 karakter; harf, rakam, _ ve -):", S.prefs.id || "");
    if (v === null || !v.trim() || v.trim() === S.prefs.id) return;
    try {
      const r = await api("POST", "prefs/changeid", { id: v.trim() });
      flash(r.elevated ? "Yönetici izni penceresini onaylayın; ID servise uygulanacak." : "ID değiştirildi: " + r.id);
      setTimeout(() => { load(); refresh(); }, r.elevated ? 5000 : 500);
    } catch (e) { flash(e.message, true); }
  }

  // İki faktörlü doğrulama kurulumu: QR → uygulamadaki kodu doğrula → aç
  function twoFA() {
    const on = S.pol.two_fa;
    if (on && !S.setup2fa) {
      return [h("div", { class: "row" }, h("span", { class: "grow" }, icon("shield-check"), " İki faktörlü doğrulama ", h("b", {}, "açık"),
        h("span", { class: "muted small-text" }, " — bağlanan kişi parolaya ek olarak doğrulama uygulamasındaki kodu girer.")),
        button("Kapat", async () => {
          if (!confirm("İki faktörlü doğrulama kapatılsın mı?")) return;
          try { const r = await api("POST", "prefs/2fa/set", { enable: false }); flash(r.elevated ? "Yönetici izni penceresini onaylayın." : "2FA kapatıldı"); setTimeout(load, r.elevated ? 5000 : 300); }
          catch (e) { flash(e.message, true); }
        }, "ghost"))];
    }
    if (!S.setup2fa) {
      return [check("İki faktörlü kimlik doğrulamayı etkinleştir", false, async () => {
        try { S.setup2fa = await api("POST", "prefs/2fa/new"); render(); } catch (e) { flash(e.message, true); }
      })];
    }
    const code = h("input", { inputmode: "numeric", maxlength: 7, placeholder: "123456", class: "mono code6" });
    return [h("div", { class: "twofa" },
      h("img", { src: S.setup2fa.qr, width: 180, height: 180, alt: "QR kodu" }),
      h("div", {},
        h("p", {}, "1. Telefonunuzdaki doğrulama uygulamasıyla (Google / Microsoft Authenticator vb.) QR kodunu okutun."),
        h("p", { class: "muted small-text" }, "QR okutulamıyorsa anahtarı elle girin:"),
        h("code", { class: "mono fp-small" }, S.setup2fa.secret.match(/.{1,4}/g).join(" ")),
        h("p", {}, "2. Uygulamanın gösterdiği 6 haneli kodu girin:"),
        h("div", { class: "row" }, code, button("Doğrula ve aç", async () => {
          try {
            const r = await api("POST", "prefs/2fa/set", { enable: true, code: code.value.replace(/\s/g, "") });
            S.setup2fa = null;
            flash(r.elevated ? "Yönetici izni penceresini onaylayın; 2FA servise uygulanacak." : "İki faktörlü doğrulama açıldı");
            setTimeout(load, r.elevated ? 5000 : 300);
          } catch (e) { flash(e.message, true); }
        }, "primary"), button("Vazgeç", () => { S.setup2fa = null; render(); }, "ghost"))))];
  }
  async function saveServer(server, pin) {
    try {
      const r = await api("POST", "settings", { server, pin });
      if (r.untrusted) {
        if (confirm("Sunucu sertifikası tanınmıyor.\n\nParmak izi:\n" + r.untrusted.match(/.{1,2}/g).join(":") +
          "\n\nBu, sunucu yönetim panelinde (Ayarlar) görünen parmak iziyle aynı mı? Aynıysa Tamam'a basın.")) {
          await api("POST", "trust", { fingerprint: r.untrusted }); flash("Sunucu kaydedildi");
        } else flash("Sertifika onaylanmadı; bağlantı kurulamaz.", true);
      } else if (r.warning) flash(r.warning, true);
      else flash("Sunucu kaydedildi");
      await load(); refresh();
    } catch (e) { flash(e.message, true); }
  }

  function saveBar() {
    const bar = document.getElementById("polbar");
    bar.classList.toggle("hidden", !(S.sec === "guvenlik" && S.polDirty));
  }
  async function savePolicy() {
    try {
      const r = await api("POST", "prefs/policy", S.pol);
      S.polDirty = false; saveBar();
      flash(r.elevated ? "Yönetici izni penceresini onaylayın; ayarlar servise uygulanacak." : "Güvenlik ayarları kaydedildi");
      setTimeout(load, r.elevated ? 5000 : 300);
      refresh();
    } catch (e) { flash(e.message, true); }
  }

  function render() {
    page.querySelectorAll(".snav button[data-sec]").forEach(b => b.classList.toggle("active", b.dataset.sec === S.sec));
    if (!S.prefs) return;
    const top = content.scrollTop;
    content.replaceChildren(...sections[S.sec]());
    content.scrollTop = top;
    saveBar();
  }

  async function load() {
    try {
      S.prefs = await api("GET", "prefs");
      if (!S.polDirty) S.pol = Object.assign({ ip_whitelist: [] }, S.prefs.policy);
      if (!S.pol.ip_whitelist) S.pol.ip_whitelist = [];
      render();
    } catch (e) { flash(e.message, true); }
  }

  function show(sec) { if (sec) S.sec = sec; page.classList.remove("hidden"); load(); }
  function hide() {
    if (S.polDirty && !confirm("Güvenlik ayarlarındaki değişiklikler kaydedilmedi. Çıkılsın mı?")) return;
    S.polDirty = false; page.classList.add("hidden"); refresh();
  }
  window.openSettingsPage = show;
  if (location.hash === "#ayarlar") setTimeout(() => show("genel"), 0);
  page.querySelectorAll(".snav button[data-sec]").forEach(b => b.addEventListener("click", () => {
    S.sec = b.dataset.sec; content.scrollTop = 0; render();
  }));
  document.getElementById("settingsBack").addEventListener("click", hide);
  document.getElementById("polSave").addEventListener("click", savePolicy);
  document.getElementById("polUndo").addEventListener("click", () => { S.polDirty = false; S.pol = null; load(); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !page.classList.contains("hidden") && !document.querySelector("dialog[open]")) hide(); });
})();
