package secure

import (
	"strings"
	"testing"
)

func TestTenantBoundEncryptionAndSignedScope(t *testing.T) {
	v, e := New(strings.Repeat("01", 32), strings.Repeat("x", 32))
	if e != nil {
		t.Fatal(e)
	}
	cipher, e := v.Encrypt("a", []byte("private input"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = v.Decrypt("b", cipher); e == nil {
		t.Fatal("cross tenant decryption")
	}
	cipher[len(cipher)-1] ^= 1
	if _, e = v.Decrypt("a", cipher); e == nil {
		t.Fatal("tampering accepted")
	}
	token := v.Sign(map[string]string{"tenant": "a"})
	var out map[string]string
	if e = v.Verify(token, &out); e != nil || out["tenant"] != "a" {
		t.Fatal(e)
	}
	if e = v.Verify(token+"0", &out); e == nil {
		t.Fatal("signature tampering accepted")
	}
}
