package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

type Vault struct {
	aead cipher.AEAD
	key  []byte
}

func New(encryption, hmacKey string) (*Vault, error) {
	key, e := hex.DecodeString(encryption)
	if e != nil {
		return nil, e
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	a, e := cipher.NewGCM(b)
	return &Vault{aead: a, key: []byte(hmacKey)}, e
}
func (v *Vault) Encrypt(tenant string, b []byte) ([]byte, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, e := rand.Read(nonce); e != nil {
		return nil, e
	}
	return v.aead.Seal(nonce, nonce, b, []byte(tenant)), nil
}
func (v *Vault) Decrypt(tenant string, b []byte) ([]byte, error) {
	n := v.aead.NonceSize()
	if len(b) < n {
		return nil, errors.New("invalid_ciphertext")
	}
	return v.aead.Open(nil, b[:n], b[n:], []byte(tenant))
}
func (v *Vault) Digest(scope string, b []byte) string {
	h := hmac.New(sha256.New, v.key)
	h.Write([]byte(scope))
	h.Write([]byte{0})
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}
func (v *Vault) Sign(value any) string {
	b, _ := json.Marshal(value)
	s := base64.RawURLEncoding.EncodeToString(b)
	return s + "." + v.Digest("signed", []byte(s))
}
func (v *Vault) Verify(s string, value any) error {
	a, b, ok := strings.Cut(s, ".")
	if !ok || !hmac.Equal([]byte(b), []byte(v.Digest("signed", []byte(a)))) {
		return errors.New("invalid_signature")
	}
	raw, e := base64.RawURLEncoding.DecodeString(a)
	if e != nil {
		return e
	}
	return json.Unmarshal(raw, value)
}
