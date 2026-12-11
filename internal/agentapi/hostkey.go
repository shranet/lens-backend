package agentapi

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// hostKeyTypes — qabul qilinadigan host kalit turlari (ssh-keyscan chiqaradiganlar).
var hostKeyTypes = map[string]bool{
	"ssh-ed25519": true, "ssh-rsa": true,
	"ecdsa-sha2-nistp256": true, "ecdsa-sha2-nistp384": true, "ecdsa-sha2-nistp521": true,
}

var b64Pattern = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)

// ParseHostKey — "tur base64" (qóşimça maydonsiz) → HostKey (Fingerprint — OpenSSH SHA256:… kórinişi).
func ParseHostKey(typ, key string) (HostKey, error) {
	if !hostKeyTypes[typ] {
		return HostKey{}, fmt.Errorf("kalit turi qabul qilinmaydi: %q", typ)
	}
	if len(key) > 4096 || !b64Pattern.MatchString(key) {
		return HostKey{}, errors.New("kalit base64 emas")
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) < 4+len(typ) || string(raw[4:4+len(typ)]) != typ {
		return HostKey{}, errors.New("kalit tanasi turiga mos emas")
	}
	sum := sha256.Sum256(raw)
	return HostKey{Type: typ, Key: key, Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])}, nil
}

// ParseHostKeys — Server.HostKey matni (har qatorda "tur base64"; bóş qatorlar taşlanadi).
func ParseHostKeys(text string) ([]HostKey, error) {
	var out []HostKey
	for line := range strings.SplitSeq(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 2 {
			return nil, errors.New("host kaliti qatori: \"tur base64\"")
		}
		k, err := ParseHostKey(f[0], f[1])
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, nil
}
