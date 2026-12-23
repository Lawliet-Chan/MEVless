package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"sort"
)

type Config struct {
	Finality, Window, Gas, MaxTx uint64
	OrderLimit, RevealLimit      int
}
type Account struct{ Free, Locked uint64 }
type Status string

const (
	Pending  Status = "pending"
	Ready    Status = "revealed"
	Invalid  Status = "invalid"
	Expired  Status = "expired"
	Executed Status = "executed"
	Reverted Status = "reverted"
)

type Entry struct {
	Tx       Tx
	Status   Status
	Resolved uint64
	Digest   [32]byte
}
type Batch struct {
	Height, Final, Deadline, ReadyAt uint64
	Entries                          []*Entry
}
type Receipt struct {
	Ref
	Status Status
	Digest [32]byte
	Gas    uint64
}
type Block struct {
	Height           uint64
	Ordering         []Tx
	Decryption       []Reveal
	Execution        []Receipt
	Expired, Invalid int
}
type nonceID struct {
	Address
	Nonce uint64
}
type Chain struct {
	Config
	Height, Fees uint64
	Accounts     map[Address]*Account
	seen         map[nonceID]bool
	active       map[uint64]*Batch
	queue        []*Batch
}

func newChain(c Config) *Chain {
	if c.Window == 0 || c.MaxTx > c.Gas || c.OrderLimit < 1 || c.RevealLimit < 1 {
		panic("invalid config")
	}
	return &Chain{Config: c, Accounts: map[Address]*Account{}, seen: map[nonceID]bool{}, active: map[uint64]*Batch{}}
}

// Synthetic units: price = 1, verification + decryption = 1 + ciphertext bytes.
func cost(t Tx) uint64   { return 1 + uint64(len(t.Ciphertext)) }
func budget(t Tx) uint64 { return t.Reserve - cost(t) }
func (c *Chain) order(b *Block, txs []Tx) {
	sort.SliceStable(txs, func(i, j int) bool { return txs[i].Prepaid > txs[j].Prepaid })
	batch := &Batch{Height: c.Height, Final: c.Height + c.Finality, Deadline: c.Height + c.Finality + c.Window}
	left := c.Gas
	for _, t := range txs {
		if len(batch.Entries) >= c.OrderLimit {
			break
		}
		a := c.Accounts[t.Sender]
		id := nonceID{t.Sender, t.Nonce}
		if a == nil || c.seen[id] || t.Prepaid == 0 || t.Reserve < cost(t) || budget(t) > c.MaxTx || budget(t) > left || a.Free < t.Prepaid || a.Free-t.Prepaid < t.Reserve || !ed25519.Verify(t.Sender[:], t.message(), t.Signature) {
			continue
		}
		c.seen[id] = true
		left -= budget(t)
		a.Free -= t.Prepaid + t.Reserve
		a.Locked += t.Reserve
		c.Fees += t.Prepaid
		batch.Entries = append(batch.Entries, &Entry{Tx: t, Status: Pending})
		b.Ordering = append(b.Ordering, t)
	}
	if len(batch.Entries) > 0 {
		c.active[c.Height] = batch
		c.queue = append(c.queue, batch)
	}
}
func (c *Chain) settle(t Tx, charge uint64) {
	a := c.Accounts[t.Sender]
	a.Locked -= t.Reserve
	a.Free += t.Reserve - charge
	c.Fees += charge
}
func (c *Chain) resolve(b *Block, rs []Reveal) {
	for _, r := range rs {
		if len(b.Decryption) >= c.RevealLimit {
			break
		}
		q := c.active[r.Height]
		if q == nil || c.Height <= q.Final || c.Height > q.Deadline || r.Index >= uint64(len(q.Entries)) {
			continue
		}
		e := q.Entries[r.Index]
		if e.Status != Pending || !ed25519.Verify(e.Tx.Sender[:], r.message(), r.Signature) {
			continue
		}
		b.Decryption = append(b.Decryption, r)
		e.Resolved = c.Height
		data, err := decrypt(e.Tx, r.Key)
		if err != nil {
			e.Status = Invalid
			b.Invalid++
			c.settle(e.Tx, cost(e.Tx))
			continue
		}
		e.Status = Ready
		e.Digest = sha256.Sum256(data)
	}
	// The deadline block still accepts revelations.
	for _, q := range c.queue {
		if q.ReadyAt != 0 {
			continue
		}
		ready := true
		for _, e := range q.Entries {
			if e.Status != Pending {
				continue
			}
			if c.Height < q.Deadline {
				ready = false
				continue
			}
			e.Status = Expired
			e.Resolved = c.Height
			b.Expired++
			c.settle(e.Tx, 0)
		}
		if ready {
			q.ReadyAt = c.Height
		}
	}
}
func (c *Chain) execute(b *Block) {
	left := c.Gas
	for len(c.queue) > 0 {
		q := c.queue[0]
		if q.ReadyAt == 0 {
			return
		}
		var need uint64
		for _, e := range q.Entries {
			if e.Status == Ready {
				need += budget(e.Tx)
			}
		}
		if need > left {
			return
		}
		for i, e := range q.Entries {
			if e.Status != Ready {
				continue
			}
			used := uint64(1)
			e.Status = Executed
			if budget(e.Tx) < used {
				used = 0
				e.Status = Reverted
			}
			left -= used
			c.settle(e.Tx, cost(e.Tx)+used)
			b.Execution = append(b.Execution, Receipt{Ref{q.Height, uint64(i)}, e.Status, e.Digest, used})
		}
		delete(c.active, q.Height)
		c.queue[0] = nil
		c.queue = c.queue[1:]
	}
}

// Step consumes a candidate list. The caller retains unselected requests.
func (c *Chain) Step(txs []Tx, rs []Reveal) Block {
	c.Height++
	b := Block{Height: c.Height}
	c.order(&b, txs)
	c.resolve(&b, rs)
	c.execute(&b)
	return b
}
