package main

import (
	"crypto/rand"
	"errors"
	"sync"

	"golang.org/x/crypto/chacha20poly1305"
)

// Vault seals individual secret blobs (saved passwords, command history) with a 32-byte key that lives
// INSIDE the password-encrypted vault file, so a copied vault keeps working on another device.
type Vault struct {
	mu   sync.RWMutex
	aead interface {
		Seal(dst, nonce, pt, ad []byte) []byte
		Open(dst, nonce, ct, ad []byte) ([]byte, error)
		NonceSize() int
	}
	KeyInFile bool
}

var errNoKey = errors.New("VAULT_LOCKED: the vault is locked")

func (v *Vault) SetKey(k []byte) error {
	a, err := chacha20poly1305.NewX(k)
	if err != nil {
		return err
	}
	v.mu.Lock()
	v.aead = a
	v.mu.Unlock()
	return nil
}

func (v *Vault) Clear() { v.mu.Lock(); v.aead = nil; v.mu.Unlock() }

func (v *Vault) Seal(plain []byte) []byte {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.aead == nil {
		return nil
	}
	n := make([]byte, v.aead.NonceSize())
	rand.Read(n)
	return v.aead.Seal(n, n, plain, []byte("secret-v1"))
}

func (v *Vault) Open(blob []byte) ([]byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.aead == nil {
		return nil, errNoKey
	}
	ns := v.aead.NonceSize()
	if len(blob) < ns {
		return nil, errors.New("secret blob too short")
	}
	return v.aead.Open(nil, blob[:ns], blob[ns:], []byte("secret-v1"))
}
