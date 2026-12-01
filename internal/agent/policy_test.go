package agent

import "testing"

func TestPolicy(t *testing.T) {
	var p Policy
	p.Normalize()
	if p.PassMode != "both" || p.TempLen != 8 {
		t.Fatal("varsayılanlar")
	}
	if !p.IPAllowed("203.0.113.5") {
		t.Fatal("boş liste herkese açık olmalı")
	}
	p.IPWhitelist = []string{"10.0.0.0/8", " 192.168.1.20 ", ""}
	p.Normalize()
	for ip, want := range map[string]bool{"10.1.2.3": true, "192.168.1.20": true, "192.168.1.21": false, "bozuk": false, "::1": false} {
		if p.IPAllowed(ip) != want {
			t.Fatalf("%s: %v bekleniyordu", ip, want)
		}
	}
	if !ValidWhitelistEntry("2001:db8::/32") || ValidWhitelistEntry("10.0.0") {
		t.Fatal("girdi denetimi")
	}
	temp, perm := []Cred{{Salt: []byte{1}}}, []Cred{{Salt: []byte{2}}}
	if len(CredsFor(Policy{}, temp, perm)) != 2 || len(CredsFor(Policy{PassMode: "temp"}, temp, perm)) != 1 ||
		CredsFor(Policy{PassMode: "perm"}, temp, perm)[0].Salt[0] != 2 {
		t.Fatal("parola modu")
	}
}
