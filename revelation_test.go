package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestRevelationCosts(t *testing.T) {
	dir := os.Getenv("MEVLESS_REPORT")
	if dir == "" {
		t.Skip("set MEVLESS_REPORT to run")
	}
	f, err := os.Create(dir + "/revelation.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := csv.NewWriter(f)
	out.Write([]string{"size", "rep", "signature_ns", "commitment_ns", "decrypt_ns"})
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sizes := []int{32, 128, 512, 1024, 2048}
	for rep := 0; rep <= 10; rep++ {
		for j := range sizes {
			n := sizes[(j+rep)%len(sizes)]
			tx := make([]Tx, n)
			rs := make([]Reveal, n)
			data := make([][256]byte, n)
			opened := make([][]byte, n)
			for i := range tx {
				if _, err := rand.Read(data[i][:]); err != nil {
					t.Fatal(err)
				}
				var k Key
				tx[i], k = encrypt(priv, uint64(i+1), 1, 287, data[i][:])
				rs[i] = signReveal(priv, Ref{1, uint64(i)}, k)
			}
			start := time.Now()
			for i, r := range rs {
				if !ed25519.Verify(tx[i].Sender[:], r.message(), r.Signature) {
					t.Fatal("signature")
				}
			}
			sig := time.Since(start)
			start = time.Now()
			for i, r := range rs {
				if sha256.Sum256(r.Key[:]) != tx[i].Commitment {
					t.Fatal("commitment")
				}
			}
			hash := time.Since(start)
			start = time.Now()
			for i, r := range rs {
				g := aead(r.Key)
				ct := tx[i].Ciphertext
				size := g.NonceSize()
				opened[i], err = g.Open(nil, ct[:size], ct[size:], tx[i].header())
				if err != nil {
					t.Fatal(err)
				}
			}
			dec := time.Since(start)
			for i := range opened {
				if !bytes.Equal(opened[i], data[i][:]) {
					t.Fatal("plaintext mismatch")
				}
			}
			out.Write([]string{fmt.Sprint(n), fmt.Sprint(rep), fmt.Sprint(sig.Nanoseconds()), fmt.Sprint(hash.Nanoseconds()), fmt.Sprint(dec.Nanoseconds())})
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		t.Fatal(err)
	}
}
