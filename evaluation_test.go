package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestPaperEvaluation(t *testing.T) {
	dir := os.Getenv("MEVLESS_REPORT")
	if dir == "" {
		t.Skip("opt in with MEVLESS_REPORT")
	}
	file := func(name, header string) *os.File {
		f, err := os.Create(dir + "/" + name + ".csv")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		})
		fmt.Fprintln(f, header)
		return f
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	chain := func(n int, w uint64) *Chain {
		c := newChain(Config{1, w, uint64(2 * n), 2, n, n})
		c.Accounts[Address(pub)] = &Account{Free: ^uint64(0)}
		return c
	}
	var nonce uint64
	makeBatch := func(n int) ([]Tx, map[uint64]Key) {
		tx := make([]Tx, n)
		keys := make(map[uint64]Key, n)
		for i := range tx {
			nonce++
			payload := make([]byte, 256)
			if _, err := rand.Read(payload); err != nil {
				t.Fatal(err)
			}
			tx[i], keys[nonce] = encrypt(priv, nonce, 1+nonce%10, 287, payload)
		}
		return tx, keys
	}
	reveal := func(b Block, keys map[uint64]Key) []Reveal {
		rs := make([]Reveal, len(b.Ordering))
		for i, x := range b.Ordering {
			rs[i] = signReveal(priv, Ref{b.Height, uint64(i)}, keys[x.Nonce])
		}
		return rs
	}
	comm := file("communication", "bytes,rep,mev_order,mev_reveal,cr_order,cr_reveal")
	for _, size := range []int{128, 256, 512, 1024, 2048, 4096, 8192} {
		for rep := 1; rep <= 10; rep++ {
			data := make([]byte, size)
			var salt [32]byte
			if _, err := rand.Read(data); err != nil {
				t.Fatal(err)
			}
			if _, err := rand.Read(salt[:]); err != nil {
				t.Fatal(err)
			}
			x, k := encrypt(priv, 1, 1, uint64(size+31), data)
			r := signReveal(priv, Ref{1, 0}, k)
			// Matched signed envelopes: replace ciphertext + key hash by a salted commitment.
			commitment := sha256.Sum256(append(salt[:], data...))
			cr := struct {
				Sender                  Address
				Nonce, Prepaid, Reserve uint64
				Commitment              [32]byte
				Signature               []byte
			}{x.Sender, x.Nonce, x.Prepaid, x.Reserve, commitment, nil}
			cr.Signature = ed25519.Sign(priv, marshal(cr))
			open := struct {
				Ref
				Salt               [32]byte
				Payload, Signature []byte
			}{r.Ref, salt, data, nil}
			open.Signature = ed25519.Sign(priv, marshal(open))
			fmt.Fprintln(comm, fmt.Sprintf("%d,%d,%d,%d,%d,%d", size, rep, len(marshal(x)), len(marshal(r)), len(marshal(cr)), len(marshal(open))))
		}
	}
	costs := file("costs", "size,rep,order_ns,resolve_ns,execute_ns")
	sizes := []int{32, 128, 512, 1024, 2048}
	for rep := 0; rep <= 10; rep++ {
		for j := range sizes {
			n := sizes[(j+rep)%len(sizes)]
			c := chain(n, 8)
			tx, keys := makeBatch(n)
			c.Height = 1
			b := Block{Height: 1}
			start := time.Now()
			c.order(&b, tx)
			order := time.Since(start)
			rs := reveal(b, keys)
			c.Step(nil, nil)
			c.Height++
			z := Block{Height: 3}
			start = time.Now()
			c.resolve(&z, rs)
			resolve := time.Since(start)
			start = time.Now()
			c.execute(&z)
			exec := time.Since(start)
			if len(z.Execution) != n || z.Invalid != 0 {
				t.Fatal("batch mismatch")
			}
			fmt.Fprintf(costs, "%d,%d,%d,%d,%d\n", n, rep, order, resolve, exec)
		}
	}
	log := file("blocks", "window,mode,height,ordered,executed,latency_sum")
	for _, w := range []uint64{1, 2, 4, 8, 16} {
		for _, mode := range []string{"seq", "pipe", "full"} {
			c := chain(512, w)
			due := map[uint64][]Reveal{}
			for h := uint64(1); h <= 216; h++ {
				var tx []Tx
				var keys map[uint64]Key
				if mode != "seq" || len(c.queue) == 0 {
					tx, keys = makeBatch(512)
				}
				c.Height = h
				b := Block{Height: h}
				c.order(&b, tx)
				c.resolve(&b, due[h])
				delete(due, h)
				if len(b.Ordering) > 0 {
					due[h+2] = reveal(b, keys)
				}
				// Disable early completion without delaying authentication.
				if mode != "full" {
					for _, q := range c.queue {
						if h < q.Deadline {
							q.ReadyAt = 0
						}
					}
				}
				c.execute(&b)
				if b.Expired+b.Invalid != 0 || len(b.Ordering) != len(tx) {
					t.Fatal("unexpected outcome")
				}
				var latency uint64
				for _, r := range b.Execution {
					if r.Status != Executed {
						t.Fatal("failed")
					}
					latency += h - r.Height
				}
				fmt.Fprintf(log, "%d,%s,%d,%d,%d,%d\n", w, mode, h, len(tx), len(b.Execution), latency)
			}
			t.Log(w, mode)
		}
	}
}
