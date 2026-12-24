package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Each node has its own arrival order. Only the proposer selects candidates.
// Fail-stop: validation failure poisons this run; never reuse a failed chain.
type wanNode struct {
	sync.Mutex
	id     int
	group  *cluster
	c      *Chain
	sender Address
	txs    []Tx
	keys   []Reveal
	prev   [32]byte
	failed bool
}
type genesis struct {
	Sender Address
	Config Config
}
type wanResult struct {
	Proposal proposal
	Bytes    int
}

func (n *wanNode) process(path string, body []byte) (any, error) {
	n.Lock()
	defer n.Unlock()
	if n.failed {
		return nil, fmt.Errorf("aborted")
	}
	if path == "/init" && n.c == nil {
		var g genesis
		if err := json.Unmarshal(body, &g); err != nil {
			return nil, err
		}
		n.c = newChain(g.Config)
		n.sender = g.Sender
		n.c.Accounts[g.Sender] = &Account{Free: ^uint64(0)}
		return ack{}, nil
	}
	if n.c == nil {
		return nil, fmt.Errorf("uninitialized")
	}
	var b Block
	var incoming proposal
	switch path {
	case "/tx":
		var items []Tx
		if err := json.Unmarshal(body, &items); err != nil {
			return nil, err
		}
		for _, t := range items {
			if !n.c.seen[nonceID{t.Sender, t.Nonce}] {
				n.txs = append(n.txs, t)
			}
		}
		return ack{}, nil
	case "/keys":
		var items []Reveal
		if err := json.Unmarshal(body, &items); err != nil {
			return nil, err
		}
		for _, r := range items {
			if n.pending(r) {
				n.keys = append(n.keys, r)
			}
		}
		return ack{}, nil
	case "/tick":
		var h uint64
		if err := json.Unmarshal(body, &h); err != nil || h != n.c.Height+1 || leader(h, len(n.group.Peers)) != n.id {
			return nil, fmt.Errorf("unexpected leader or height")
		}
		b = n.c.Step(n.txs, n.keys)
	case "/block":
		if err := json.Unmarshal(body, &incoming); err != nil {
			return nil, err
		}
		x := incoming.Block
		if x.Height != n.c.Height+1 || leader(x.Height, len(n.group.Peers)) == n.id {
			return nil, fmt.Errorf("unexpected block")
		}
		// Step sorts in place; preserve the wire order for exact comparison.
		b = n.c.Step(append([]Tx(nil), x.Ordering...), x.Decryption)
	default:
		return nil, fmt.Errorf("unknown endpoint")
	}
	p := proposal{b, stateDigest(n.prev, b, n.c, n.sender)}
	if path == "/block" && !bytes.Equal(marshal(p), marshal(incoming)) {
		n.failed = true
		return nil, fmt.Errorf("invalid proposal at %d", b.Height)
	}
	n.prev = p.Digest
	txs := n.txs[:0]
	for _, t := range n.txs {
		if !n.c.seen[nonceID{t.Sender, t.Nonce}] {
			txs = append(txs, t)
		}
	}
	n.txs = txs
	keys := n.keys[:0]
	for _, r := range n.keys {
		if n.pending(r) {
			keys = append(keys, r)
		}
	}
	n.keys = keys
	return p, nil
}
func (n *wanNode) pending(r Reveal) bool {
	q := n.c.active[r.Height]
	return q != nil && r.Index < uint64(len(q.Entries)) && q.Entries[r.Index].Status == Pending
}
func (n *wanNode) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Authorization") != n.group.Token {
		http.Error(w, "denied", 403)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if r.URL.Path == "/tick" {
		at, e := strconv.ParseInt(r.Header.Get("X-Slot-Nanos"), 10, 64)
		wait := time.Until(time.Unix(0, at))
		if e != nil || wait > time.Minute {
			http.Error(w, "bad slot", 400)
			return
		}
		time.Sleep(wait) // Do not lock the pool while waiting for the slot.
	}
	v, err := n.process(r.URL.Path, body)
	if err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	if p, ok := v.(proposal); ok {
		if r.URL.Path == "/tick" {
			count, err := n.group.broadcast(n.id, "/block", marshal(p), p.Digest)
			if err != nil {
				http.Error(w, err.Error(), 502)
				return
			}
			v = wanResult{p, count}
		} else {
			v = ack{Digest: p.Digest}
		}
	}
	w.Write(marshal(v))
}
func wan() {
	g := &cluster{Peers: strings.Split(os.Getenv("PEERS"), ","), Token: os.Getenv("TOKEN")}
	if len(g.Peers) < 4 || g.Token == "" {
		panic("missing cluster configuration")
	}
	if os.Getenv("ROLE") == "client" {
		runWAN(g)
		return
	}
	id := envInt("NODE_ID", 0, len(g.Peers)-1)
	s := http.Server{Addr: ":8080", Handler: &wanNode{id: id, group: g}, ReadHeaderTimeout: 10 * time.Second}
	panic(s.ListenAndServe())
}
func tick(g *cluster, h uint64, at time.Time) wanResult {
	req, err := http.NewRequest("POST", g.Peers[leader(h, len(g.Peers))]+"/tick", bytes.NewReader(marshal(h)))
	if err != nil {
		panic(err)
	}
	req.Header.Set("Authorization", g.Token)
	req.Header.Set("X-Slot-Nanos", strconv.FormatInt(at.UnixNano(), 10))
	resp, err := transport.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		data, _ := io.ReadAll(resp.Body)
		panic(string(data))
	}
	var result wanResult
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		panic(err)
	}
	return result
}
