package main

import (
	"crypto/ed25519"
	"testing"
)

func TestReplicaAgreement(t *testing.T) {
	priv, c := fixture()
	tx, key := encrypt(priv, 1, 1, 31, nil)
	for _, size := range []int{4, 8, 12} {
		nodes := make([]replica, size)
		for h := uint64(1); h <= uint64(size)+1; h++ {
			r := round{Height: h, Config: c.Config, Sender: Address(priv.Public().(ed25519.PublicKey))}
			if h == 1 {
				r.New = []Tx{tx}
			}
			if h == 3 {
				r.Keys = []Reveal{signReveal(priv, Ref{1, 0}, key)}
			}
			for i := range nodes {
				if err := nodes[i].prepare(r); err != nil {
					t.Fatal(err)
				}
			}
			p := *nodes[leader(h, size)].staged
			if h == 3 {
				bad := p
				bad.Block.Execution = nil
				if nodes[0].accept(bad) == nil {
					t.Fatal("omitted execution accepted")
				}
			}
			for i := range nodes {
				if err := nodes[i].accept(p); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
