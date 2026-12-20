package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/nacl/secretbox"
)

const (
	saltSize   = 16
	nonceSize  = 24
	keySize    = 32
	argonTime  = 3
	argonMem   = 64 * 1024
	argonThreads = 4
)

var (
	ErrWrongPassphrase = errors.New("wrong passphrase")
	ErrCorrupt         = errors.New("corrupt sealed data")
)

// Box holds a passphrase-derived key used to seal and open secrets.
type Box struct {
	key  [keySize]byte
	salt []byte
}

// New creates a Box from a passphrase and optional salt.
// If salt is nil, a new random salt is generated.
func New(passphrase string, salt []byte) (*Box, error) {
	if passphrase == "" {
		return nil, errors.New("passphrase required")
	}
	if salt == nil {
		salt = make([]byte, saltSize)
		if _, err := io.ReadFull(rand.Reader, salt); err != nil {
			return nil, fmt.Errorf("generate salt: %w", err)
		}
	}
	if len(salt) != saltSize {
		return nil, fmt.Errorf("salt must be %d bytes", saltSize)
	}
	derived := argon2.IDKey([]byte(passphrase), salt, argonTime, argonMem, argonThreads, keySize)
	b := &Box{salt: append([]byte(nil), salt...)}
	copy(b.key[:], derived)
	return b, nil
}

// Salt returns the salt used for key derivation (persist this).
func (b *Box) Salt() []byte {
	return append([]byte(nil), b.salt...)
}

// SaltB64 returns the salt as base64.
func (b *Box) SaltB64() string {
	return base64.StdEncoding.EncodeToString(b.salt)
}

// ParseSalt decodes a base64 salt.
func ParseSalt(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

// Seal encrypts plaintext with the box key.
// Output format: nonce || ciphertext.
func (b *Box) Seal(plaintext []byte) ([]byte, error) {
	var nonce [nonceSize]byte
	if _, err := io.ReadFull(rand.Reader, nonce[:]); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	out := secretbox.Seal(nonce[:], plaintext, &nonce, &b.key)
	return out, nil
}

// Open decrypts data produced by Seal.
func (b *Box) Open(sealed []byte) ([]byte, error) {
	if len(sealed) < nonceSize+secretbox.Overhead {
		return nil, ErrCorrupt
	}
	var nonce [nonceSize]byte
	copy(nonce[:], sealed[:nonceSize])
	out, ok := secretbox.Open(nil, sealed[nonceSize:], &nonce, &b.key)
	if !ok {
		return nil, ErrWrongPassphrase
	}
	return out, nil
}
