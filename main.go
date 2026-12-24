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
	var group *cluster
	var count *int
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "wan":
			wan()
			return
		case "_worker":
			worker()
			return
		case "cluster":
			os.Args = append(os.Args[:1], os.Args[2:]...)
			count = flag.Int("nodes", 4, "number of local node processes (4–64)")
			group = &cluster{}
			flag.DurationVar(&group.PeerDelay, "peer-delay", 0, "one-way proposal and acknowledgment delay, e.g. 20ms")
			defer group.close()
		case "simulate":
			os.Args = append(os.Args[:1], os.Args[2:]...)
		}
	}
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
	if group != nil {
		if *count < 4 || *count > 64 {
			panic("nodes must be between 4 and 64")
		}
		if group.PeerDelay < 0 || group.PeerDelay > time.Second {
			panic("peer-delay must be 0 to 1s")
		}
		group.launch(*count)
	}
	submittedAt := map[uint64]time.Time{}
	var previous [32]byte
	random := rng.New(rng.NewSource(*seed))
	requests := map[uint64]request{}
	var pool []Tx
	var pending []delivery
	var nonce uint64
	if *csv {
		extra, latency := "", ""
		if group != nil {
			extra = ",nodes,proposer,round_ns,json_bytes,digest,wall_ns"
			latency = ",latency_ns"
		}
		fmt.Println("height,submitted,ordered,revealed,invalid,expired,executed,queued_tx,queued_batches,step_ns" + extra)
		fmt.Fprintln(os.Stderr, "nonce,behavior,submitted,ordered,index,final,resolved,ready,executed,status"+latency)
	}
	epoch := time.Now()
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
		var result ack
		var extra string
		var confirmed time.Time
		if group != nil {
			input := pool[len(pool)-n:]
			sent := time.Now()
			for _, t := range input {
				submittedAt[t.Nonce] = sent
			}
			result, err = group.run(round{h, c.Config, Address(pub), input, rs})
			confirmed = time.Now()
			if err != nil {
				panic(err)
			}
			extra = fmt.Sprintf(",%d,%d,%d,%d,%x", *count, leader(h, *count), confirmed.Sub(sent).Nanoseconds(), result.Payload, result.Digest)
			extra += fmt.Sprintf(",%d", confirmed.Sub(epoch).Nanoseconds())
			if !*csv {
				fmt.Printf("nodes=%d proposer=%d round=%s json_bytes=%d digest=%x\n", *count, leader(h, *count), confirmed.Sub(sent), result.Payload, result.Digest[:6])
			}
		}
		before := append([]*Batch(nil), c.queue...)
		start := time.Now()
		b := c.Step(pool, rs)
		elapsed := time.Since(start)
		if group != nil {
			previous = stateDigest(previous, b, c, Address(pub))
			if previous != result.Digest {
				panic("reference replay mismatch")
			}
		}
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
			fmt.Printf("%d,%d,%d,%d,%d,%d,%d,%d,%d,%d%s\n", h, n, len(b.Ordering), len(b.Decryption)-b.Invalid, b.Invalid, b.Expired, len(b.Execution), len(pool), len(c.queue), elapsed.Nanoseconds(), extra)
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
				latency := ""
				if group != nil {
					latency = ","
					if e.Status == Executed || e.Status == Reverted {
						latency += fmt.Sprint(confirmed.Sub(submittedAt[e.Tx.Nonce]).Nanoseconds())
					}
					delete(submittedAt, e.Tx.Nonce)
				}
				var end uint64
				if e.Status == Executed || e.Status == Reverted {
					end = h
				}
				if *csv {
					fmt.Fprintf(os.Stderr, "%d,%s,%d,%d,%d,%d,%d,%d,%d,%s%s\n", e.Tx.Nonce, req.behavior, req.submitted, q.Height, i, q.Final, e.Resolved, q.ReadyAt, end, e.Status, latency)
				}
			}
		}
	}
}
