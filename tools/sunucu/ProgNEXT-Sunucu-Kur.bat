@echo off
rem ============================================================
rem  ProgNEXT Sunucu - tek tikla kurulum ve guncelleme
rem  Bu dosyayi ProgNEXTSunucu.exe ile ayni klasorde cift tiklayin.
rem  - Kurulu degilse: kurar, guvenlik duvarini acar, servisi baslatir.
rem  - Kuruluysa: servisi durdurur, programi yeni surumle degistirir, baslatir.
rem  Veriler (cihazlar, kullanicilar, sertifika) korunur:
rem    %ProgramData%\ProgNEXT\Sunucu
rem ============================================================
setlocal EnableExtensions
chcp 65001 >nul
title ProgNEXT Sunucu - Kurulum / Güncelleme

rem --- Yönetici yetkisi yoksa UAC ile kendini yeniden başlat ---
net session >nul 2>&1
if errorlevel 1 (
    echo Yönetici izni isteniyor...
    powershell -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    exit /b
)

set "SVC=ProgNEXTSunucu"
set "KAYNAK=%~dp0ProgNEXTSunucu.exe"
set "HEDEF=%ProgramFiles%\ProgNEXT Sunucu"
set "EXE=%HEDEF%\ProgNEXTSunucu.exe"

echo.
echo  =====================================================
echo    ProgNEXT Sunucu - Kurulum / Güncelleme
echo  =====================================================
echo.

if not exist "%KAYNAK%" (
    echo [HATA] ProgNEXTSunucu.exe bu klasörde bulunamadı:
    echo        %~dp0
    echo        Bu .bat dosyasını ProgNEXTSunucu.exe ile aynı klasöre koyun.
    goto :son_hata
)

rem --- Lisans sözleşmesi: okunur ve onaylanmadan kurulmaz ---
set "LISANS=%~dp0LISANS.txt"
if not exist "%LISANS%" (
    echo [HATA] Lisans sözleşmesi ^(LISANS.txt^) bu klasörde bulunamadı.
    goto :son_hata
)
echo Lisans sözleşmesi Not Defteri'nde açılıyor. Okuyup Not Defteri'ni kapatın.
notepad "%LISANS%"
echo.
choice /C EH /N /M "ProgNEXT Son Kullanıcı Lisans Sözleşmesi'ni okudum ve kabul ediyorum (E = Evet, H = Hayır): "
if errorlevel 2 (
    echo.
    echo Lisans sözleşmesi kabul edilmedi; kurulum yapılmadı.
    goto :son_hata
)
if not exist "%ProgramData%\ProgNEXT\Sunucu" mkdir "%ProgramData%\ProgNEXT\Sunucu"
>>"%ProgramData%\ProgNEXT\Sunucu\lisans-onay.txt" echo %DATE% %TIME% - %USERDOMAIN%\%USERNAME% - %COMPUTERNAME% - ProgNEXT EULA kabul edildi
echo.

rem --- Mevcut servis var mı, hangi exe'yi kullanıyor? ---
set "ESKI_EXE="
for /f "tokens=1,*" %%A in ('sc qc %SVC% 2^>nul ^| findstr /c:"BINARY_PATH_NAME"') do set "ESKI_EXE=%%B"
if defined ESKI_EXE (
    set "ESKI_EXE=%ESKI_EXE:~2%"
)
if defined ESKI_EXE set ESKI_EXE=%ESKI_EXE:"=%

if defined ESKI_EXE (
    echo Kurulu sürüm bulundu: %ESKI_EXE%
    echo Mod: GÜNCELLEME
    echo.
    echo [1/4] Servis durduruluyor...
    powershell -NoProfile -Command "Stop-Service '%SVC%' -Force -ErrorAction SilentlyContinue; try { (Get-Service '%SVC%').WaitForStatus('Stopped','00:00:30') } catch { exit 1 }"
    if errorlevel 1 (
        echo [HATA] Servis 30 saniyede durmadı. Hizmetler'den kontrol edip tekrar deneyin.
        goto :son_hata
    )
    rem Eski kurulum başka klasördeyse kaydı kaldır, Program Files'tan yeniden kur
    if /i not "%ESKI_EXE%"=="%EXE%" (
        echo       Eski kurulum farklı klasörde; servis kaydı Program Files'a taşınıyor.
        "%ESKI_EXE%" uninstall >nul 2>&1
    )
) else (
    echo Mod: YENİ KURULUM
    echo.
    echo [1/4] Önceki kurulum yok.
)

echo [2/4] Program kopyalanıyor: %HEDEF%
if not exist "%HEDEF%" mkdir "%HEDEF%"
if /i "%~dp0"=="%HEDEF%\" (
    echo       Kaynak ve hedef aynı klasör, kopyalama atlandı.
) else (
    if exist "%EXE%" (
        if exist "%EXE%.eski" del /f /q "%EXE%.eski" >nul 2>&1
        move /y "%EXE%" "%EXE%.eski" >nul
    )
    copy /y "%KAYNAK%" "%EXE%" >nul
    if errorlevel 1 (
        echo [HATA] Program kopyalanamadı. Önceki sürüm geri yükleniyor.
        if exist "%EXE%.eski" move /y "%EXE%.eski" "%EXE%" >nul
        "%EXE%" install >nul 2>&1
        goto :son_hata
    )
)

echo [3/4] Servis kuruluyor / başlatılıyor (güvenlik duvarı 8443/TCP)...
"%EXE%" install
if errorlevel 1 (
    echo [HATA] Servis başlatılamadı. Günlük: %ProgramData%\ProgNEXT\Sunucu\sunucu.log
    if exist "%EXE%.eski" (
        echo        Önceki sürüme dönülüyor...
        move /y "%EXE%.eski" "%EXE%" >nul
        "%EXE%" install >nul 2>&1
    )
    goto :son_hata
)

echo [4/4] Servisin hazır olması bekleniyor...
powershell -NoProfile -Command "Start-Sleep -Seconds 3"

echo.
echo  -----------------------------------------------------
"%EXE%" bilgi
echo  -----------------------------------------------------
echo.
echo  Yönetim paneli : https://%COMPUTERNAME%:8443   (port sunucu.json'daki "listen" değeridir)
echo  Bu sunucuda    : https://localhost:8443
echo.
echo  İstemcilerde (ProgNEXT.exe ^> Ayarlar) sunucu adresi ve yukarıdaki
echo  parmak izi girilir. Ayrıntılar: SUNUCU-KURULUM.md
echo.
echo  TAMAMLANDI.
echo.
pause
exit /b 0

:son_hata
echo.
echo  İşlem tamamlanamadı.
echo.
pause
exit /b 1
