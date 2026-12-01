package e2e

import (
	"context"
	"crypto/ed25519"
	"testing"
)

type pipeT struct {
	in  chan []byte
	out chan []byte
}

func (p pipeT) ReadMsg(ctx context.Context) ([]byte, error) { return <-p.in, nil }
func (p pipeT) WriteMsg(ctx context.Context, b []byte) error {
	p.out <- append([]byte{}, b...)
	return nil
}

func TestHandshakeAndProof(t *testing.T) {
	a2c := make(chan []byte, 10)
	c2a := make(chan []byte, 10)
	ct := pipeT{in: a2c, out: c2a}
	at := pipeT{in: c2a, out: a2c}
	pub, priv, _ := ed25519.GenerateKey(nil)
	ctx := context.Background()

	done := make(chan *Channel)
	go func() {
		ch, err := AgentHandshake(ctx, at, priv)
		if err != nil {
			t.Error(err)
		}
		done <- ch
	}()
	cc, err := ClientHandshake(ctx, ct, pub)
	if err != nil {
		t.Fatal(err)
	}
	ac := <-done
	if string(cc.TH) != string(ac.TH) {
		t.Fatal("transcript farklı")
	}
	for i := 0; i < 3; i++ {
		if err := cc.Send(ctx, []byte("merhaba")); err != nil {
			t.Fatal(err)
		}
		m, err := ac.Recv(ctx)
		if err != nil || string(m) != "merhaba" {
			t.Fatal("c->a", err)
		}
		ac.Send(ctx, []byte("selam"))
		m, err = cc.Recv(ctx)
		if err != nil || string(m) != "selam" {
			t.Fatal("a->c", err)
		}
	}
	salt := RandomBytes(16)
	k1 := PasswordKey("gizli", salt, 1, 1024, 1)
	k2 := PasswordKey("gizli", salt, 1, 1024, 1)
	if !ProofEqual(Proof(k1, cc.TH), Proof(k2, ac.TH)) {
		t.Fatal("kanıt eşleşmedi")
	}
	k3 := PasswordKey("yanlis", salt, 1, 1024, 1)
	if ProofEqual(Proof(k3, cc.TH), Proof(k2, ac.TH)) {
		t.Fatal("yanlış parola kabul edildi")
	}

	// Yanlış beklenen anahtar reddedilmeli
	other, _, _ := ed25519.GenerateKey(nil)
	go AgentHandshake(ctx, at, priv)
	if _, err := ClientHandshake(ctx, ct, other); err == nil {
		t.Fatal("yanlış kimlik kabul edildi")
	}
}
