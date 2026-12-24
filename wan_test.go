package main

import (
	"testing"
)

func TestWANIndependentPools(t *testing.T) {
	priv, c := fixture()
	tx, k := encrypt(priv, 1, 1, 31, nil)
	nodes := make([]wanNode, 4)
	for i := range nodes {
		n := &nodes[i]
		n.id = i
		n.group = &cluster{Peers: make([]string, 4)}
		if _, err := n.process("/init", marshal(genesis{tx.Sender, c.Config})); err != nil {
			t.Fatal(err)
		}
	}
	// Only node zero sees the original submission. Only node three sees the key.
	for h := uint64(1); h <= 4; h++ {
		if h == 1 {
			if _, err := nodes[0].process("/tx", marshal([]Tx{tx})); err != nil {
				t.Fatal(err)
			}
		}
		if h == 3 {
			if _, err := nodes[3].process("/keys", marshal([]Reveal{signReveal(priv, Ref{1, 0}, k)})); err != nil {
				t.Fatal(err)
			}
		}
		i := leader(h, 4)
		v, err := nodes[i].process("/tick", marshal(h))
		if err != nil {
			t.Fatal(err)
		}
		p := v.(proposal)
		if (h == 4) != (len(p.Block.Execution) == 1) {
			t.Fatal("unexpected execution height")
		}
		for j := range nodes {
			if j == i {
				continue
			}
			if _, err := nodes[j].process("/block", marshal(p)); err != nil {
				t.Fatal(err)
			}
		}
	}
}
