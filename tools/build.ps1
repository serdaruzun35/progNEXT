# ProgNEXT derleme betiği.
# Çıktılar (dist\):
#   ProgNEXT.exe               istemci + ajan
#   ProgNEXTSunucu.exe         sunucu
#   ProgNEXT-<sürüm>.pnu       imzalı güncelleme paketi (yönetim panelinden yüklenir)
#
# Sürüm: depo kökündeki VERSION dosyası. Yeni sürüm dağıtmak için önce onu artırın.
# İmza anahtarı: %USERPROFILE%\.prognext\guncelleme-imza.key (yoksa üretilir — YEDEKLEYİN).
param([string]$Anahtar = "$env:USERPROFILE\.prognext\guncelleme-imza.key")
$ErrorActionPreference = "Stop"
$env:Path = "C:\Program Files\Go\bin;" + $env:Path
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root
$env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
New-Item -ItemType Directory -Force dist | Out-Null

$version = (Get-Content VERSION -Raw).Trim()
go build -o dist\pnimza.exe .\cmd\pnimza
if ($LASTEXITCODE -ne 0) { throw "pnimza derlenemedi" }
$pub = (& dist\pnimza.exe keygen $Anahtar).Trim()
if ($LASTEXITCODE -ne 0) { throw "imza anahtarı hazırlanamadı" }

# Ortak arayüz betikleri (ikonlar, çoklu dil) yönetim paneline de kopyalanır
Copy-Item internal\client\web\icons.js, internal\client\web\i18n.js, internal\client\web\progress-logo.png internal\server\web\ -Force
go run ./tools/ikon $version   # exe ikonu + sürüm bilgisi (.syso)
if ($LASTEXITCODE -ne 0) { throw "ikon üretilemedi" }

go vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet başarısız" }
go test ./...
if ($LASTEXITCODE -ne 0) { throw "testler başarısız" }

$ld = "-s -w -X prognext/internal/proto.Version=$version -X prognext/internal/update.PublicKeyHex=$pub"

# İsteğe bağlı: istemciye gömülecek sunucu adresi ve parmak izi (varsayilan-sunucu.json).
# Varsa kurulan istemciler hiçbir ayar yapmadan sunucuya bağlanır. Örnek: varsayilan-sunucu.ornek.json
$ldClient = ""
if (Test-Path varsayilan-sunucu.json) {
  $vs = Get-Content varsayilan-sunucu.json -Raw | ConvertFrom-Json
  if ($vs.server -notmatch '^[A-Za-z0-9.\-:\[\]]+$' -or $vs.pin -notmatch '^[A-Fa-f0-9: ]*$') { throw "varsayilan-sunucu.json geçersiz" }
  $pin = ($vs.pin -replace '[: ]', '')
  $ldClient = " -X prognext/internal/client.DefaultServer=$($vs.server) -X prognext/internal/client.DefaultPin=$pin"
  Write-Host "İstemciye gömülü sunucu: $($vs.server)"
}
go build -trimpath -ldflags "$ld$ldClient -H windowsgui" -o dist\ProgNEXT.exe .\cmd\prognext
if ($LASTEXITCODE -ne 0) { throw "ProgNEXT.exe derlenemedi" }
go build -trimpath -ldflags "$ld$ldClient -H windowsgui" -o dist\ProgNEXT-QuickSupport.exe .\cmd\quicksupport
if ($LASTEXITCODE -ne 0) { throw "ProgNEXT-QuickSupport.exe derlenemedi" }
go build -trimpath -ldflags "$ld" -o dist\ProgNEXTSunucu.exe .\cmd\server
if ($LASTEXITCODE -ne 0) { throw "ProgNEXTSunucu.exe derlenemedi" }

Get-ChildItem dist\ProgNEXT-*.pnu -ErrorAction SilentlyContinue | Remove-Item
& dist\pnimza.exe sign $Anahtar $version dist\ProgNEXT.exe "dist\ProgNEXT-$version.pnu"
if ($LASTEXITCODE -ne 0) { throw "paket imzalanamadı" }

# Sunucu dağıtım paketi: dist\ProgNEXT-Sunucu-<sürüm>\ ve .zip
$pkg = "dist\ProgNEXT-Sunucu-$version"
Get-ChildItem dist -Directory -Filter "ProgNEXT-Sunucu-*" -ErrorAction SilentlyContinue | Remove-Item -Recurse -Force
Get-ChildItem dist -Filter "ProgNEXT-Sunucu-*.zip" -ErrorAction SilentlyContinue | Remove-Item -Force
New-Item -ItemType Directory -Force $pkg | Out-Null
Copy-Item dist\ProgNEXTSunucu.exe, dist\ProgNEXT.exe, dist\ProgNEXT-QuickSupport.exe, "dist\ProgNEXT-$version.pnu" $pkg
# .bat dosyaları CRLF ve BOM'suz UTF-8 olmalı (BOM ilk satırı bozar)
$utf8 = New-Object System.Text.UTF8Encoding($false)
foreach ($f in Get-ChildItem tools\sunucu\*.bat, tools\sunucu\*.md) {
  $t = [IO.File]::ReadAllText($f.FullName) -replace "`r?`n", "`r`n"
  [IO.File]::WriteAllText((Join-Path (Resolve-Path $pkg) $f.Name), $t, $utf8)
}
# Lisans sözleşmesi (kurulum betiği gösterir ve onay ister)
[IO.File]::WriteAllText((Join-Path (Resolve-Path $pkg) "LISANS.txt"), ([IO.File]::ReadAllText("internal\lisans\LISANS-TR.txt") -replace "`r?`n", "`r`n"), $utf8)
[IO.File]::WriteAllText((Join-Path (Resolve-Path $pkg) "LICENSE-EN.txt"), ([IO.File]::ReadAllText("internal\lisans\LISANS-EN.txt") -replace "`r?`n", "`r`n"), $utf8)
[IO.File]::WriteAllText((Join-Path (Resolve-Path $pkg) "KVKK-AYDINLATMA-SABLONU.txt"), ([IO.File]::ReadAllText("internal\lisans\KVKK-AYDINLATMA-SABLONU.txt") -replace "`r?`n", "`r`n"), $utf8)
Compress-Archive -Path "$pkg\*" -DestinationPath "$pkg.zip" -Force

Write-Host "Sürüm $version, güncelleme açık anahtarı $($pub.Substring(0,16))…"
Get-ChildItem dist\*.exe, dist\*.pnu, dist\*.zip | Select-Object Name, @{n="MB";e={[math]::Round($_.Length/1MB,1)}}
