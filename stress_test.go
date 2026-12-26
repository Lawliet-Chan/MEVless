package main

import (
	"crypto/ed25519"
	"fmt"
	"math/rand"
	"os"
	"testing"
)

type stressBatch struct{ hold, done, ready, exec int }

// Heights start at 1. Last eligible block is i+1+w; omit is indexed by height.
func scheduleStress(q []stressBatch, n, w, cap, gas int, omit []bool) {
	head := 1
	for h := 1; h < len(omit); h++ {
		left := cap
		if omit[h] {
			left = 0
		}
		for i := max(1, h-w-1); i <= min(len(q)-1, h-2); i++ {
			a := &q[i]
			if a.ready > 0 {
				continue
			}
			k := min(left, n-a.hold-a.done)
			a.done += k
			left -= k
			if a.done == n || h == i+w+1 {
				a.ready = h
			}
		}
		left = gas
		for head < len(q) && q[head].ready > 0 && 2*q[head].done <= left {
			q[head].exec = h
			left -= q[head].done
			head++
		}
	}
	if head != len(q) {
		panic("undrained queue")
	}
}

func TestStressMatchesChain(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	for _, cap := range []int{3, 12} {
		c := newChain(Config{1, 4, 16, 2, 8, cap})
		c.Accounts[Address(pub)] = &Account{Free: ^uint64(0)}
		q := make([]stressBatch, 41)
		omit := make([]bool, 50)
		var pending []Reveal
		for h := 1; h < len(omit); h++ {
			omit[h] = h%7 < 2
			var tx []Tx
			var keys []Key
			if h < len(q) {
				q[h].hold = h % 3
				for j := 0; j < 8; j++ {
					x, k := encrypt(priv, uint64(h*8+j), 1, 287, make([]byte, 256))
					tx = append(tx, x)
					keys = append(keys, k)
				}
			}
			var send []Reveal
			for _, r := range pending {
				if !omit[h] && int(r.Height)+2 <= h {
					send = append(send, r)
				}
			}
			b := c.Step(tx, send)
			for _, r := range b.Execution {
				q[r.Height].exec = h
				q[r.Height].done++
			}
			var next []Reveal
			for _, r := range pending {
				if a := c.active[r.Height]; a != nil && a.Entries[r.Index].Status == Pending {
					next = append(next, r)
				}
			}
			pending = next
			for j, k := range keys {
				if j >= q[h].hold {
					pending = append(pending, signReveal(priv, Ref{uint64(h), uint64(j)}, k))
				}
			}
		}
		model := make([]stressBatch, len(q))
		for i := range q {
			model[i].hold = q[i].hold
		}
		scheduleStress(model, 8, 4, cap, 16, omit)
		for i, a := range model {
			if a.done != q[i].done || a.done > 0 && a.exec != q[i].exec {
				t.Fatal(i, a, q[i])
			}
		}
	}
}
func TestStressSweep(t *testing.T) {
	if os.Getenv("STRESS") != "1" {
		t.Skip()
	}
	const warm, total, n = 100, 10100, 512
	f, e := os.Create("report/stress/runs.csv")
	if e != nil {
		t.Fatal(e)
	}
	fmt.Fprintln(f, "kind,window,hold_pct,beta_pct,capacity,gas,seed,held,honest,executed,expired_pct,mean_delay,p95_delay,early_pct,tx_block,queue_delay")
	for seed := 1; seed <= 10; seed++ {
		rng := rand.New(rand.NewSource(int64(seed)))
		draws := make([]float64, total+40)
		for i := range draws {
			draws[i] = rng.Float64() * 100
		}
		run := func(kind string, w int, p float64, beta, cap, gas int, holds []int) {
			q := make([]stressBatch, total+1)
			for i, x := range holds {
				q[i].hold = x
			}
			omit := make([]bool, len(draws))
			for i, x := range draws {
				omit[i] = x < float64(beta)
			}
			scheduleStress(q, n, w, cap, gas, omit)
			var honest, done, sum, early, tx, wait int
			var hist [20]int
			for i, a := range q {
				if a.exec > warm && a.exec <= total {
					tx += a.done
				}
				if i <= warm {
					continue
				}
				if a.exec > i+w+1 || a.exec < i+2 || a.done > n-a.hold {
					t.Fatal(i, a)
				}
				honest += n - a.hold
				done += a.done
				sum += (a.exec - i) * a.done
				wait += (a.exec - a.ready) * a.done
				hist[a.exec-i] += a.done
				if a.ready < i+w+1 {
					early++
				}
			}
			p95, count := 0, 0
			for i, x := range hist {
				count += x
				if count*100 >= 95*done {
					p95 = i
					break
				}
			}
			if (beta == 0 && cap >= n && done != honest) || done == 0 {
				t.Fatal("conservation")
			}
			fmt.Fprintf(f, "%s,%d,%g,%d,%d,%d,%d,%d,%d,%d,%.9f,%.9f,%d,%.6f,%.6f,%.9f\n", kind, w, p, beta, cap, gas, seed, 5120000-honest, honest, done, 100*float64(honest-done)/float64(honest), float64(sum)/float64(done), p95, float64(early)/100, float64(tx)/10000, float64(wait)/float64(done))
		}
		for _, p := range []float64{0, .01, .05, .1, .2, .5, 1, 2, 5, 10} {
			rng = rand.New(rand.NewSource(int64(100 + seed)))
			holds := make([]int, total+1)
			for i := 1; i <= total; i++ {
				for j := 0; j < n; j++ {
					if rng.Float64()*100 < p {
						holds[i]++
					}
				}
			}
			for _, w := range []int{2, 4, 8, 16} {
				for _, gas := range []int{1024, 2048} {
					run("hold", w, p, 0, 4096, gas, holds)
				}
			}
		}
		for _, beta := range []int{0, 10, 20, 30, 40} {
			for _, cap := range []int{128, 256, 384, 512, 640, 768, 1024, 1536, 2048, 4096} {
				run("congestion", 8, 0, beta, cap, 1024, nil)
			}
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// One missing key, then normal full batches forever.
func TestStressImpulse(t *testing.T) {
	for _, gas := range []int{1024, 2048} {
		q := make([]stressBatch, 101)
		q[10].hold = 1
		scheduleStress(q, 512, 8, 4096, gas, make([]bool, 120))
		for i := 10; i <= 100; i++ {
			want := 9
			if gas == 2048 {
				want = max(2, 9-(i-10)+(i-10)/3)
			}
			if q[i].exec-i != want {
				t.Fatal(i, q[i])
			}
		}
	}
}
