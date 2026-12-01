@echo off
rem ============================================================
rem  ProgNEXT Sunucu - kaldırma
rem  Servisi ve güvenlik duvarı kuralını kaldırır. Veriler istenirse silinir.
rem  Sorusuz kullanım:  ProgNEXT-Sunucu-Kaldir.bat /evet            (veriler korunur)
rem                     ProgNEXT-Sunucu-Kaldir.bat /evet /verisil   (veriler de silinir)
rem ============================================================
setlocal EnableExtensions
chcp 65001 >nul
title ProgNEXT Sunucu - Kaldır

net session >nul 2>&1
if errorlevel 1 (
    if "%~1"=="" (
        powershell -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
    ) else (
        powershell -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath '%~f0' -ArgumentList '%*' -Verb RunAs"
    )
    exit /b
)
set "SORUSUZ="
if /i "%~1"=="/evet" set "SORUSUZ=1"
set "VERISIL="
if /i "%~2"=="/verisil" set "VERISIL=1"

set "HEDEF=%ProgramFiles%\ProgNEXT Sunucu"
set "EXE=%HEDEF%\ProgNEXTSunucu.exe"
set "VERI=%ProgramData%\ProgNEXT\Sunucu"

echo.
echo  ProgNEXT Sunucu kaldırılacak.
echo.
if defined SORUSUZ goto :kaldir
choice /c EH /n /m "  Devam edilsin mi? [E=Evet, H=Hayır]: "
if errorlevel 2 exit /b 0

:kaldir
if exist "%EXE%" (
    "%EXE%" uninstall
) else (
    sc stop ProgNEXTSunucu >nul 2>&1
    sc delete ProgNEXTSunucu >nul 2>&1
    netsh advfirewall firewall delete rule name="ProgNEXT Sunucu" >nul 2>&1
)

echo.
echo  Veri klasörü: %VERI%
echo  (cihaz kayıtları, kullanıcılar, bağlantı kayıtları, SERTİFİKA ve güncelleme paketi)
echo  Sertifika silinirse yeniden kurulumda tüm istemcilere yeni parmak izi girilmesi gerekir.
if defined VERISIL goto :verisil
if defined SORUSUZ goto :verikoru
choice /c HE /n /m "  Veriler de SİLİNSİN mi? [H=Hayır, koru / E=Evet, sil]: "
if errorlevel 2 goto :verisil

:verikoru
echo  Veriler korundu.
goto :programsil

:verisil
rmdir /s /q "%VERI%" 2>nul
rem Üst klasör boş kaldıysa onu da kaldır
rmdir "%ProgramData%\ProgNEXT" 2>nul
echo  Veriler silindi.

:programsil
powershell -NoProfile -Command "Start-Sleep -Seconds 1"
rmdir /s /q "%HEDEF%" 2>nul
echo.
echo  Kaldırma tamamlandı.
if not defined SORUSUZ pause
