package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"flag"
	"fmt"
	"math"
	rng "math/rand"
	"os"
	"time"
)

type request struct {
	key       Key
	submitted uint64
	behavior  string
}
type delivery struct {
	at, deadline uint64
	id           Ref
	key          Key
}

func main() {
	blocks := flag.Int("blocks", 5, "arrival blocks")
	rate := flag.Int("rate", 3, "submissions per block")
	size := flag.Int("bytes", 256, "payload bytes")
	seed := flag.Int64("seed", 1, "workload seed")
	final := flag.Uint64("finality", 1, "finality delay in blocks")
	window := flag.Uint64("window", 4, "revelation blocks")
	delay := flag.Uint64("delay", 0, "extra delivery blocks")
	capacity := flag.Int("capacity", 1000, "orders per block")
	limit := flag.Int("reveal-limit", 1000, "reveals per block")
	gas := flag.Uint64("gas", 2000, "execution units per block")
	omit := flag.Float64("omit", 0, "probability of omitting all reveals in a block")
	hold := flag.Float64("hold", 0, "withholding fraction")
	bad := flag.Float64("bad", 0, "wrong-key fraction")
	csv := flag.Bool("csv", false, "block CSV on stdout, transaction CSV on stderr")
	flag.Parse()
	if *blocks < 1 || *rate < 1 || *size < 0 || *hold < 0 || *bad < 0 || *hold+*bad > 1 || *omit < 0 || *omit > 1 || *gas < 2 || *final > 1000000 || *window > 1000000 || *delay > 1000000 {
		panic("invalid workload")
	}
	c := newChain(Config{*final, *window, *gas, 2, *capacity, *limit})
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	c.Accounts[Address(pub)] = &Account{Free: math.MaxUint64}
	random := rng.New(rng.NewSource(*seed))
	requests := map[uint64]request{}
	var pool []Tx
	var pending []delivery
	var nonce uint64
	if *csv {
		fmt.Println("height,submitted,ordered,revealed,invalid,expired,executed,queued_tx,queued_batches,step_ns")
		fmt.Fprintln(os.Stderr, "nonce,behavior,submitted,ordered,index,final,resolved,ready,executed,status")
	}
	for h := uint64(1); h <= uint64(*blocks) || len(pool) > 0 || len(c.queue) > 0; h++ {
		n := 0
		if h <= uint64(*blocks) {
			n = *rate
		}
		for i := 0; i < n; i++ {
			nonce++
			data := make([]byte, *size)
			random.Read(data)
			t, k := encrypt(priv, nonce, uint64(random.Intn(10)+1), uint64(*size)+31, data)
			behavior := "honest"
			x := random.Float64()
			if x < *hold {
				behavior = "hold"
			} else if x < *hold+*bad {
				behavior = "bad"
				k[0] ^= 1
			}
			requests[nonce] = request{k, h, behavior}
			pool = append(pool, t)
		}
		var rs []Reveal
		omitted := random.Float64() < *omit
		keep := pending[:0]
		for _, d := range pending {
			if h > d.deadline {
				continue
			}
			if h < d.at || omitted || len(rs) >= *limit {
				keep = append(keep, d)
				continue
			}
			rs = append(rs, signReveal(priv, d.id, d.key))
		}
		pending = keep
		before := append([]*Batch(nil), c.queue...)
		start := time.Now()
		b := c.Step(pool, rs)
		elapsed := time.Since(start)
		if len(pool) > 0 && len(b.Ordering) == 0 {
			panic("no admissible transaction")
		}
		// Generated requests all have the same budget and sufficient funds.
		pool = pool[len(b.Ordering):]
		for i, t := range b.Ordering {
			req := requests[t.Nonce]
			if req.behavior != "hold" {
				pending = append(pending, delivery{h + *final + 1 + *delay, h + *final + *window, Ref{h, uint64(i)}, req.key})
			}
		}
		if *csv {
			fmt.Printf("%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", h, n, len(b.Ordering), len(b.Decryption)-b.Invalid, b.Invalid, b.Expired, len(b.Execution), len(pool), len(c.queue), elapsed.Nanoseconds())
		} else {
			fmt.Printf("block=%d ordered=%d accepted_keys=%d invalid=%d expired=%d waiting=%d\n", h, len(b.Ordering), len(b.Decryption), b.Invalid, b.Expired, len(c.queue))
			for _, r := range b.Execution {
				fmt.Printf("  %s batch=%d index=%d digest=%x\n", r.Status, r.Height, r.Index, r.Digest[:6])
			}
		}
		for _, q := range before {
			if c.active[q.Height] != nil {
				break
			}
			for i, e := range q.Entries {
				req := requests[e.Tx.Nonce]
				delete(requests, e.Tx.Nonce)
				var end uint64
				if e.Status == Executed || e.Status == Reverted {
					end = h
				}
				if *csv {
					fmt.Fprintf(os.Stderr, "%d,%s,%d,%d,%d,%d,%d,%d,%d,%s\n", e.Tx.Nonce, req.behavior, req.submitted, q.Height, i, q.Final, e.Resolved, q.ReadyAt, end, e.Status)
				}
			}
		}
	}
}
