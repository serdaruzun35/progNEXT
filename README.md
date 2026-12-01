# ProgNEXT

Kendi sunucunuzda çalışan, açık kaynak uzak masaüstü sistemi (Windows). Go ile yazıldı.

| Dosya | Görev |
|---|---|
| `ProgNEXTSunucu.exe` | Kayıt, eşleştirme, röle ve web yönetim paneli (tek port, varsayılan **8443**) |
| `ProgNEXT.exe` | İstemci + ajan: başka bilgisayara bağlanır, bu bilgisayarı paylaşır, gözetimsiz erişim servisini kurar |

## Güvenlik özeti
- Tüm trafik TLS içinde; istemci/ajan sunucu sertifikasını **parmak izi ile sabitler**.
- Oturum **uçtan uca şifreli** (X25519 + ChaCha20-Poly1305, ajan kimliği Ed25519 ile imzalı). Sunucu görüntüyü, tuşları, dosyaları ve parolayı göremez.
- Parola Argon2id ile türetilir, oturuma bağlı HMAC kanıtı gönderilir. 10 dakikada 5 hatalı denemede 5 dakika kilit.
- İstemci bağlandığı cihazın kimlik anahtarını hatırlar; değişirse bağlantıyı reddeder.
- Gözetimsiz modda ayar dosyası `%ProgramData%\ProgNEXT\Ajan` altında yalnızca SYSTEM/Yöneticiler tarafından okunabilir; servis exe'si `Program Files\ProgNEXT` altına kopyalanır.

## 1. Sunucu kurulumu (Windows Server)
> **Kolay yol:** `tools\build.ps1` → `dist\ProgNEXT-Sunucu-<sürüm>.zip`. Zip'i sunucuya açıp
> **`ProgNEXT-Sunucu-Kur.bat`**'a çift tıklayın (kurulum ve sonraki güncellemeler aynı betikle).
> Ayrıntılı kılavuz: [tools/sunucu/SUNUCU-KURULUM.md](tools/sunucu/SUNUCU-KURULUM.md).
> Aşağıdaki adımlar elle kurulum içindir.

1. `ProgNEXTSunucu.exe` dosyasını örn. `C:\ProgNEXT\` altına kopyalayın.
2. Yönetici komut isteminde:
   ```
   ProgNEXTSunucu.exe install
   ```
   Servis kurulur, başlatılır ve güvenlik duvarında 8443/TCP açılır.
3. İlk yönetici parolası: `%ProgramData%\ProgNEXT\Sunucu\ilk-yonetici-parolasi.txt`
4. Paneli açın: `https://SUNUCU:8443` (kendi imzalı sertifika uyarısını geçin) → giriş yapın, parolayı değiştirin, dosyayı silin.
5. **Ayarlar** sayfasındaki sertifika parmak izini not alın (istemcilere girilecek).

