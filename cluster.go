package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"
)

type cluster struct {
	Peers     []string
	PeerDelay time.Duration
	Token     string
	workers   []*exec.Cmd
}
type round struct {
	Height uint64
	Config Config
	Sender Address
	New    []Tx
	Keys   []Reveal
}
type ack struct {
	Digest  [32]byte
	Payload int
}
type proposal struct {
	Block  Block
	Digest [32]byte
}
type replica struct {
	chain  *Chain
	pool   []Tx
	sender Address
	digest [32]byte
	staged *proposal
}

// Each worker independently selects transactions and derives the complete
// expected block. A rejected proposal terminates the run; no retries or forks.
func (n *replica) prepare(r round) error {
	if n.chain == nil {
		n.chain = newChain(r.Config)
		n.sender = r.Sender
		n.chain.Accounts[n.sender] = &Account{Free: ^uint64(0)}
	}
	if n.staged != nil || n.chain.Height+1 != r.Height || n.sender != r.Sender || n.chain.Config != r.Config {
		return fmt.Errorf("unexpected round %d", r.Height)
	}
	n.pool = append(n.pool, r.New...)
	b := n.chain.Step(n.pool, r.Keys)
	// Uniform workload guarantees a prefix; reject other inputs.
	for i, t := range b.Ordering {
		if n.pool[i].Nonce != t.Nonce || t.Sender != n.sender {
			return fmt.Errorf("unexpected selection")
		}
	}
	n.pool = n.pool[len(b.Ordering):]
	p := &proposal{Block: b, Digest: stateDigest(n.digest, b, n.chain, n.sender)}
	n.staged = p
	return nil
}
func (n *replica) accept(p proposal) error {
	if n.staged == nil || p.Digest != n.staged.Digest || !bytes.Equal(marshal(p.Block), marshal(n.staged.Block)) {
		return fmt.Errorf("block mismatch at %d", p.Block.Height)
	}
	n.digest = p.Digest
	n.staged = nil
	return nil
}
func marshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// Only loopback endpoints created by this launcher are used.
var transport = &http.Client{Timeout: 2 * time.Minute, Transport: &http.Transport{DisableCompression: true}}

func (g *cluster) post(i int, path string, body []byte) (ack, int, error) {
	var a ack
	req, err := http.NewRequest("POST", g.Peers[i]+path, bytes.NewReader(body))
	if err != nil {
		return a, 0, err
	}
	req.Header.Set("Authorization", g.Token)
	// Delay only proposer-to-replica traffic, never driver control calls.
	if path == "/accept" {
		time.Sleep(g.PeerDelay)
	}
	resp, err := transport.Do(req)
	if err != nil {
		return a, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return a, 0, err
	}
	if resp.StatusCode != 200 {
		return a, 0, fmt.Errorf("node %d %s: %s", i, path, data)
	}
	if path == "/accept" {
		time.Sleep(g.PeerDelay)
	}
	err = json.Unmarshal(data, &a)
	return a, len(body) + len(data) + a.Payload, err
}
func (g *cluster) broadcast(skip int, path string, body []byte, want [32]byte) (int, error) {
	type result struct {
		size int
		err  error
	}
	ch := make(chan result, len(g.Peers))
	count := 0
	for i := range g.Peers {
		if i == skip {
			continue
		}
		count++
		go func(id int) {
			a, size, err := g.post(id, path, body)
			if err == nil && a.Digest != want {
				err = fmt.Errorf("node %d digest mismatch", id)
			}
			ch <- result{size, err}
		}(i)
	}
	total := 0
	for ; count > 0; count-- {
		v := <-ch
		if v.err != nil {
			return 0, v.err
		}
		total += v.size
	}
	return total, nil
}
func leader(h uint64, n int) int { return int((h - 1) % uint64(n)) }
func (g *cluster) run(r round) (ack, error) {
	size, err := g.broadcast(-1, "/prepare", marshal(r), [32]byte{})
	if err != nil {
		return ack{}, err
	}
	a, n, err := g.post(leader(r.Height, len(g.Peers)), "/propose", marshal(r.Height))
	a.Payload = size + n
	return a, err
}

func worker() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	fmt.Println("http://" + l.Addr().String())
	var init struct {
		Group cluster
		ID    int
	}
	if err = json.NewDecoder(os.Stdin).Decode(&init); err != nil {
		panic(err)
	}
	go func() { io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
	g := &init.Group
	var mu sync.Mutex
	var node replica
	serve := func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "POST" || req.Header.Get("Authorization") != g.Token {
			http.Error(w, "denied", 403)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		decode := json.NewDecoder(req.Body)
		var a ack
		var problem error
		switch req.URL.Path {
		case "/prepare":
			var r round
			if problem = decode.Decode(&r); problem == nil {
				problem = node.prepare(r)
			}
		case "/propose":
			var h uint64
			if problem = decode.Decode(&h); problem == nil {
				p := node.staged
				if p == nil || h != p.Block.Height || leader(h, len(g.Peers)) != init.ID {
					problem = fmt.Errorf("wrong proposer or height")
					break
				}
				a.Payload, problem = g.broadcast(init.ID, "/accept", marshal(p), p.Digest)
				if problem == nil {
					problem = node.accept(*p)
					a.Digest = node.digest
				}
			}
		case "/accept":
			var p proposal
			if problem = decode.Decode(&p); problem == nil {
				problem = node.accept(p)
				a.Digest = node.digest
			}
		default:
			http.NotFound(w, req)
			return
		}
		if problem != nil {
			http.Error(w, problem.Error(), 409)
			return
		}
		w.Write(marshal(a))
	}
	server := http.Server{Handler: http.HandlerFunc(serve), ReadHeaderTimeout: 10 * time.Second}
	if err := server.Serve(l); err != nil {
		panic(err)
	}
}
func (g *cluster) close() {
	for _, cmd := range g.workers {
		cmd.Process.Kill()
		cmd.Wait()
	}
}
func (g *cluster) launch(count int) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		panic(err)
	}
	g.Token = fmt.Sprintf("%x", secret)
	var pipes []io.WriteCloser
	for i := 0; i < count; i++ {
		cmd := exec.Command(os.Args[0], "_worker")
		cmd.Stderr = os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			panic(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			panic(err)
		}
		if err = cmd.Start(); err != nil {
			panic(err)
		}
		g.workers = append(g.workers, cmd)
		var peer string
		if _, err = fmt.Fscanln(out, &peer); err != nil {
			panic(err)
		}
		g.Peers = append(g.Peers, peer)
		pipes = append(pipes, in)
	}
	for i, in := range pipes {
		if err := json.NewEncoder(in).Encode(struct {
			Group *cluster
			ID    int
		}{g, i}); err != nil {
			panic(err)
		}

	}
}

func stateDigest(prev [32]byte, b Block, c *Chain, sender Address) (d [32]byte) {
	hash := sha256.New()
	hash.Write(prev[:])
	if err := json.NewEncoder(hash).Encode([]any{b, c.Accounts[sender], c.Fees, c.queue}); err != nil {
		panic(err)
	}
	copy(d[:], hash.Sum(nil))
	return
}
