package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

type Address [32]byte
type Key [32]byte
type Ref struct{ Height, Index uint64 }
type Tx struct {
	Sender                  Address
	Nonce, Prepaid, Reserve uint64
	Commitment              [32]byte
	Ciphertext              []byte
	Signature               []byte
}
type Reveal struct {
	Ref
	Key       Key
	Signature []byte
}

func nums(v ...uint64) []byte {
	var b []byte
	for _, n := range v {
		b = binary.BigEndian.AppendUint64(b, n)
	}
	return b
}
func (t Tx) header() []byte {
	b := append([]byte("mevless/tx/v1"), t.Sender[:]...)
	b = append(b, nums(t.Nonce, t.Prepaid, t.Reserve)...)
	return append(b, t.Commitment[:]...)
}
func (t Tx) message() []byte { return append(t.header(), t.Ciphertext...) }
func (r Reveal) message() []byte {
	b := append([]byte("mevless/reveal/v1"), nums(r.Height, r.Index)...)
	return append(b, r.Key[:]...)
}
func aead(k Key) cipher.AEAD {
	c, err := aes.NewCipher(k[:])
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCM(c)
	if err != nil {
		panic(err)
	}
	return g
}
func encrypt(priv ed25519.PrivateKey, nonce, fp, fr uint64, data []byte) (Tx, Key) {
	var k Key
	if _, err := rand.Read(k[:]); err != nil {
		panic(err)
	}
	t := Tx{Sender: Address(priv.Public().(ed25519.PublicKey)), Nonce: nonce, Prepaid: fp, Reserve: fr, Commitment: sha256.Sum256(k[:])}
	g := aead(k)
	iv := make([]byte, g.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		panic(err)
	}
	t.Ciphertext = g.Seal(iv, iv, data, t.header())
	t.Signature = ed25519.Sign(priv, t.message())
	return t, k
}
func signReveal(priv ed25519.PrivateKey, id Ref, k Key) Reveal {
	r := Reveal{id, k, nil}
	r.Signature = ed25519.Sign(priv, r.message())
	return r
}
func decrypt(t Tx, k Key) ([]byte, error) {
	g := aead(k)
	n := g.NonceSize()
	if sha256.Sum256(k[:]) != t.Commitment || len(t.Ciphertext) < n {
		return nil, errors.New("invalid key or ciphertext")
	}
	return g.Open(nil, t.Ciphertext[:n], t.Ciphertext[n:], t.header())
}
