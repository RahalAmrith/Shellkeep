package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

func main() {
	mk := make([]byte, 32)
	rand.Read(mk)
	salt := make([]byte, 16)
	rand.Read(salt)
	t := time.Now()
	kek := argon2.IDKey([]byte("correct horse"), salt, 3, 64*1024, 4, 32)
	fmt.Println("argon2id t=3 m=64MiB p=4:", time.Since(t).Round(time.Millisecond))
	aead, _ := chacha20poly1305.NewX(kek)
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	ct := aead.Seal(nil, nonce, mk, []byte("keystore-v1"))
	got, err := aead.Open(nil, nonce, ct, []byte("keystore-v1"))
	fmt.Println("unwrap ok:", err == nil && bytes.Equal(got, mk), "wrapped len:", len(ct))
	bad := argon2.IDKey([]byte("wrong"), salt, 3, 64*1024, 4, 32)
	a2, _ := chacha20poly1305.NewX(bad)
	_, err = a2.Open(nil, nonce, ct, []byte("keystore-v1"))
	fmt.Println("wrong passphrase rejected:", err != nil)
}
