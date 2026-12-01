"use strict";
// ProgNEXT çoklu dil desteği (Türkçe / İngilizce).
// Kaynak dil Türkçedir: sayfalar Türkçe yazılır, dil "en" ise bu betik görünen metinleri,
// data-tip / data-tipsub / placeholder / title değerlerini ve alert/confirm/prompt iletilerini
// sözlükten çevirir. Sonradan eklenen öğeler de (MutationObserver) kendiliğinden çevrilir.
// Dil: ?dil=tr|en (uygulama verir), yoksa tarayıcı dili.
(function () {
  const q = new URLSearchParams(location.search).get("dil");
  let saved = null;
  try { saved = localStorage.getItem("pn_lang"); } catch {}
  const LANG = q === "en" || q === "tr" ? q : saved === "en" || saved === "tr" ? saved : (navigator.language || "tr").toLowerCase().startsWith("tr") ? "tr" : "en";
  // Dil değiştir (yönetim paneli: tarayıcıda hatırlanır)
  window.setLang = (l) => { try { localStorage.setItem("pn_lang", l); } catch {} const u = new URL(location.href); u.searchParams.delete("dil"); location.href = u.toString(); };
  window.LANG = LANG;
  document.documentElement.lang = LANG;

  const EN = {
    // ---- Genel ----
    "Ayarlar": "Settings", "Kaydet": "Save", "Vazgeç": "Cancel", "İptal": "Cancel", "Kapat": "Close", "Sil": "Delete",
    "Değiştir": "Change", "Kaldır": "Remove", "Yenile": "Refresh", "Gönder": "Send", "İndir": "Download", "Başlat": "Start",
    "Durdur": "Stop", "Evet": "Yes", "Hayır": "No", "Tamam": "OK", "Ekle": "Add", "Düzenle": "Edit", "Ara": "Search",
    "Kaydedildi": "Saved", "Yakında": "Soon", "açık": "on", "kapalı": "off", "yok": "none", "Sürüm": "Version",
    "Bilinmeyen": "Unknown", "Diğer": "Other", "Özel": "Custom", "Otomatik": "Automatic", "Kalite": "Quality",
    "Güncel": "Up to date", "Hakkında": "About", "Dil": "Language", "Tema": "Theme", "Açık": "Light", "Koyu": "Dark",
    "Sisteme Uy": "Follow system", "sa": "h", "dk": "min", "sn": "s", "ve": "and", "Hata": "Error",
    "Lisans sözleşmesi": "License agreement", "Lisans Sözleşmesi": "License Agreement",
    // ---- Ana ekran ----
    "ID'yi kopyala": "Copy ID", "Parolayı kopyala": "Copy password", "Yeni parola üret": "Generate new password",
    "Yeni sürüm": "New version", "(şu an": "(current", "Güncelle": "Update", "Güncellemeleri denetle": "Check for updates",
    "ProgNEXT bu bilgisayara kurulu değil": "ProgNEXT is not installed on this computer",
    "Kurarsanız Başlat menüsünden açılır, yeni sürümler tek tıkla gelir. Yönetici izni gerekmez.": "Once installed it opens from the Start menu and updates install with one click. No administrator rights needed.",
    "Masaüstü kısayolu": "Desktop shortcut", "Bu bilgisayara kur": "Install on this computer", "Şimdi değil": "Not now",
    "Sunucu sertifikası doğrulanamadı.": "The server certificate could not be verified.", "Parmak izi": "Fingerprint", "Parmak izi:": "Fingerprint:",
    "yönetim panelindekiyle aynıysa güvenin.": "trust it if it matches the one in the admin panel.", "Bu sunucuya güven": "Trust this server",
    "Bu bilgisayar": "This computer", "Geçici parola": "One-time password",
    "Gözetimsiz erişim açık; kalıcı parola ile bağlanılır.": "Unattended access is on; connect with the permanent password.",
    "Başlatılıyor…": "Starting…", "Gözetimsiz erişim": "Unattended access",
    "Kimse başında değilken de, oturum açma ve UAC ekranları dahil bağlanılabilir.": "Connect even when nobody is at the computer, including sign-in and UAC screens.",
    "Parolayı değiştir…": "Change password…", "Bağlı olanlar": "Connected now", "Uzak bilgisayara bağlan": "Connect to a remote computer",
    "Uzak ID": "Remote ID", "Parola": "Password", "Bağlan": "Connect", "Son bağlantılar": "Recent sessions", "Adres defteri": "Address book",
    "Gelen bağlantılar": "Incoming sessions", "Sık kullanılanlar": "Favorites",
    "Güvenlik": "Security", "Ağ": "Network", "Görüntüle": "Display", "Yazıcı": "Printer", "Genel": "General", "Hesap": "Account",
    "Ana ekrana dön": "Back to home", "Güvenlik ayarlarında kaydedilmemiş değişiklik var.": "There are unsaved changes in security settings.",
    "Gözetimsiz erişimi kur": "Set up unattended access",
    "Kalıcı parola en az 8 karakter olmalı. Windows yönetici izni isteyecektir.": "The permanent password must be at least 8 characters. Windows will ask for administrator permission.",
    "Kalıcı parola": "Permanent password", "Gelen bağlantı isteği": "Incoming connection request",
    "bu bilgisayarı görmek ve kontrol etmek istiyor.": "wants to view and control this computer.",
    "Kabul et": "Accept", "Reddet": "Decline",
    "az önce": "just now", "dk önce": "min ago", "sa önce": "h ago", "gün önce": "days ago",
    "gözetimsiz": "unattended", "geçici": "one-time", "Hazır — sunucuya bağlı": "Ready — connected to server",
    "Sunucuya bağlanılıyor…": "Connecting to server…", "Sunucu adresi ayarlanmadı — Ayarlar'dan girin": "Server address not set — enter it in Settings",
    "· kalıcı parola yok!": "· no permanent password!", "Yeniden kur…": "Reinstall…", "çalışıyor": "running", "kurulu değil": "not installed", "durdu": "stopped",
    "Servis çalışıyor. Bu bilgisayara kalıcı parola ile her zaman bağlanılabilir.": "The service is running. This computer can always be reached with the permanent password.",
    "Servis kurulu ama çalışmıyor.": "The service is installed but not running.",
    "Kurulursa bu bilgisayara kimse başında yokken de, oturum açma ve UAC ekranları dahil bağlanılabilir.": "Once installed, this computer can be reached even when nobody is at it, including sign-in and UAC screens.",
    "(servis sürümü": "(service version", "Bu bilgisayarda kurulu bir ProgNEXT var": "ProgNEXT is installed on this computer", "(sürüm": "(version",
    "Şu an kurulu olmayan bir kopyayı çalıştırıyorsunuz (sürüm": "You are running a copy that is not the installed one (version",
    "). Kurulu sürümü bununla değiştirebilirsiniz; ayarlar ve ID korunur.": "). You can replace the installed version with this one; settings and ID are kept.",
    "Kurulu sürümü bununla değiştir": "Replace installed version with this one", "Kuruldu, açılıyor…": "Installed, opening…",
    "ProgNEXT bu bilgisayardan kaldırılsın mı? Pencere kapanacak.": "Remove ProgNEXT from this computer? The window will close.",
    "Ayarlarınız da silinsin mi?\n\nTamam: sunucu adresi, son bağlantılar, bu bilgisayarın geçici ID'si ve günlükler silinir.\nİptal: ayarlar korunur, yeniden kurulumda aynen kullanılır.": "Delete your settings too?\n\nOK: the server address, recent sessions, this computer's ID and logs are deleted.\nCancel: settings are kept and reused if you reinstall.",
    "Gözetimsiz erişim servisi ayrıca kurulu; o çalışmaya devam eder (Gözetimsiz erişim → Kaldır ile kaldırılır).": "The unattended access service is installed separately and keeps running (remove it via Unattended access → Remove).",
    "Dikkat:": "Warning:", "Devam edilsin mi?": "Continue?", "ProgNEXT kaldırıldı. Bu pencere kapanıyor…": "ProgNEXT was removed. This window is closing…",
    "Güncelleniyor…": "Updating…", "İndiriliyor…": "Downloading…", "Yeniden başlatılıyor…": "Restarting…", "Denetleniyor…": "Checking…",
    "Yeni sürüm var": "New version available", "Denetlenemedi:": "Check failed:", "Denetlenemedi": "Check failed",
    "Bu derlemede güncelleme kapalı": "Updates are disabled in this build", "Henüz bağlantı yok.": "No sessions yet.",
    "Adres defteri için Ayarlar'dan sunucu hesabıyla giriş yapın.": "Sign in with a server account in Settings to see the address book.",
    "çevrimiçi": "online", "çevrimdışı": "offline", "Kayıt yok.": "No entries.",
    "Bağlandığınız cihazların kayıtlı kimlik anahtarları silinsin mi? Bir sonraki bağlantıda yeniden kaydedilir.": "Delete the saved identity keys of devices you connected to? They are saved again on the next connection.",
    "Temizlendi.": "Cleared.", "Önce Ayarlar'dan sunucu adresini girin.": "Enter the server address in Settings first.",
    "Kalıcı parolayı değiştir": "Change permanent password", "Gözetimsiz erişim servisi kaldırılsın mı?": "Remove the unattended access service?",
    "Tümü temizlensin mi?\n\nTamam: servisle birlikte kalıcı parola, cihaz kimliği (ID), günlükler ve": "Clean up everything?\n\nOK: together with the service, the permanent password, device identity (ID), logs and",
    "Program Files\\ProgNEXT de silinir. Yeniden kurulursa bu bilgisayar YENİ bir ID alır.": "Program Files\\ProgNEXT are deleted. If reinstalled, this computer gets a NEW ID.",
    "İptal: yalnızca servis kaldırılır, ayarlar ve ID korunur.": "Cancel: only the service is removed; settings and ID are kept.",
    "Parolalar aynı değil.": "Passwords do not match.",
    "Yönetici izni penceresini onaylayın; kalıcı parola servise uygulanacak.": "Approve the administrator prompt; the permanent password will be applied to the service.",
    "Bağlan…": "Connect…", "Yeniden bağlan": "Reconnect", "Bağlantıyı kes": "Disconnect", "Kes": "End",
    "Görüntüleme": "View", "Bağlantı bitti": "Session ended", "Süre": "Duration", "Bilgisayar": "Computer", "Tarih": "Date",
    "Geçmişi temizle": "Clear history", "Bağlantı geçmişi silinsin mi?": "Delete the connection history?",
    "Kart görünümü": "Card view", "Liste görünümü": "List view", "Ara…": "Search…", "ID veya ad ara": "Search ID or name",
    "Listeden kaldır": "Remove from list", "Dosya aktar": "Transfer files", "Bağlantı yok": "Not connected",
    // ---- Ayarlar ----
    "Hizmet": "Service",
    "Gözetimsiz erişim servisi kurulu değil. Kurulursa bu bilgisayara kimse başında yokken de bağlanılabilir.": "The unattended access service is not installed. Once installed, this computer can be reached even when nobody is at it.",
    "Gözetimsiz erişimi kur…": "Set up unattended access…", "Gözetimsiz erişim servisi:": "Unattended access service:",
    "Yönetici izni penceresini onaylayın": "Approve the administrator prompt", "Varsayılan (Türkçe)": "Default (Turkish)",
    "Windows diline uy": "Follow Windows language", "Türkçe": "Türkçe", "English": "English",
    "Donanımsal Codec": "Hardware codec", "Donanımsal codec aktif et": "Enable hardware codec", "Ses Giriş Aygıtı": "Audio input device",
    "Sistem Sesi": "System sound", "Kaydediliyor": "Recording", "Gelen oturumları otomatik olarak kaydet": "Automatically record incoming sessions",
    "Giden oturumları otomatik olarak kaydet": "Automatically record outgoing sessions", "Gelen:": "Incoming:", "Giden:": "Outgoing:",
    "Giden oturum kayıtlarının klasörü (boş bırakılırsa Videolar\\ProgNEXT):": "Folder for outgoing session recordings (empty = Videos\\ProgNEXT):",
    "Kayıtlar AVI (MJPEG) videodur; Filmler ve TV, Windows Media Player veya VLC ile açılır. Uzak ekrandaki kırmızı düğmeyle de kayıt başlatılabilir.": "Recordings are AVI (MJPEG) videos; they open in Movies & TV, Windows Media Player or VLC. You can also start recording with the REC button on the remote screen.",
    "Çoklu sekmeleri kapatmadan önce onayla": "Confirm before closing multiple tabs",
    "Uyarlanabilir Bit Hızı (kare hızını bağlantı hızına göre ayarla)": "Adaptive bitrate (adjust frame rate to connection speed)",
    "Başlangıçta yazılım güncellemesini kontrol et": "Check for software updates on startup", "Otomatik güncelleme": "Automatic update",
    "DirectX kullanarak ekran görüntüsü al": "Capture the screen using DirectX", "TCP delik açmayı etkinleştir": "Enable TCP hole punching",
    "UDP delik açmayı etkinleştir": "Enable UDP hole punching", "IPv6 P2P bağlantısını etkinleştir": "Enable IPv6 P2P connection",
    "WebRTC P2P bağlantısını etkinleştir": "Enable WebRTC P2P connection", "Oturumlar arasında panoyu senkronize et": "Sync clipboard between sessions",
    "Giden oturumlar süresince ekranı açık tutun": "Keep screen awake during outgoing sessions",
    "Gelen bağlantıda onay iste (geçici parola modunda)": "Ask for approval on incoming connections (one-time password mode)",
    "Bağlantı bittiğinde not sorulsun": "Ask for a note when a session ends", "Görünen ad (bağlandığınız tarafta görünür)": "Display name (shown on the computer you connect to)",
    "Ad boş olamaz": "Name cannot be empty", "ProgNEXT'i kaldır…": "Uninstall ProgNEXT…",
    "ProgNEXT bu bilgisayara kurulu değil (ana ekrandaki şeritten kurabilirsiniz).": "ProgNEXT is not installed on this computer (install it from the banner on the home screen).",
    "Her satıra bir IP veya ağ: 192.168.1.20  10.0.0.0/8": "One IP or network per line: 192.168.1.20  10.0.0.0/8",
    "Bu bölüm": "This section", "bu bilgisayara gelen": "incoming", "bağlantılar içindir.": "connections to this computer.",
    "Gözetimsiz servis kurulu olduğundan kaydederken yönetici izni istenir.": "Because the unattended service is installed, saving asks for administrator permission.",
    "İzinler": "Permissions", "Klavye ve Fareye izin ver": "Allow keyboard and mouse", "Uzak yazıcıyı etkinleştir": "Enable remote printer",
    "Kopyalanan geçici veriye izin ver": "Allow clipboard", "Dosya Transferine izin ver": "Allow file transfer", "Sesi Aktif Et": "Enable audio",
    "Kamerayı etkinleştir": "Enable camera", "Terminali etkinleştir": "Enable terminal", "TCP Tüneline izin ver": "Allow TCP tunneling",
    "Uzaktan yeniden başlatmayı aktif et": "Enable remote restart", "Kayıt Oturumunu Aktif Et": "Enable session recording",
    "Kullanıcı girişini engellemeyi etkinleştir": "Enable blocking user input", "Gizlilik modunu etkinleştir": "Enable privacy mode",
    "Uzaktan yapılandırma değişikliğini etkinleştir": "Enable remote configuration changes",
    "Parola aracılığıyla oturumları kabul edin": "Accept sessions via password", "Parola ve tıklama (onay) ile oturumları kabul edin": "Accept sessions via password and click (approval)",
    "Tek seferlik parola kullanın": "Use one-time password", "(gözetimsiz serviste yok)": "(not in unattended service)",
    "Kalıcı parola kullan": "Use permanent password", "İki parolayı da kullan": "Use both passwords",
    "Tek seferlik parola uzunluğu:": "One-time password length:", "Sayısal tek seferlik parola": "Numeric one-time password",
    "Kalıcı parola oluştur": "Set permanent password", "Kalıcı parola tanımlı": "Permanent password is set", "Kalıcı parola yok": "No permanent password",
    "Kimlik": "Identity", "Bu bilgisayarın ID'si:": "This computer's ID:", "ID Değiştir": "Change ID",
    "RDP oturum paylaşımını etkinleştir (gözetimsiz serviste Uzak Masaüstü oturumlarına bağlanılabilir)": "Enable RDP session sharing (the unattended service can connect to Remote Desktop sessions)",
    "Yerel Ağ Keşfine İzin Verme": "Deny LAN discovery", "Doğrudan IP Erişimini Etkinleştir": "Enable direct IP access",
    "IP Beyaz Listeyi Kullan": "Use IP whitelist", "İzinli ID listesini kullan": "Use allowed ID list",
    "Kullanıcı etkin olmadığında gelen oturumları otomatik olarak kapat": "Automatically close incoming sessions on user inactivity",
    "Gelen oturumlar süresince ekranı açık tut": "Keep screen awake during incoming sessions",
    "Yalnızca ProgNEXT penceresi açıksa bağlantıya izin ver": "Only allow connections while the ProgNEXT window is open",
    "PIN ile kilidi açın": "Unlock with PIN", "Bilinen cihaz anahtarlarını temizle": "Clear known device keys",
    "ID/Relay Sunucusu": "ID/Relay server", "Sunucu adresi": "Server address", "Sunucu sertifika parmak izi (kendi imzalı sertifikada)": "Server certificate fingerprint (for self-signed certificates)",
    "Vekil sunucu": "Proxy", "socks5://10.0.0.1:1080  veya  http://vekil:3128": "socks5://10.0.0.1:1080  or  http://proxy:3128",
    "Boş bırakılırsa doğrudan bağlanılır. Kullanıcı adı/parola gerekiyorsa: socks5://kullanici:parola@host:port": "Leave empty to connect directly. With username/password: socks5://user:password@host:port",
    "WebSocket'i kullan": "Use WebSocket", "ProgNEXT her zaman WebSocket + TLS kullanır (tek port, güvenlik duvarı dostu)": "ProgNEXT always uses WebSocket + TLS (single port, firewall friendly)",
    "Varsayılan Görünüm Stili": "Default view style", "Orijinal ölçekte": "Original scale", "Uyarlanabilir ölçekte": "Adaptive scale",
    "Varsayılan Kaydırma Stili": "Default scroll style", "Otomatik Kaydır": "Auto scroll", "Kaydırma çubuğu": "Scroll bar", "Kaydırma kenarı": "Scroll edge",
    "Varsayılan Görüntü Kalitesi": "Default image quality", "İyi görüntü kalitesi": "Good image quality", "Dengelenmiş": "Balanced",
    "Tepki süresini optimize et": "Optimize reaction time", "Varsayılan Kare Hızı (FPS)": "Default frame rate (FPS)",
    "Otomatik — bağlantı hızına göre (önerilen)": "Automatic — by connection speed (recommended)", "Varsayılan Kodlayıcı": "Default codec",
    "Gizlilik modu": "Privacy mode", "Diğer Varsayılan Seçenekler": "Other default options", "Görünüm Modu (yalnızca izle, kontrol etme)": "View mode (watch only, no control)",
    "Monitörleri araç çubuğunda göster": "Show monitors on toolbar", "Araç çubuğunu daralt": "Collapse toolbar", "Uzaktaki fare imlecini göster": "Show remote cursor",
    "Uzak imleci takip et": "Follow remote cursor", "Uzak pencere odağını takip et": "Follow remote window focus", "Yakınlaştırma imleci": "Zoom cursor",
    "Kalite monitörünü göster": "Show quality monitor", "Dosya kopyalamaya ve yapıştırmaya izin ver": "Allow file copy and paste",
    "Hafızadaki kopyalanmışları engelle": "Disable clipboard history", "Bağlantıdan sonra kilitle": "Lock after session end", "Gerçek renk (4:4:4)": "True color (4:4:4)",
    "Ters fare tekerleği": "Reverse mouse wheel", "Sol-sağ fare tuşlarını değiştir": "Swap left/right mouse buttons",
    "Ekranları ayrı pencereler olarak göster": "Show displays as separate windows", "Uzak oturum için tüm ekranlarımı kullan": "Use all my displays for the remote session",
    "Bağlantı kesildiğinde terminal oturumlarını açık tut": "Keep terminal sessions open on disconnect", "Terminal uygulamalarının panoya kopyalamasına izin ver": "Allow terminal apps to copy to clipboard",
    "Giriş yapıldı:": "Signed in:", "Çıkış": "Sign out", "Sunucudaki cihazlar ana ekrandaki Adres defteri sekmesinde listelenir.": "Devices on the server are listed in the Address book tab on the home screen.",
    "Kullanıcı adı": "Username", "Sunucu yönetim panelinde tanımlı bir kullanıcıyla giriş yapın; sunucudaki cihazlar Adres defterinde görünür.": "Sign in with a user defined in the server admin panel; the server's devices appear in the Address book.",
    "Giriş yap": "Sign in", "Uzak bilgisayardan bu bilgisayarın yazıcısına yazdırma.": "Printing from the remote computer to this computer's printer.",
    "Bu bilgisayarın ID'si": "This computer's ID", "Sunucu": "Server", "Gözetimsiz servis": "Unattended service",
    "Kendi sunucunuzda çalışan, uçtan uca şifreli uzak masaüstü.": "End-to-end encrypted remote desktop running on your own server.",
    "Yeni ID (6-16 karakter; harf, rakam, _ ve -):": "New ID (6-16 characters; letters, digits, _ and -):",
    "Yönetici izni penceresini onaylayın; ID servise uygulanacak.": "Approve the administrator prompt; the ID will be applied to the service.",
    "ID değiştirildi:": "ID changed:", "İki faktörlü doğrulama": "Two-factor authentication",
    "— bağlanan kişi parolaya ek olarak doğrulama uygulamasındaki kodu girer.": "— the connecting person enters the authenticator code in addition to the password.",
    "İki faktörlü doğrulama kapatılsın mı?": "Turn off two-factor authentication?", "Yönetici izni penceresini onaylayın.": "Approve the administrator prompt.",
    "2FA kapatıldı": "2FA turned off", "İki faktörlü kimlik doğrulamayı etkinleştir": "Enable two-factor authentication",
    "1. Telefonunuzdaki doğrulama uygulamasıyla (Google / Microsoft Authenticator vb.) QR kodunu okutun.": "1. Scan the QR code with the authenticator app on your phone (Google / Microsoft Authenticator etc.).",
    "QR okutulamıyorsa anahtarı elle girin:": "If you cannot scan the QR, enter the key manually:", "2. Uygulamanın gösterdiği 6 haneli kodu girin:": "2. Enter the 6-digit code shown by the app:",
    "Doğrula ve aç": "Verify and enable", "Yönetici izni penceresini onaylayın; 2FA servise uygulanacak.": "Approve the administrator prompt; 2FA will be applied to the service.",
    "İki faktörlü doğrulama açıldı": "Two-factor authentication enabled",
    "Sunucu sertifikası tanınmıyor.\n\nParmak izi:\n": "The server certificate is not recognized.\n\nFingerprint:\n",
    "\n\nBu, sunucu yönetim panelinde (Ayarlar) görünen parmak iziyle aynı mı? Aynıysa Tamam'a basın.": "\n\nDoes it match the fingerprint shown in the server admin panel (Settings)? If so, press OK.",
    "Sunucu kaydedildi": "Server saved", "Sertifika onaylanmadı; bağlantı kurulamaz.": "Certificate not approved; cannot connect.",
    "Yönetici izni penceresini onaylayın; ayarlar servise uygulanacak.": "Approve the administrator prompt; settings will be applied to the service.",
    "Güvenlik ayarları kaydedildi": "Security settings saved", "Güvenlik ayarlarındaki değişiklikler kaydedilmedi. Çıkılsın mı?": "Security setting changes were not saved. Leave anyway?",
    "Telif hakkı": "Copyright", "Tüm hakları saklıdır.": "All rights reserved.", "Geliştiren": "Developed by",
    // ---- Uzak ekran ----
    "Araç çubuğu sabit": "Toolbar pinned", "Tıklayın: fare uzaklaşınca kendiliğinden gizlensin": "Click: hide automatically when the mouse leaves",
    "Araç çubuğu kendiliğinden gizlenir": "Toolbar hides automatically", "Fareyi üstteki tutamağa getirince açılır. Tıklayın: sabitle": "Opens when the mouse reaches the handle at the top. Click: pin",
    "Eylemler": "Actions", "Ctrl+Alt+Del, pano, girişi engelleme, gizlilik modu, Windows oturumu, yeniden başlatma": "Ctrl+Alt+Del, clipboard, input blocking, privacy mode, Windows session, restart",
    "Görüntü": "Display", "Ekran, görüntü kalitesi ve ölçek": "Monitor, image quality and scale", "Klavye": "Keyboard",
    "Ctrl+Alt+Del, Windows tuşu, Alt+Tab gibi tuş birleşimleri gönderir": "Sends key combinations such as Ctrl+Alt+Del, Windows key, Alt+Tab",
    "Dosyalar": "Files", "İki bilgisayar arasında dosya gönder / indir": "Send / download files between the two computers", "Terminal": "Terminal",
    "Uzak bilgisayarda PowerShell veya Komut İstemi çalıştırır": "Runs PowerShell or Command Prompt on the remote computer",
    "Ses açık": "Sound on", "Ses kapalı": "Sound off", "Uzak bilgisayarda çalan ses buradan duyulur. Tıklayın: sessize al": "Sound playing on the remote computer is heard here. Click: mute",
    "Uzak bilgisayarda çalan ses buradan duyulur. Tıklayın:": "Sound playing on the remote computer is heard here. Click:", "sesi aç": "unmute", "sessize al": "mute",
    "Karşı taraf sesi kapattı": "The other side turned off sound", "Uzaktaki kişi bilgisayarının sesini paylaşmayı durdurdu": "The remote person stopped sharing their computer's sound",
    "Oturumu kaydet": "Record session", "Kaydediliyor ": "Recording ", "Uzak ekranı video (AVI) olarak kaydeder. Tıklayın: başlat": "Records the remote screen as video (AVI). Click: start",
    "Uzak ekranı video (AVI) olarak kaydeder. Tıklayın:": "Records the remote screen as video (AVI). Click:", "başlat": "start", "durdur": "stop", "KAYIT": "REC",
    "Uzak oturumu sonlandırır": "Ends the remote session", "Taşı": "Move", "Sürükleyerek araç çubuğunu sağa / sola taşıyın": "Drag to move the toolbar left / right",
    "Güvenli masaüstü": "Secure desktop", "Uzak bilgisayarda oturum açma, kilit veya UAC ekranı açık": "A sign-in, lock or UAC screen is open on the remote computer",
    "Tam ekran": "Full screen", "Tam ekrandan çık": "Exit full screen", "Pencereyi çerçevesiz tam ekran yapar": "Makes the window borderless full screen",
    "Araç çubuğunu gizle": "Hide toolbar", "Araç çubuğunu göster": "Show toolbar",
    "Komut yazıp Enter'a basın (↑/↓ geçmiş)": "Type a command and press Enter (↑/↓ history)", "Üst klasör": "Parent folder",
    "Seçilenleri uzağa gönder": "Send selected to remote", "Seçilenleri buraya indir": "Download selected here", "Bağlanıyor…": "Connecting…",
    "Düşük": "Low", "Dengeli": "Balanced", "Yüksek": "High", "Sığdır": "Fit", "Gerçek boyut": "Actual size",
    "İki faktörlü doğrulama kodu": "Two-factor authentication code", "Doğrula": "Verify", "Pencereyi kapat": "Close window",
    "Komut İstemi": "Command Prompt", "Yeni oturum": "New session", "Dosya aktarımı": "File transfer", "Yeni klasör": "New folder",
    "Uzak bilgisayar": "Remote computer", "Bağlantı kapandı": "Connection closed",
    "Karşı tarafta iki faktörlü doğrulama açık. Doğrulama uygulamasındaki 6 haneli kodu girin.": "Two-factor authentication is on at the other side. Enter the 6-digit code from the authenticator app.",
    "Yerel bağlantı kapandı": "Local connection closed", "Ekran": "Monitor", "Görünüm modu": "View mode", "Karşı taraf kontrole izin vermiyor": "The other side does not allow control",
    "(sürücüler)": "(drives)", "Klasör adı:": "Folder name:", "öğe kalıcı olarak silinsin mi?": "items will be permanently deleted. Continue?",
    "İşlem başarısız:": "Operation failed:", "Önce uzak tarafta bir klasör açın.": "Open a folder on the remote side first.",
    "Gönderilecek dosyaları soldan seçin (klasörler henüz desteklenmiyor).": "Select files to send on the left (folders are not supported yet).",
    "Önce bu bilgisayarda bir klasör açın.": "Open a folder on this computer first.",
    "İndirilecek dosyaları sağdan seçin (klasörler henüz desteklenmiyor).": "Select files to download on the right (folders are not supported yet).",
    "başlıyor": "starting", "tamam": "done", "hata:": "error:", "iptal edildi": "cancelled",
    "Uzak bilgisayar şimdi yeniden başlatılsın mı?\n\nKaydedilmemiş işler kaybolabilir. Bilgisayar açıldığında kendiliğinden yeniden bağlanılır.": "Restart the remote computer now?\n\nUnsaved work may be lost. The session reconnects automatically when the computer is back.",
    "Kod doğrulanıyor…": "Verifying code…", "Yeniden bağlanılıyor…": "Reconnecting…",
    "Uzak bilgisayar yeniden başlatılıyor… Açıldığında kendiliğinden bağlanılacak.": "The remote computer is restarting… The session reconnects automatically when it is back.",
    "başlatılıyor…": "starting…", "[Oturum sona erdi]": "[Session ended]", "Oturum değiştiriliyor…": "Switching session…",
    "Ctrl+Alt+Del gönder": "Send Ctrl+Alt+Del", "Pano eşitleme": "Clipboard sync", "Metin ve dosyalar Ctrl+C / Ctrl+V ile paylaşılır": "Text and files are shared with Ctrl+C / Ctrl+V",
    "Kullanıcı girişini engelle": "Block user input", "Uzaktaki kişinin klavye ve faresi kilitlenir": "The remote person's keyboard and mouse are locked",
    "Uzak ekran karartılır, siz görmeye devam edersiniz": "The remote screen is blacked out while you keep seeing it", "Ekranı yenile": "Refresh screen",
    "Windows oturumu": "Windows session", "Uzak bilgisayarı yeniden başlat": "Restart remote computer", "Görüntü kalitesi": "Image quality", "Ölçek": "Scale",
    "Bağlantı bilgisini göster": "Show connection info", "Kare hızı ve bant genişliği": "Frame rate and bandwidth", "Tuş gönder": "Send keys",
    "Kilit / oturum açma ekranı": "Lock / sign-in screen", "Windows tuşu": "Windows key", "Başlat menüsü": "Start menu", "Pencereler arasında geçiş": "Switch between windows",
    "Görev Yöneticisi": "Task Manager", "Masaüstünü göster": "Show desktop", "Dosya Gezgini": "File Explorer", "Etkin pencereyi kapat": "Close active window",
    "Ekran görüntüsü": "Screenshot", "Karşı taraf uzaktan kontrolü durdurdu; yalnızca izleyebilirsiniz.": "The other side stopped remote control; you can only watch.",
    "Karşı taraf uzaktan kontrole yeniden izin verdi.": "The other side allowed remote control again.", "Kontrol durduruldu": "Control stopped",
    // ---- Quick Support ----
    "Yeni parola": "New password", "Önceki parola hemen geçersiz olur": "The previous password stops working immediately", "Parmak izi (isteğe bağlı)": "Fingerprint (optional)",
    "Destek alabilmek için aşağıdaki": "To get support, tell the", "parolayı": "password", "destek veren kişiye söyleyin.": "below to the person helping you.",
    "Bağlanılıyor…": "Connecting…", "Kaydet ve bağlan": "Save and connect", "Önceki bağlantılar": "Previous sessions",
    "Bu pencereyi kapattığınızda destek bağlantısı sona erer. Destek bittikten sonra parola kendiliğinden değişir.": "Closing this window ends the support session. The password changes automatically after each session.",
    "Bilgisayarınıza bağlı": "Connected to your computer", "Destek": "Support", "Ses paylaşılmıyor": "Sound not shared", "Ses paylaşılıyor": "Sound shared",
    "Bu bilgisayarda çalan ses destek verene gider. Tıklayın:": "Sound playing on this computer goes to the supporter. Click:", "paylaş": "share",
    "Kontrol izni var": "Control allowed", "Destek veren klavye ve farenizi kullanabilir. Tıklayın:": "The supporter can use your keyboard and mouse. Click:",
    "izin ver": "allow", "Yalnız izleme": "View only", "Kontrol açık": "Control on", "Destek oturumunu hemen sonlandırır": "Ends the support session immediately",
    "Hazır — bağlantı bekleniyor": "Ready — waiting for connection", "Sunucu adresi girilmedi": "No server address entered", "Destek oturumu sürüyor": "Support session in progress",
    // ---- Web Console (sunucu paneli) ----
    "Menü": "Menu", "Ara: ID, ad, grup, bilgisayar adı": "Search: ID, name, group, computer name", "Cihaz ID ile filtrele": "Filter by device ID",
    "Parola (en az 8)": "Password (min. 8)", "Cihaz, kişi, IP veya ayrıntı": "Device, person, IP or detail", "Web Console girişi": "Web Console sign-in",
    "Hoş geldiniz": "Welcome", "Bağlantı": "Connection", "Kullanıcılar": "Users", "Güncelleme": "Update", "Çevrimiçi": "Online", "Cihazlar": "Devices",
    "Gruplar": "Groups", "Loglar": "Logs", "Dosya": "File", "Alarm": "Alarm", "Console": "Console", "Cihaz": "Device", "cihaz": "devices",
    "Son 24 saatte oturum": "Sessions in last 24 h", "Son 24 saatte dosya": "Files in last 24 h", "Son 24 saatte alarm": "Alarms in last 24 h",
    "Son alarmlar": "Recent alarms", "Alarm yok.": "No alarms.", "ID / ad": "ID / name", "Grup": "Group", "Tümü": "All", "Grupsuz": "No group",
    "Yalnızca çevrimiçi": "Online only", "Ad": "Name", "Tür": "Type", "Son IP": "Last IP", "Son görülme": "Last seen", "İşlem": "Action", "Loglar ": "Logs ",
    "Cihazlar, Cihazlar sayfasındaki \"Düzenle\" penceresinden bir gruba atanır. Grup adına tıklayarak o grubun cihazlarını görün.": "Devices are assigned to a group from the \"Edit\" dialog on the Devices page. Click a group name to see its devices.",
    "Gözetimsiz": "Unattended", "Bağlantı logları": "Connection logs", "Cihaz ID": "Device ID", "Başlangıç": "Start", "Bitiş": "End", "Hedef": "Target", "Hedef ad": "Target name",
    "Bağlanan": "Connected from", "Kullanıcı": "User", "Durum": "Status", "Zaman": "Time", "Kişi": "Person", "Ayrıntı": "Detail",
    "Dosya logları": "File logs", "Alarm logları": "Alarm logs", "Console logları": "Console logs",
    "Uzak oturumlarda iki bilgisayar arasında aktarılan dosyalar (ajan bildirir; 0.2.2 ve sonraki sürümler).": "Files transferred between computers during remote sessions (reported by the agent; version 0.2.2 and later).",
    "Hatalı cihaz parolası, hatalı 2FA kodu, izinsiz IP, engelli cihaza bağlanma ve hatalı panel girişi denemeleri.": "Wrong device passwords, wrong 2FA codes, disallowed IPs, connections to blocked devices and failed panel sign-ins.",
    "Bu panelde yapılan işlemler: girişler, cihaz / kullanıcı değişiklikleri, ayarlar ve güncellemeler.": "Actions in this panel: sign-ins, device / user changes, settings and updates.",
    "Kullanıcı (adres defteri)": "User (address book)", "Yönetici": "Administrator", "yönetici": "administrator", "Oluşturma": "Created",
    "Yayımlanan sürüm": "Published version", "Yayımlanmış güncelleme yok.": "No update published.", "Yükle ve yayımla": "Upload and publish", "Yayımdan kaldır": "Unpublish",
    "dist\\ProgNEXT-<sürüm>.pnu": "dist\\ProgNEXT-<version>.pnu", "Derleme betiği": "The build script produces", "dosyasını üretir. Paket, derleme makinesindeki anahtarla imzalıdır; istemciler imzayı doğrulamadan kurmaz. Açık olan ProgNEXT pencerelerinde \"Güncelle\" düğmesi çıkar.":". The package is signed with the build machine's key; clients do not install it without verifying the signature. Open ProgNEXT windows show an \"Update\" button.",
    "Gözetimsiz servisler yeni sürümü otomatik kursun": "Unattended services install the new version automatically",
    "Servis yaklaşık saatte bir denetler; kurulumda o bilgisayardaki açık uzak oturumlar kesilmez, servis birkaç saniye içinde yeniden bağlanır.": "The service checks about once an hour; open remote sessions on that computer are not cut, and the service reconnects within seconds.",
    "Cihazlardaki sürümler": "Versions on devices", "Sürüm:": "Version:", "· Çevrimiçi cihaz:": "· Online devices:",
    "Sertifika parmak izi (istemci ve ajan ayarlarına girilir):": "Certificate fingerprint (entered in client and agent settings):", "Erişim": "Access",
    "Bağlanmak için kullanıcı girişi zorunlu": "Require user sign-in to connect",
    "Açıkken yalnızca bu panelde tanımlı bir kullanıcıyla istemciden oturum açanlar bağlantı başlatabilir (cihaz parolası yine gerekir).": "When on, only people signed in on the client with a user defined in this panel can start connections (the device password is still required).",
    "Parolamı değiştir": "Change my password", "Mevcut parola": "Current password", "Parola değiştirildi.": "Password changed.",
    "PROGRESS YAZILIM A.Ş. · İzmir · info@progress.tr": "PROGRESS YAZILIM A.Ş. · İzmir, Türkiye · info@progress.tr",
    "© 2026 PROGRESS YAZILIM A.Ş. Tüm hakları saklıdır.": "© 2026 PROGRESS YAZILIM A.Ş. All rights reserved.", "© 2026 PROGRESS YAZILIM A.Ş.": "© 2026 PROGRESS YAZILIM A.Ş.",
    ": PROGRESS YAZILIM A.Ş. · İzmir ·": ": PROGRESS YAZILIM A.Ş. · İzmir, Türkiye ·",
    "Son 24 saat": "Last 24 hours", "Son 7 gün": "Last 7 days", "Son 30 gün": "Last 30 days", "Engelli (bağlantıları reddet)": "Blocked (reject connections)",
    "oturum açın": "please sign in", "devam ediyor": "in progress", "bağlandı": "connected", "reddedildi": "rejected", "bekliyor": "pending",
    "Kayıtlı cihaz yok.": "No registered devices.", "güncelleme bekliyor": "update pending", "Önce .pnu dosyasını seçin.": "Select the .pnu file first.",
    "Yükleniyor…": "Uploading…", "yayımlandı.": "published.", "Yayımlanan güncelleme kaldırılsın mı? Cihazlar mevcut sürümlerinde kalır.": "Unpublish the update? Devices stay on their current version.",
    "Kaldırıldı.": "Removed.", "şimdi": "now", "devre dışı": "disabled", "Yeni parola (en az 8 karakter):": "New password (at least 8 characters):",
    "silinsin mi?": "will be deleted. Continue?", "silinsin mi? Cihaz tekrar bağlanırsa yeni bir ID alır.": "will be deleted. If the device connects again it gets a new ID.",
    "engelli": "blocked", "Düzenle": "Edit", "Cihaz güncellendi": "Device updated", "Cihaz silindi": "Device deleted", "Kullanıcı eklendi": "User added",
    "Kullanıcı güncellendi": "User updated", "Kullanıcı silindi": "User deleted", "Sunucu ayarları değişti": "Server settings changed", "Parolasını değiştirdi": "Changed own password",
    "Güncelleme paketi yayımlandı": "Update package published", "Güncelleme yayımdan kaldırıldı": "Update unpublished", "Otomatik güncelleme ayarı değişti": "Automatic update setting changed",
    "Panele giriş yaptı": "Signed in to panel", "Hatalı giriş denemesi": "Failed sign-in attempt", "Hatalı cihaz parolası": "Wrong device password",
    "Hatalı iki faktörlü doğrulama kodu": "Wrong two-factor code", "İzinsiz IP adresinden bağlantı": "Connection from disallowed IP",
    "Çok fazla hatalı deneme (kilit)": "Too many failed attempts (lockout)", "Engelli cihaza bağlanma denemesi": "Connection attempt to blocked device",
    "Dosya bu bilgisayara gönderildi": "File sent to this computer", "Dosya bu bilgisayardan alındı": "File taken from this computer",
    "Lisans sözleşmesini": "the license agreement", "okudum ve kabul ediyorum": "I have read and accept",
    // ---- Lisans ----
    "Lisans sözleşmesini okudum ve kabul ediyorum": "I have read and accept the license agreement",
    "Kurulum için lisans sözleşmesini kabul etmelisiniz.": "You must accept the license agreement to install.",
    "Kabul ediyorum, kur": "I accept, install",
    // ---- KVKK / kişisel veriler ----
    "Kişisel veriler (KVKK)": "Personal data (KVKK)", "Kişisel verileriniz hakkında bilgi": "About your personal data",
    "Bu sunucu; bağlanan kişilerin IP adresini, bilgisayar ve kullanıcı adını, bağlantı zamanlarını, aktarılan dosyaların adını ve panel işlemlerini kaydeder. Dosya içerikleri ve ekran görüntüleri sunucuda saklanmaz (bağlantı uçtan uca şifrelidir).": "This server records the IP address, computer and user name of connecting people, connection times, names of transferred files and panel actions. File contents and screen images are not stored on the server (connections are end-to-end encrypted).",
    "Günlükleri saklama süresi": "Log retention period", "30 gün": "30 days", "90 gün": "90 days", "180 gün": "180 days", "1 yıl": "1 year", "2 yıl": "2 years",
    "Süresi dolanları şimdi sil": "Delete expired now", "Tüm günlükleri sil": "Delete all logs", "kayıt silindi.": "records deleted.",
    "Süresi dolan kayıtlar 6 saatte bir kendiliğinden silinir. Saklama süresini kurumunuzun kişisel veri saklama ve imha politikasına göre seçin.": "Expired records are deleted automatically every 6 hours. Choose the retention period according to your organization's data retention and destruction policy.",
    "Veri konumu:": "Data location:", "Aydınlatma:": "Privacy notice:",
    "Günlükler yalnızca bu sunucuda tutulur. Sunucu Türkiye dışında (yurt dışı veri merkezi veya bulut) çalışıyorsa bu, kişisel verilerin yurt dışına aktarılması sayılır; KVKK'nın yurt dışına aktarım şartlarını (yeterlilik kararı, standart sözleşme veya açık rıza) sağlamanız gerekir. Mümkünse sunucuyu Türkiye'de barındırın.": "Logs are kept only on this server. If the server runs outside Türkiye (foreign data center or cloud), this counts as a transfer of personal data abroad and you must meet KVKK's cross-border transfer conditions (adequacy decision, standard contract or explicit consent). Host the server in Türkiye if possible.",
    "Bağlandığınız kişilere (çalışanlar, müşteriler) ProgNEXT ile hangi verilerin işlendiğini bildiren bir aydınlatma metni sunmak, veri sorumlusu olarak kurumunuzun yükümlülüğüdür. Sunucu paketindeki": "As data controller, your organization must give the people you connect to (employees, customers) a privacy notice explaining which data ProgNEXT processes. Fill in and use the",
    "dosyasını kendinize göre doldurup kullanabilirsiniz.": "file in the server package.",
    "Tüm bağlantı, dosya, alarm ve console günlükleri kalıcı olarak silinsin mi? Bu işlem geri alınamaz.": "Permanently delete all connection, file, alarm and console logs? This cannot be undone.",
    "Gözetimsiz erişimde bu bilgisayara kimse başında yokken de bağlanılabilir. Bilgisayarı başka biri (ör. çalışan) kullanıyorsa bunu ona önceden bildirin (KVKK aydınlatma yükümlülüğü). Her bağlantıda ekranın üstünde bağlanan kişiyi gösteren bir uyarı bandı çıkar.": "With unattended access this computer can be reached even when nobody is at it. If someone else (e.g. an employee) uses it, inform them beforehand (KVKK notice obligation). Each connection shows a banner at the top of the screen naming the connected person.",
    "Destek veren bu oturumu kaydediyor": "The supporter is recording this session", "Kayıt yasak": "Recording refused", "Kayda izin var": "Recording allowed", "Kayıt izni": "Recording allowed",
    "Destek veren oturumu video olarak kaydedebilir; kayıt sürerken ekranınızın üstünde kırmızı uyarı görünür. Tıklayın:": "The supporter may record the session as video; a red warning appears at the top of your screen while recording. Click:",
    "yasakla": "refuse", "Kaydediliyor": "Recording", "Kayıtları otomatik sil:": "Delete recordings automatically:", "Silme": "Never",
    "30 gün sonra": "after 30 days", "90 gün sonra": "after 90 days", "180 gün sonra": "after 180 days", "1 yıl sonra": "after 1 year",
    "KVKK: Kayıtlarda ekranda görünen kişisel veriler (müşteri bilgileri, yazışmalar vb.) bulunabilir. Kaydı yalnızca gerekli olduğunda alın, karşı tarafı bilgilendirin ve kayıtları gereğinden uzun saklamayın. Kayıt sürerken karşı tarafın ekranında kırmızı \"Oturum kaydediliyor\" uyarısı görünür; karşı taraf kayda izin vermeyebilir.": "KVKK: Recordings may contain personal data visible on screen (customer data, messages etc.). Record only when necessary, inform the other side and do not keep recordings longer than needed. While recording, a red \"Session is being recorded\" warning appears on the other side's screen; they may refuse recording.",
    "Uzak ekranı video (AVI) olarak kaydeder. Karşı tarafın ekranında \"kaydediliyor\" uyarısı çıkar. Tıklayın: başlat": "Records the remote screen as video (AVI). A \"recording\" warning appears on the other side's screen. Click: start",
    "Karşı taraf oturumun kaydedilmesine izin vermiyor.": "The other side does not allow recording this session.", "Karşı taraf oturumun kaydedilmesine izin vermiyor": "The other side does not allow recording this session",
    "Kayıt izni yok": "Recording not allowed",
    "Doğrudan IP Erişimini Etkinleştir (aynı ağdan P2P bağlantı, TCP 21118)": "Enable direct IP access (P2P from the same network, TCP 21118)",
    "Doğrudan bağlantı (P2P)": "Direct connection (P2P)", "Röle": "Relay", "Doğrudan bağlantı deneniyor…": "Trying direct connection…",
    "Mümkünse doğrudan bağlan (aynı ağdaki bilgisayarlara röle yerine)": "Connect directly when possible (instead of relay, for computers on the same network)",
    "Karşı taraf aynı yerel ağdaysa (veya VPN / port yönlendirmesiyle erişilebiliyorsa) görüntü sunucu üzerinden değil doğrudan gider; daha hızlıdır ve sunucuya yük bindirmez. Bağlantı yine uçtan uca şifrelidir, parola ve sunucu kayıtları aynen geçerlidir. Doğrudan bağlanılamazsa kendiliğinden röle kullanılır.": "If the other computer is on the same local network (or reachable via VPN / port forwarding), the image goes directly instead of through the server: faster and no load on the server. The connection is still end-to-end encrypted; password and server logs apply as usual. If a direct connection is not possible, the relay is used automatically.",
    "Otomatik ve H264: karşı taraf ve bu bilgisayar destekliyorsa H.264 video kullanılır (çok daha az bant genişliği); desteklenmiyorsa veya oturum kaydedilirken JPEG kullanılır.": "Automatic and H264: H.264 video is used if both computers support it (far less bandwidth); otherwise, or while recording the session, JPEG is used.",
  };
  // Değişken içeren iletiler
  const PAT = [
    [/^Ekran (\d+)( \(birincil\))?( · .*)?$/, (m, n, p, r) => `Monitor ${n}${p ? " (primary)" : ""}${r || ""}`],
    [/^(\d+) kare\/sn · ([\d.]+) Mbit\/sn( · .*)?$/, (m, a, b, c) => `${a} fps · ${b} Mbit/s${(c || "").replace("Röle", "Relay")}`],
    [/^Özel \((\d+)\)$/, (m, n) => `Custom (${n})`],
    [/^(\d+) gün önce$/, (m, n) => `${n} days ago`],
    [/^(\d+) dk önce$/, (m, n) => `${n} min ago`],
    [/^(\d+) sa önce$/, (m, n) => `${n} h ago`],
    [/^Sürüm (.+)$/, (m, v) => `Version ${v}`],
    [/^(\d+) öğe kalıcı olarak silinsin mi\?$/, (m, n) => `Permanently delete ${n} items?`],
  ];
  function tr1(s) {
    if (s in EN) return EN[s];
    const sp = s.replace(/\s*\n\s*/g, " "); // HTML'de satıra bölünmüş metinler
    if (sp !== s && sp in EN) return EN[sp];
    for (const [re, f] of PAT) { const m = s.match(re); if (m) return f(...m); }
    return null;
  }
  // T: Türkçe metni seçili dile çevirir; bulunamazsa ayraçlardan (· : yeni satır) bölüp parçaları dener.
  function T(s) {
    if (LANG !== "en" || typeof s !== "string" || !s) return s;
    const lead = s.match(/^\s*/)[0], trail = s.match(/\s*$/)[0], core = s.trim();
    if (!core) return s;
    let r = tr1(core);
    if (r == null) {
      const parts = core.split(/(\s*·\s*|\n+|: |\. )/);
      if (parts.length > 1) {
        let changed = false;
        r = parts.map((p, i) => { if (i % 2) return p; const t = p.trim() ? tr1(p.trim()) : null; if (t != null) { changed = true; return p.replace(p.trim(), t); } return p; }).join("");
        if (!changed) r = null;
      }
    }
    return r == null ? s : lead + r + trail;
  }
  window.T = T;
  if (LANG !== "en") return;

  const ATTRS = ["data-tip", "data-tipsub", "placeholder", "title", "aria-label", "alt"];
  function trNode(n) {
    if (n.nodeType === 3) {
      const p = n.parentNode;
      if (!p || p.closest && p.closest("script,style,.notr,input,textarea,pre,code")) return;
      const t = T(n.data);
      if (t !== n.data) n.data = t;
    } else if (n.nodeType === 1) {
      if (n.matches("script,style,.notr")) return;
      for (const a of ATTRS) if (n.hasAttribute(a)) { const v = n.getAttribute(a), t = T(v); if (t !== v) n.setAttribute(a, t); }
      if (n.tagName === "OPTION" && n.text) { const t = T(n.text); if (t !== n.text) n.text = t; return; }
      for (const c of n.childNodes) trNode(c);
    }
  }
  const run = () => {
    trNode(document.body);
    document.title = T(document.title);
    new MutationObserver((ms) => {
      for (const m of ms) {
        if (m.type === "childList") m.addedNodes.forEach(trNode);
        else if (m.type === "characterData") trNode(m.target);
        else if (m.type === "attributes") { const v = m.target.getAttribute(m.attributeName), t = T(v); if (v != null && t !== v) m.target.setAttribute(m.attributeName, t); }
      }
    }).observe(document.body, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ATTRS });
  };
  if (document.body) run(); else document.addEventListener("DOMContentLoaded", run);
  // Bu betik body'nin başında yüklenir; sayfanın geri kalanı ayrıştırılınca bir kez daha geç
  document.addEventListener("DOMContentLoaded", () => trNode(document.body));
  for (const fn of ["alert", "confirm", "prompt"]) {
    const orig = window[fn].bind(window);
    window[fn] = (msg, ...rest) => orig(T(String(msg ?? "")), ...rest);
  }
})();