Ayarlar: `%ProgramData%\ProgNEXT\Sunucu\sunucu.json`
```json
{ "listen": ":8443", "cert_file": "", "key_file": "", "extra_hosts": ["uzak.firma.com", "85.1.2.3"] }
```
`extra_hosts` ilk sertifika üretiminde eklenir (değiştirirseniz `sunucu.crt/key` silip servisi yeniden başlatın). Kendi (ör. Let's Encrypt) sertifikanızı `cert_file`/`key_file` ile verebilirsiniz; o zaman istemcide parmak izi gerekmez.

Diğer komutlar: `uninstall`, `start`, `stop`, `restart`, `reset-admin`. Günlük: `%ProgramData%\ProgNEXT\Sunucu\sunucu.log`.
İnternetten erişim için modem/güvenlik duvarında 8443/TCP'yi sunucuya yönlendirin.

## 2. İstemci / paylaşım
`ProgNEXT.exe` tek dosyadır: **çift tıklayınca kurulmadan çalışır**, üstteki şeritteki **"Bu bilgisayara kur"** ile tek tıkla kurulur.
Kurulum kullanıcı başınadır, yönetici izni istemez: `%LOCALAPPDATA%\Programs\ProgNEXT\`, Başlat menüsü (ve isteğe bağlı masaüstü)
kısayolu, "Uygulamalar ve özellikler" kaydı. Kurulu kopya tek tıkla güncellenir; kaldırma Ayarlar'dan veya Windows'un
Uygulamalar listesinden yapılır (ayarları koruma/silme sorulur). Komut satırı (toplu dağıtım için):
```
ProgNEXT.exe kur --lisans-kabul [--sessiz] [--masaustu=false]
ProgNEXT.exe kaldir [--sessiz] [--verisil]
```
**Lisans sözleşmesi:** Kurulumda (pencereden kurulum, gözetimsiz servis kurulumu, sunucu `.bat` kurulumu) Son Kullanıcı
Lisans Sözleşmesi gösterilir ve onay istenir; onay olmadan kurulmaz. Komut satırından kurarken `--lisans-kabul` zorunludur.
Metinler: `internal/lisans/LISANS-TR.txt` (esas) ve `LISANS-EN.txt`. Onay zamanı istemci ayar dosyasına
(`license_accepted`) ve sunucuda `%ProgramData%\ProgNEXT\Sunucu\lisans-onay.txt` dosyasına yazılır.

**Doğrudan bağlantı (P2P):** Karşı bilgisayar aynı yerel ağdaysa (veya VPN / port yönlendirmesiyle erişilebiliyorsa)
görüntü sunucu yerine doğrudan TCP 21118 (dolu ise 21119-21127) üzerinden gider; olmazsa kendiliğinden röle kullanılır.
Sunucu yalnızca adresleri ve bir kerelik bileti dağıtır; uçtan uca şifreleme, parola, 2FA ve sunucu kayıtları aynen geçerlidir.
Gözetimsiz servis kurulurken Windows Güvenlik Duvarı'na yalnızca özel/etki alanı ağları için kural eklenir. Ayarlar → Güvenlik →
"Doğrudan IP Erişimini Etkinleştir" (gelen) ve Ayarlar → Ağ → "Mümkünse doğrudan bağlan" (giden) ile kapatılabilir.
Quick Support doğrudan bağlantı kabul etmez (yalnızca röle).

**Dil:** Arayüz Türkçe ve İngilizcedir. İstemcide Ayarlar → Genel → Dil (varsayılan: Windows dili); Web Console'da sol alttaki TR/EN.

**ProgNEXT Quick Support** (`ProgNEXT-QuickSupport.exe`): kurulumsuz, yalnızca ID ve tek seferlik parola gösterir. Destek
sürerken pencerede bağlantı paneli çıkar: sesi paylaşmayı ve uzaktan kontrolü durdurma, bağlantıyı kesme. Önceki bağlantılar listelenir.
**Sıfır ayar:** Depo kökünde `varsayilan-sunucu.json` (örnek: `varsayilan-sunucu.ornek.json`) varsa derleme sunucu adresini ve
parmak izini `ProgNEXT.exe`'ye gömer; kullanıcılar hiçbir ayar yapmadan bağlanır (Ayarlar'dan yine değiştirilebilir).

1. Gömülü sunucu yoksa `ProgNEXT.exe`'yi çalıştırın → **⚙ Ayarlar**: sunucu adresi (`uzak.firma.com:8443`) ve parmak izi. Parmak izi boş bırakılırsa ilk bağlantıda gösterilir, panelle karşılaştırıp "güven" deyin.
2. Sol tarafta bu bilgisayarın **ID**'si ve **geçici parolası** görünür (program açıkken geçerli).
3. Bağlanmak için sağda uzak ID + parola → **Bağlan**. Her bağlantı ayrı pencerede açılır.
   Araç çubuğu: ekran seçimi, kalite, sığdır/gerçek boyut, Ctrl+Alt+Del, pano eşitleme, **Dosyalar** (iki bölmeli, kaldığı yerden devam eden aktarım).
   **Kare hızı** ana penceredeki ⚙ Ayarlar'dadır; varsayılan **Otomatik**: bağlantı hızına göre 2–30 kare/sn arasında
   kendini ayarlar (yavaş hatta düşer, hızlı hatta yükselir). İsteyen sabit bir değer (5–30) seçebilir.
   **Ctrl+C / Ctrl+V ile dosya kopyalama** (pano eşitleme açıkken, klasörler dahil):
   - Bu bilgisayarda Gezgin'de Ctrl+C → uzak ekran penceresinde Ctrl+V: dosyalar önce uzağa aktarılır, sonra uzak Gezgin'e yapıştırılır (ilerleme altta görünür).
   - Uzak ekranda Ctrl+C → dosyalar bu bilgisayara indirilip panoya konur → burada Gezgin'de Ctrl+V. Kendiliğinden indirme sınırı 2 GB; daha büyükler için Dosyalar paneli.
4. Ayarlar'dan panel kullanıcısıyla giriş yapılırsa **Adres defteri** sekmesinde cihazlar ve çevrimiçi durumları listelenir.

### Ayarlar (RustDesk düzeni)
Ana pencere → **Ayarlar**: Genel, Güvenlik, Ağ, Görüntüle, Hesap, Yazıcı, Hakkında. Çalışanlar:
- **Genel:** servis başlat/durdur, tema (açık/koyu/sisteme uy), uyarlanabilir kare hızı, güncelleme denetimi, otomatik güncelleme, pano eşitleme varsayılanı, giden oturumda ekranı açık tut, gelen bağlantıda onay.
- **Güvenlik** (bu bilgisayara gelen bağlantılar; gözetimsiz serviste yönetici izniyle kaydedilir): klavye-fare / pano / dosya izinleri, parola modu (tek seferlik / kalıcı / ikisi), tek seferlik parola uzunluğu ve sayısal parola, kalıcı parola oluşturma, IP beyaz listesi (IP veya CIDR), etkinlik yoksa oturumu kapatma, gelen oturumda ekranı açık tutma.
- **Ağ:** ID/Relay sunucusu ve parmak izi, Socks5/HTTP vekil sunucu.
- **Görüntüle:** varsayılan ölçek, kaydırma stili (otomatik / çubuk / kenar), kalite (İyi / Dengeli / Tepki / Özel), kare hızı, görünüm modu, uzak imleç, kalite monitörü, dosya kopyala-yapıştır, bağlantıdan sonra kilitle, ters tekerlek, sol-sağ tuş değiştirme.
- **Hesap:** sunucu hesabı (adres defteri). **Hakkında:** sürüm, ID, sunucu.
- **Kaydediliyor:** gelen ve giden oturumları otomatik kaydet; uzak ekrandaki kırmızı düğmeyle elle kayıt. Kayıtlar AVI (MJPEG, 5 kare/sn): giden `Videolar\ProgNEXT`, gelen `Videolar\ProgNEXT\Gelen` (gözetimsiz serviste yalnızca yöneticilerin okuyabildiği `%ProgramData%\ProgNEXT\Kayitlar`).
- **2FA:** doğrulama uygulamasıyla (Google/Microsoft Authenticator) QR okutulup kod doğrulanınca açılır; gelen bağlantılarda paroladan sonra 6 haneli kod istenir (yanlış kodlar geçici kilide sayılır).
- **Kimlik → ID Değiştir:** 6-16 karakter (harf, rakam, `_`, `-`); sunucuda başka cihazda yoksa geçer, bağlantı kayıtları yeni ID'ye taşınır.
- **Uzak ekran:** Kayıt, **Kullanıcı girişini engelle** (uzaktaki kişinin klavye/faresini kilitler; yönetici yetkisi gerekir — gözetimsiz serviste çalışır; Ctrl+Alt+Del engeli kaldırır) ve **Uzak bilgisayarı yeniden başlat** (açıldığında kendiliğinden yeniden bağlanır). Üçü de Güvenlik → İzinler'den kapatılabilir.
Henüz olmayan seçenekler menüde "Yakında" etiketiyle devre dışı görünür (P2P, kodlayıcılar, ses, yazıcı, gizlilik modu vb.).

## 3. Gözetimsiz erişim (kimse başında değilken)
`ProgNEXT.exe` → **Gözetimsiz erişim → Kur…** → kalıcı parola → UAC onayı.
Servis (`ProgNEXTAjan`, SYSTEM) kurulur; oturum açma ekranı, kilit ekranı ve UAC pencereleri de görüntülenip kontrol edilebilir.
Komut satırından (yönetici, toplu kurulum için):
```
ProgNEXT.exe service install --server uzak.firma.com:8443 --pin <PARMAK_IZI> --password <KALICI_PAROLA>
ProgNEXT.exe service password --password <YENI>
ProgNEXT.exe service uninstall           (yalnızca servis; ayarlar ve ID korunur)
ProgNEXT.exe service uninstall --tumu    (tümünü temizle)
```
`--tumu` (veya `--all`): servisle birlikte `%ProgramData%\ProgNEXT` (kalıcı parola, cihaz kimliği, günlükler),
`Program Files\ProgNEXT` ve — kurulum tarafından ayarlandıysa — `SoftwareSASGeneration` kayıt defteri değeri silinir.
Yeniden kurulumda bilgisayar yeni bir ID alır; eski ID'yi panelden silebilirsiniz. Kullanıcıların kendi
`%APPDATA%\ProgNEXT` istemci ayarlarına dokunulmaz. Ana penceredeki **Kaldır** düğmesi de bu seçeneği sorar.
Günlükler: `%ProgramData%\ProgNEXT\Ajan\servis.log`, `yardimci.log`.

## 4. Güncelleme (tek tıkla)
1. Depo kökündeki `VERSION` dosyasını artırın (ör. `0.2.1` → `0.2.2`) ve derleyin. `dist\ProgNEXT-<sürüm>.pnu` oluşur.
2. Yönetim paneli → **Güncelleme** → `.pnu` dosyasını seçip **Yükle ve yayımla**.
3. Açık ProgNEXT pencerelerinde **"Yeni sürüm hazır → Güncelle"** çıkar: tek tıkla indirir, doğrular, kendini değiştirir ve yeniden açılır (ID, ayarlar korunur). Pencere 30 dakikada bir, ayrıca "Güncellemeleri denetle" ile denetler.
4. **Gözetimsiz servisler**, paneldeki "otomatik kursun" seçeneği açıksa (varsayılan açık) saatte bir denetler ve kendilerini günceller; servis birkaç saniyede yeniden bağlanır. Elle hemen tetiklemek için (yönetici): `ProgNEXT.exe service update`.
5. Panelde **Cihazlardaki sürümler** hangi cihazların güncellemeyi beklediğini gösterir.

**İmza:** Paketler derleme makinesindeki `%USERPROFILE%\.prognext\guncelleme-imza.key` ile imzalanır; açık anahtar exe'lere gömülür. İstemciler imzası ve SHA-256'sı doğrulanmayan programı kurmaz — sunucu ele geçirilse bile sahte sürüm dağıtılamaz.
⚠️ **Bu anahtar dosyasını güvenli bir yere yedekleyin.** Kaybolursa yeni anahtarla derlenen sürümleri eski istemciler kabul etmez; her cihaza bir kez elle kurulum gerekir. Anahtarı sunucuya veya istemcilere kopyalamayın.
Program `Program Files` gibi yazılamayan bir klasörden çalışıyorsa pencere kendini güncelleyemez (servis yine kendini günceller).

## Derleme
```
powershell -ExecutionPolicy Bypass -File tools\build.ps1
```
Çıktılar `dist\` altına: `ProgNEXT.exe`, `ProgNEXTSunucu.exe`, `ProgNEXT-<sürüm>.pnu`, `pnimza.exe` (imza aracı). Gereken: Go 1.27+. CGO gerekmez.
İlk derlemede imza anahtarı yoksa otomatik üretilir.

Testler: `go test ./...` — `internal/itest` gerçek ekran yakalamayla sunucu+ajan+istemciyi uçtan uca dener (masaüstü oturumu gerekir).

## Bilinen sınırlar (v0.1)
- Tüm trafik sunucu üzerinden aktarılır (P2P/NAT delme yok) → hız sunucu bant genişliğine bağlıdır.
- Görüntü: değişen 64×64 karolar JPEG olarak gönderilir (GDI yakalama). Yavaş hatlarda H.264 daha verimli olurdu.
- Dosya aktarımında klasörler henüz desteklenmiyor (çoklu dosya seçilebilir).
- Gözetimsiz modda bağlanılan bilgisayarın ekranında "bağlantı var" bildirimi gösterilmiyor (kurulumsuz modda pencerede görünür ve kesilebilir).
- Ses aktarımı yok. Yalnızca etkin konsol oturumu (RDP oturumları değil).
- Exe'ler imzasız; SmartScreen/Defender uyarısı verebilir.

## Proje yapısı
```
cmd/prognext   ProgNEXT.exe (istemci + ajan + servis)
cmd/server     ProgNEXTSunucu.exe
internal/e2e   uçtan uca şifreleme ve parola kanıtı
internal/proto oturum mesajları      internal/srvproto  sunucu mesajları
internal/server sunucu, veritabanı (SQLite), panel (web/)
internal/agent ajan: sunucu bağlantısı, oturum, servis/yardımcı süreç
internal/client istemci: ana pencere, görüntüleyici, arayüz (web/)
internal/win   Win32: ekran yakalama, giriş, pano, oturumda süreç başlatma
internal/codec karo farkı + JPEG     internal/filexfer  dosya aktarımı
```
