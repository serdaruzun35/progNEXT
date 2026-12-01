# ProgNEXT Sunucu — Windows Server kurulum kılavuzu

Bu paket şunları içerir:

| Dosya | Görev |
|---|---|
| `ProgNEXTSunucu.exe` | Sunucu programı (kayıt, eşleştirme, röle, yönetim paneli) |
| `ProgNEXT-Sunucu-Kur.bat` | **Tek tıkla kurulum ve güncelleme** |
| `ProgNEXT-Sunucu-Kaldir.bat` | Kaldırma (veriler isteğe bağlı korunur) |
| `ProgNEXT.exe` | İstemci — kullanıcı bilgisayarlarına dağıtılır |
| `ProgNEXT-<sürüm>.pnu` | İmzalı istemci güncelleme paketi (panelden yüklenir) |

---

## 1. Ön koşullar

- **Windows Server 2016 / 2019 / 2022 / 2025** (64 bit). Windows 10/11 de çalışır.
- Yönetici hesabı.
- Sabit bir adres: şirket içi kullanım için sabit iç IP; dışarıdan erişim için **sabit dış IP veya alan adı**
  (ör. `uzak.firma.com`). Dinamik IP'de bir DDNS hizmeti kullanılabilir.
- **Bant genişliği:** Tüm görüntü trafiği sunucu üzerinden geçer. Bir oturum, ekran hareketine göre
  yaklaşık 0,5–5 Mbit/sn kullanır. Aynı anda açık oturum sayısına göre hat seçin.
- Ek yazılım gerekmez (.NET, IIS, SQL Server vb. gerekmez; veritabanı programın içindedir).

## 2. Ağ hazırlığı

1. **Port:** Varsayılan **8443/TCP**. Kurulum betiği Windows Güvenlik Duvarı kuralını kendisi ekler.
2. **Dışarıdan erişilecekse** modem / güvenlik duvarında **8443/TCP**'yi sunucunun iç IP'sine yönlendirin
   (port yönlendirme / NAT).
3. Alan adı kullanacaksanız DNS'te `uzak.firma.com → dış IP` A kaydını oluşturun.
4. Başka bir program 8443'ü kullanıyorsa portu değiştirin (bkz. bölüm 6).

## 3. Kurulum (tek tık)

