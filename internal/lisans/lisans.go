// Package lisans ProgNEXT son kullanıcı lisans sözleşmesinin (EULA) metinlerini taşır.
// Kurulumda gösterilir ve onay istenir; Türkçe metin esastır.
package lisans

import _ "embed"

//go:embed LISANS-TR.txt
var TR string

//go:embed LISANS-EN.txt
var EN string

//go:embed BILGI-TR.txt
var bilgiTR string

//go:embed BILGI-EN.txt
var bilgiEN string

// Privacy bağlanılan kişiye gösterilen "uzak bağlantıda kişisel verileriniz" bilgilendirmesi.
func Privacy(lang string) string {
	if lang == "en" {
		return bilgiEN
	}
	return bilgiTR
}

// Text dile göre metni verir ("en" dışındaki her değer Türkçe).
func Text(lang string) string {
	if lang == "en" {
		return EN
	}
	return TR
}
