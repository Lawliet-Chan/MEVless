package main

import (
	"crypto/ed25519"
	"testing"
)

func fixture() (ed25519.PrivateKey, *Chain) {
	p := ed25519.NewKeyFromSeed(make([]byte, 32))
	c := newChain(Config{1, 4, 4, 2, 4, 4})
	c.Accounts[Address(p.Public().(ed25519.PublicKey))] = &Account{Free: 1000}
	return p, c
}
func TestPipeline(t *testing.T) {
	p, c := fixture()
	a, ka := encrypt(p, 1, 3, 31, nil)
	b, _ := encrypt(p, 2, 1, 31, nil)
	d, kd := encrypt(p, 3, 1, 31, nil)
	c.Step([]Tx{a}, nil)
	c.Step([]Tx{b}, nil)
	c.Step([]Tx{d}, nil)
	if len(c.Step(nil, []Reveal{signReveal(p, Ref{1, 0}, ka)}).Execution) != 1 {
		t.Fatal("A")
	}
	if len(c.Step(nil, []Reveal{signReveal(p, Ref{3, 0}, kd)}).Execution) != 0 {
		t.Fatal("overtaking")
	}
	c.Step(nil, nil)
	last := c.Step(nil, nil)
	if last.Expired != 1 || len(last.Execution) != 1 || last.Execution[0].Height != 3 {
		t.Fatal("deadline")
	}
	acc := c.Accounts[a.Sender]
	if acc.Locked != 0 || acc.Free+c.Fees != 1000 || c.Fees != 65 {
		t.Fatal("settlement")
	}
}
func TestOrderAndAuthentication(t *testing.T) {
	p, c := fixture()
	a, ka := encrypt(p, 1, 1, 31, nil)
	b, kb := encrypt(p, 2, 2, 31, nil)
	if c.Step([]Tx{a, b}, nil).Ordering[0].Nonce != 2 {
		t.Fatal("order")
	}
	r := signReveal(p, Ref{1, 1}, ka)
	if len(c.Step(nil, []Reveal{r}).Decryption) != 0 {
		t.Fatal("early")
	}
	forged := signReveal(p, Ref{1, 0}, kb)
	forged.Signature[0] ^= 1
	if len(c.Step(nil, []Reveal{forged, r, r}).Decryption) != 1 {
		t.Fatal("duplicate or forged")
	}
	c.Step(nil, nil)
	c.Step(nil, nil)
	z := c.Step(nil, []Reveal{signReveal(p, Ref{1, 0}, kb)})
	if len(z.Execution) != 2 || z.Execution[0].Index != 0 || z.Execution[1].Index != 1 || z.Expired != 0 {
		t.Fatal("execution order")
	}
}
func TestBadKey(t *testing.T) {
	p, c := fixture()
	a, k := encrypt(p, 1, 1, 31, nil)
	k[0] ^= 1
	c.Step([]Tx{a}, nil)
	c.Step(nil, nil)
	z := c.Step(nil, []Reveal{signReveal(p, Ref{1, 0}, k)})
	if z.Invalid != 1 || len(z.Execution) != 0 || c.Fees != 30 || c.Accounts[a.Sender].Locked != 0 {
		t.Fatal("invalid settlement")
	}
}
func BenchmarkCrypto(b *testing.B) {
	p, _ := fixture()
	data := make([]byte, 256)
	tx, k := encrypt(p, 1, 1, 300, data)
	b.Run("EncryptAndSign", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			encrypt(p, uint64(i), 1, 300, data)
		}
	})
	b.Run("Verify", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if !ed25519.Verify(tx.Sender[:], tx.message(), tx.Signature) {
				b.Fatal("verify")
			}
		}
	})
	b.Run("Open", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := decrypt(tx, k); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestSameBlockRefunds(t *testing.T) {
	for _, mode := range []string{"execution", "expiration"} {
		t.Run(mode, func(t *testing.T) {
			p, c := fixture()
			old, key := encrypt(p, 1, 1, 31, nil)
			next, _ := encrypt(p, 2, 1, 31, nil)
			acc := c.Accounts[old.Sender]
			acc.Free = 63 // Only 31 remains until the old reserve is settled.
			c.Step([]Tx{old}, nil)
			c.Step(nil, nil)
			var reveals []Reveal
			if mode == "execution" {
				reveals = []Reveal{signReveal(p, Ref{1, 0}, key)}
			} else {
				for c.Height+1 < c.queue[0].Deadline {
					c.Step(nil, nil)
				}
			}
			b := c.Step([]Tx{next}, reveals)
			if len(b.Ordering) != 1 || acc.Locked != 31 || acc.Free+acc.Locked+c.Fees != 63 {
				t.Fatalf("refund not applied before admission: %+v", acc)
			}
		})
	}
}
