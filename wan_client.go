package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

func envInt(name string, min, max int) int {
	val, err := strconv.Atoi(os.Getenv(name))
	if err != nil || val < min || val > max {
		panic("invalid " + name)
	}
	return val
}

type sample struct {
	key                         Key
	sent                        time.Time
	ordered, revealed, executed uint64
	status                      Status
	latency                     int64
}

func runWAN(g *cluster) {
	blocks := envInt("BLOCKS", 1, 100000)
	rate := envInt("RATE", 1, 1000)
	window := uint64(envInt("WINDOW", 1, 100))
	period := time.Duration(envInt("SLOT_MS", 10, 60000)) * time.Millisecond
	final := uint64(envInt("FINALITY", 0, 100))
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	cfg := Config{final, window, 2000, 2, 1000, 1000}
	for i := range g.Peers {
		if _, _, err := g.post(i, "/init", marshal(genesis{Address(pub), cfg})); err != nil {
			panic(err)
		}
	}
	var deliveries sync.WaitGroup
	var clientBytes atomic.Int64
	send := func(path string, data []byte) {
		deliveries.Add(1)
		go func() {
			defer deliveries.Done()
			size, err := g.broadcast(-1, path, data, [32]byte{})
			if err != nil {
				panic(err)
			}
			clientBytes.Add(int64(size))
		}()
	}
	var samples sync.Map
	var generated atomic.Bool
	start := time.Now()
	go func() {
		var nonce uint64
		for i := 0; i < blocks; i++ {
			time.Sleep(time.Until(start.Add(time.Duration(i) * period)))
			items := make([]Tx, rate)
			for j := range items {
				nonce++
				t, k := encrypt(priv, nonce, 1, 287, make([]byte, 256))
				items[j] = t
				samples.Store(nonce, &sample{key: k, status: Pending, sent: time.Now()})
			}
			send("/tx", marshal(items))
		}
		generated.Store(true)
	}()
	batches := map[uint64][]*sample{}
	done := 0
	var slot int64
	fmt.Println("height,slot,skipped_slots,proposer,ordered,keys,expired,executed,slot_to_ack_ns,wall_ns,peer_json_bytes,digest")
	for h := uint64(1); done < blocks*rate; h++ {
		if h > uint64(blocks*3)+final+window+100 {
			panic("drain limit reached")
		}
		// Fixed grid. A slow round skips slots, never overlaps state transitions.
		next := time.Since(start).Nanoseconds()/period.Nanoseconds() + 1
		skipped := next - slot - 1
		slot = next
		begin := start.Add(time.Duration(slot) * period)
		result := tick(g, h, begin)
		now := time.Now()
		b := result.Proposal.Block
		if b.Height != h {
			panic("height mismatch")
		}
		for _, t := range b.Ordering {
			v, ok := samples.Load(t.Nonce)
			if !ok {
				panic("unknown transaction")
			}
			s := v.(*sample)
			s.ordered = h
			batches[h] = append(batches[h], s)
		}
		for _, r := range b.Decryption {
			batches[r.Height][r.Index].revealed = h
		}
		if b.Invalid != 0 {
			panic("unexpected invalid key")
		}
		for _, e := range b.Execution {
			s := batches[e.Height][e.Index]
			s.status = e.Status
			s.executed = h
			s.latency = now.Sub(s.sent).Nanoseconds()
			done++
		}
		if h > final+window {
			for _, s := range batches[h-final-window] {
				if s.revealed == 0 {
					s.status = Expired
					done++
				}
			}
		}
		if h > final {
			var keys []Reveal
			for i, s := range batches[h-final] {
				keys = append(keys, signReveal(priv, Ref{h - final, uint64(i)}, s.key))
			}
			if len(keys) > 0 {
				send("/keys", marshal(keys))
			}
		}
		fmt.Printf("%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%x\n", h, slot, skipped, leader(h, len(g.Peers)), len(b.Ordering), len(b.Decryption), b.Expired, len(b.Execution), now.Sub(begin).Nanoseconds(), now.Sub(start).Nanoseconds(), result.Bytes, result.Proposal.Digest)
	}
	for !generated.Load() {
		time.Sleep(time.Millisecond)
	}
	deliveries.Wait()
	fmt.Fprintln(os.Stderr, "nonce,submitted_ns,ordered,revealed,executed,status,latency_ns")
	for i := 1; i <= blocks*rate; i++ {
		v, _ := samples.Load(uint64(i))
		s := v.(*sample)
		fmt.Fprintf(os.Stderr, "%d,%d,%d,%d,%d,%s,%d\n", i, s.sent.Sub(start).Nanoseconds(), s.ordered, s.revealed, s.executed, s.status, s.latency)
	}
	if err := os.WriteFile("/tmp/client_bytes", []byte(fmt.Sprint(clientBytes.Load())), 0600); err != nil {
		panic(err)
	}
}
