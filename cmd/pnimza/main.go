// pnimza: güncelleme imza anahtarı üretir ve güncelleme paketlerini (.pnu) imzalar.
//
//	pnimza keygen <anahtar-dosyası>                    yeni anahtar (varsa dokunmaz)
//	pnimza pubkey <anahtar-dosyası>                    açık anahtarı (hex) yazdır
//	pnimza sign <anahtar-dosyası> <sürüm> <exe> <çıktı.pnu>
//
// Özel anahtar YALNIZCA derleme makinesinde durur; sunucuya veya istemcilere kopyalanmaz.
// Kaybedilirse mevcut istemciler yeni paketleri kabul etmez (elle yeniden kurulum gerekir) — yedekleyin.
package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"prognext/internal/update"
)

func loadKey(path string) ed25519.PrivateKey {
	b, err := os.ReadFile(path)
	if err != nil {
		die("anahtar okunamadı: %v", err)
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		die("anahtar dosyası bozuk")
	}
	return ed25519.NewKeyFromSeed(seed)
}

func die(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "pnimza: "+f+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 3 {
		die("kullanım: pnimza keygen|pubkey|sign <anahtar> ...")
	}
	key := os.Args[2]
	switch os.Args[1] {
	case "keygen":
		if _, err := os.Stat(key); err == nil {
			fmt.Println(hex.EncodeToString(loadKey(key).Public().(ed25519.PublicKey)))
			return
		}
		_, priv, err := ed25519.GenerateKey(nil)
		if err != nil {
			die("%v", err)
		}
		os.MkdirAll(filepath.Dir(key), 0700)
		if err := os.WriteFile(key, []byte(hex.EncodeToString(priv.Seed())), 0600); err != nil {
			die("%v", err)
		}
		fmt.Fprintln(os.Stderr, "Yeni güncelleme imza anahtarı oluşturuldu:", key, "— YEDEKLEYİN.")
		fmt.Println(hex.EncodeToString(priv.Public().(ed25519.PublicKey)))
	case "pubkey":
		fmt.Println(hex.EncodeToString(loadKey(key).Public().(ed25519.PublicKey)))
	case "sign":
		if len(os.Args) != 6 {
			die("kullanım: pnimza sign <anahtar> <sürüm> <exe> <çıktı.pnu>")
		}
		m, err := update.Sign(loadKey(key), os.Args[3], os.Args[4], os.Args[5])
		if err != nil {
			die("%v", err)
		}
		fmt.Printf("%s imzalandı: sürüm %s, %d bayt, SHA-256 %s\n", os.Args[5], m.Version, m.Size, m.SHA256)
	default:
		die("bilinmeyen komut")
	}
}
