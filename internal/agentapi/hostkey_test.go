package agentapi

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestParseHostKeys(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(nil)
	wire := func(b []byte) []byte { return append([]byte{0, 0, 0, byte(len(b))}, b...) }
	raw := append(wire([]byte("ssh-ed25519")), wire(pub)...)
	key := base64.StdEncoding.EncodeToString(raw)
	sum := sha256.Sum256(raw)
	keys, err := ParseHostKeys("\nssh-ed25519 " + key + "\n\n")
	if err != nil || len(keys) != 1 || keys[0].Fingerprint != "SHA256:"+base64.RawStdEncoding.EncodeToString(sum[:]) {
		t.Fatalf("%+v %v", keys, err)
	}
	for _, bad := range []string{"ssh-rsa " + key, "ssh-ed25519 " + key + " x", "ssh-dss AAAA", "ssh-ed25519 ***"} {
		if _, err := ParseHostKeys(bad); err == nil {
			t.Errorf("%q o'tdi", bad)
		}
	}
}