1. Paket klasörünü sunucuya kopyalayın (ör. `C:\Kurulum\ProgNEXT-Sunucu-0.2.1\`).
2. **`ProgNEXT-Sunucu-Kur.bat`** dosyasına çift tıklayın → UAC sorusuna **Evet**.
3. Betik sırasıyla:
   - programı `C:\Program Files\ProgNEXT Sunucu\` altına kopyalar,
   - `ProgNEXTSunucu` Windows servisini kurar (otomatik başlar, hata olursa yeniden başlar),
   - güvenlik duvarında 8443/TCP'yi açar,
   - veri klasörünü (`C:\ProgramData\ProgNEXT\Sunucu`) yalnızca SYSTEM ve Yöneticilere kapatır,
   - servisi başlatır ve özet bilgiyi gösterir.
4. Ekranda şunları not alın:
   - **Parmak izi** (ör. `90:0A:70:…`) — istemcilere girilecek.
   - **İlk yönetici hesabı** — kullanıcı `admin` ve rastgele parola.

> Özeti daha sonra yeniden görmek için yönetici komut isteminde:
> `"C:\Program Files\ProgNEXT Sunucu\ProgNEXTSunucu.exe" bilgi`

## 4. İlk ayarlar (yönetim paneli)

1. Tarayıcıda **`https://SUNUCU-ADI:8443`** (sunucunun kendisinde `https://localhost:8443`).
   Sertifika kendinden imzalı olduğu için tarayıcı uyarı verir → "Gelişmiş → Devam et".
2. `admin` ve ilk parolayla giriş yapın.
3. **Ayarlar → Parolamı değiştir** ile parolayı değiştirin.
4. `C:\ProgramData\ProgNEXT\Sunucu\ilk-yonetici-parolasi.txt` dosyasını silin.
5. İsteğe bağlı:
   - **Kullanıcılar:** teknik personel için hesap açın (rol "Kullanıcı" = istemcide adres defteri).
   - **Ayarlar → Bağlanmak için kullanıcı girişi zorunlu:** açıkken yalnızca panelde hesabı olan
     ve istemcide oturum açmış kişiler bağlantı başlatabilir (önerilir).

## 5. İstemcileri bağlama

`ProgNEXT.exe` çift tıklayınca kurulmadan çalışır; üstteki **"Bu bilgisayara kur"** şeridiyle tek tıkla kurulur
(yönetici izni gerekmez, Başlat menüsüne eklenir, güncellemeler tek tıkla gelir).

**En kolayı — sıfır ayar:** Derleme makinesinde depo köküne `varsayilan-sunucu.json` koyun
(`{"server":"uzak.firma.com:8443","pin":"<parmak izi>"}`) ve yeniden derleyin. Pakette çıkan `ProgNEXT.exe`
sunucu adresini ve parmak izini içerir; kullanıcılar hiçbir ayar yapmadan bağlanır.

Gömülü ayar yoksa her bilgisayarda `ProgNEXT.exe` → **⚙ Ayarlar**:

- **Sunucu adresi:** `uzak.firma.com:8443` (veya iç ağda `SUNUCU-ADI:8443` / `192.168.1.10:8443`)
- **Sertifika parmak izi:** kurulumda gösterilen değer (panelde Ayarlar sayfasında da yazar).

Gözetimsiz erişim için aynı pencerede **Gözetimsiz erişim → Kur…**. Toplu kurulumda (yönetici olarak):

```
ProgNEXT.exe service install --server uzak.firma.com:8443 --pin <PARMAK_IZI> --password <KALICI_PAROLA>
```

## 6. Yapılandırma dosyası

`C:\ProgramData\ProgNEXT\Sunucu\sunucu.json`

```json
{
  "listen": ":8443",
  "cert_file": "",
  "key_file": "",
  "extra_hosts": ["uzak.firma.com", "85.1.2.3"]
}
```

| Alan | Açıklama |
|---|---|
| `listen` | Dinlenecek adres/port. Değiştirirseniz güvenlik duvarı kuralı için `ProgNEXT-Sunucu-Kur.bat`'ı yeniden çalıştırın. |
| `cert_file`, `key_file` | Kendi sertifikanız (ör. Let's Encrypt / kurumsal CA). Boşsa kendinden imzalı sertifika kullanılır. |
| `extra_hosts` | Kendinden imzalı sertifikaya eklenecek alan adları/IP'ler (yalnızca **ilk** üretimde). |

Değişiklikten sonra servisi yeniden başlatın: `ProgNEXTSunucu.exe restart` veya Hizmetler konsolu.

> ⚠️ **Sertifikayı değiştirmek / silmek parmak izini değiştirir.** Bu durumda tüm istemci ve
> gözetimsiz servislerde parmak izi yeniden girilmelidir. Güvenilir bir CA sertifikası kullanılırsa
> istemcide parmak izi alanı boş bırakılabilir.

## 7. Güncelleme

### Sunucu programı
1. Yeni sürüm paketini sunucuya kopyalayın.
2. Yeni paketteki **`ProgNEXT-Sunucu-Kur.bat`**'a çift tıklayın.
   Betik kurulu sürümü algılar: servisi durdurur, programı değiştirir (eskisi `.eski` olarak saklanır),
   servisi başlatır. Başlatma başarısız olursa önceki sürüme kendiliğinden döner.
3. Veriler, kullanıcılar, sertifika ve parmak izi **değişmez**; istemcilerin bir şey yapması gerekmez.

Güncelleme sırasında açık uzak oturumlar birkaç saniyeliğine kesilir; istemciler yeniden bağlanabilir,
gözetimsiz servisler kendiliğinden yeniden bağlanır.

### İstemciler (tek tık / otomatik)
1. Panel → **Güncelleme** → paketteki `ProgNEXT-<sürüm>.pnu` → **Yükle ve yayımla**.
2. Açık ProgNEXT pencerelerinde "Yeni sürüm hazır → **Güncelle**" çıkar.
3. Gözetimsiz servisler ("otomatik kursun" açıkken) saatte bir denetleyip kendini günceller.
4. **Cihazlardaki sürümler** bölümünden ilerlemeyi izleyin.

## 8. Yedekleme

Yedeklenecek tek klasör: **`C:\ProgramData\ProgNEXT\Sunucu`**

| Dosya | İçerik |
|---|---|
| `prognext.db` (+ `-wal`, `-shm`) | Cihazlar, kullanıcılar, bağlantı kayıtları, ayarlar |
| `sunucu.crt`, `sunucu.key` | Sertifika — **kaybolursa istemcilerde parmak izi değişir** |
| `sunucu.json` | Yapılandırma |
| `guncelleme\` | Yayımlanan istemci güncelleme paketi |

Tutarlı yedek için servisi kısa süre durdurup klasörü kopyalayın:

```
"C:\Program Files\ProgNEXT Sunucu\ProgNEXTSunucu.exe" stop
robocopy "C:\ProgramData\ProgNEXT\Sunucu" "D:\Yedek\ProgNEXT" /MIR
"C:\Program Files\ProgNEXT Sunucu\ProgNEXTSunucu.exe" start
```

Başka bir sunucuya taşımak: yeni sunucuda kurulum betiğini çalıştırın, servisi durdurun, yedeği aynı
klasöre geri kopyalayın, servisi başlatın. Alan adı/IP aynı kalırsa istemcilerde değişiklik gerekmez.

## 9. Kaldırma

**`ProgNEXT-Sunucu-Kaldir.bat`** → servis ve güvenlik duvarı kuralı kaldırılır; verilerin silinip
silinmeyeceği sorulur (varsayılan: korunur).

Sorusuz (betik/uzaktan yönetim için):

```
ProgNEXT-Sunucu-Kaldir.bat /evet            veriler korunur
ProgNEXT-Sunucu-Kaldir.bat /evet /verisil   veriler de silinir
```

## 10. Sorun giderme

| Belirti | Kontrol |
|---|---|
| Panel açılmıyor | `ProgNEXTSunucu.exe bilgi` → servis "çalışıyor" mu? Günlük: `C:\ProgramData\ProgNEXT\Sunucu\sunucu.log` |
| Dışarıdan bağlanılamıyor | Modem port yönlendirmesi (8443/TCP), sunucu dışındaki güvenlik duvarları, DNS kaydı |
| İstemci "sertifika doğrulanamadı" diyor | İstemcideki parmak izi sunucununkiyle aynı mı (`bilgi` çıktısı) |
| Panel parolası unutuldu | Yönetici komut isteminde `ProgNEXTSunucu.exe reset-admin` → yeni parola `ilk-yonetici-parolasi.txt` içinde |
| Port başka programda | `sunucu.json` → `listen`, ardından `ProgNEXT-Sunucu-Kur.bat` |
| Cihaz listede çevrimdışı | İstemcide durum satırı; cihazın sunucuya 8443/TCP çıkışı açık mı |

Komut özeti (yönetici komut istemi, `C:\Program Files\ProgNEXT Sunucu\`):

```
ProgNEXTSunucu.exe bilgi          durum, sürüm, parmak izi
ProgNEXTSunucu.exe start | stop | restart
ProgNEXTSunucu.exe reset-admin    admin parolasını sıfırla
ProgNEXTSunucu.exe install        servis kur/başlat (betik bunu kullanır)
ProgNEXTSunucu.exe uninstall      servisi kaldır (veriler korunur)
```

## 11. Kişisel veriler (KVKK)
Kurulum sırasında Son Kullanıcı Lisans Sözleşmesi (`LISANS.txt`) gösterilir ve onay istenir; onay
`%ProgramData%\ProgNEXT\Sunucu\lisans-onay.txt` dosyasına yazılır. Aşağıdakiler hukuki görüş değildir;
KVKK danışmanınızla birlikte değerlendirin.

- **Ne saklanır:** Bağlanan kişinin IP adresi, bilgisayar ve kullanıcı adı, bağlantı zamanları, aktarılan dosyaların
  adı ve boyutu, hatalı bağlantı denemeleri ve panel işlemleri. Ekran görüntüsü, ses ve dosya içerikleri sunucuda
  **saklanmaz** (bağlantı uçtan uca şifrelidir).
- **Saklama süresi:** Web Console → Ayarlar → Kişisel veriler (KVKK) bölümünden seçilir (30 gün – 2 yıl, varsayılan
  1 yıl). Süresi dolan kayıtlar 6 saatte bir kendiliğinden silinir; "Süresi dolanları şimdi sil" ve "Tüm günlükleri
  sil" düğmeleri de vardır. Süreyi kurumunuzun saklama ve imha politikasına göre seçin.
- **Veri konumu:** Günlükler yalnızca bu sunucudadır. Sunucuyu Türkiye dışında (yurt dışı veri merkezi / bulut)
  çalıştırıyorsanız bu, kişisel verilerin yurt dışına aktarılması sayılır; KVKK m. 9 şartlarını sağlamanız gerekir.
  Mümkünse sunucuyu Türkiye'de barındırın.
- **Aydınlatma:** Bağlandığınız kişilere (çalışan, müşteri) bir aydınlatma metni sunmak veri sorumlusu olarak
  kurumunuzun yükümlülüğüdür. Paketteki `KVKK-AYDINLATMA-SABLONU.txt` dosyasını doldurup kullanabilirsiniz.
  ProgNEXT ve Quick Support pencerelerinde "Kişisel verileriniz hakkında bilgi" bağlantısı genel bir bilgilendirme gösterir.
- **Bağlantı ve kayıt uyarısı:** Her uzak bağlantıda bağlanılan bilgisayarın ekranının üstünde bağlanan kişiyi gösteren
  bir uyarı bandı çıkar; oturum kaydedilirken band kırmızı olur ve "Oturum kaydediliyor" yazar. Bilgisayarın başındaki
  kişi Quick Support / bağlantı panelinden kayda izin vermeyebilir.
- **Gözetimsiz erişim:** Kimse başında değilken de bağlanılabildiği için, servisi kurduğunuz bilgisayarları kullanan
  çalışanları bu durumdan önceden (aydınlatma metni, BT kullanım politikası) haberdar edin.
