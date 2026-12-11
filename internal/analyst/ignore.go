// Package analyst — proyekt bo'yiça savolga kodni óqib javob beradigan tahlilçi (claude -p, sandbox konteyner):
// filtrlangan nusxa (sirlar kirmaydi), image, natijani tozalaş. Kod hech qaçon tahlilçidan taşqariga çiqmaydi.
package analyst

import (
	"fmt"
	"path"
	"strings"
)

// IgnoreFile — docs repo ildizidagi proyekt róyxati (gitignore kabi, proyekt papkasi ildiziga nisbatan).
const IgnoreFile = ".slensignore"

// MaxIgnoreSize — .slensignore hajmi çegarasi.
const MaxIgnoreSize = 64 << 10

// defaultPatterns — har proyektda nusxaga kirmaydi (proyekt róyxati faqat qóşadi, bularni oça olmaydi): sirlar,
// kalitlar, baza dumplari, AI sozlamalari (tokenlar bólişi mumkin), git tarixi, katta keşlar.
var defaultPatterns = []string{
	".git/", ".env", ".env.*", "*.env", ".envrc", "secrets/", ".secrets/", "secret/", "credentials*", "*.credentials",
	"*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore", "*.kdbx", "*.gpg", "*.asc", "*.ovpn",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", ".ssh/", ".gnupg/", ".aws/", ".kube/", ".docker/", ".npmrc", ".pypirc",
	".netrc", ".git-credentials", "*.tfstate", "*.tfstate.*", "auth.json", "service-account*.json",
	"*.sql.gz", "*.dump", "*.backup", "*.bak", "*.sqlite", "*.sqlite3", "*.db",
	".claude/", ".mcp.json", ".idea/", ".vscode-oss-shared/",
	"node_modules/", ".venv/", "venv/", "__pycache__/", ".gradle/", ".dart_tool/", ".next/", ".nuxt/", ".cache/",
}

// allowedNames — standart róyxatga tuşsa ham kiradigan namuna fayllar (sir emas, ózgaruvçi nomlari kórinadi).
var allowedNames = map[string]bool{".env.example": true, ".env.sample": true, ".env.dist": true, ".env.template": true}

// rule — bitta qoida: anchored — "/" bilan (ildizdan), aks holda istalgan çuqurlikdagi nom; dirOnly — "/" bilan tugagan.
type rule struct {
	segs     []string
	anchored bool
	dirOnly  bool
}

// Matcher — nusxaga kirmaydigan yóllar.
type Matcher struct{ rules []rule }

// Default — faqat standart qoidalar.
func Default() *Matcher {
	m, err := ParseIgnore("")
	if err != nil {
		panic(err) // standart qoidalar — kodda, testda tekşirilgan
	}
	return m
}

// ParseIgnore — standart qoidalar + proyekt matni. Xato qator (sintaksis) — butun fayl rad etiladi.
func ParseIgnore(text string) (*Matcher, error) {
	if len(text) > MaxIgnoreSize {
		return nil, fmt.Errorf("%s juda katta (%d bayt, kópi bilan %d)", IgnoreFile, len(text), MaxIgnoreSize)
	}
	m := &Matcher{}
	for _, p := range defaultPatterns {
		r, err := parseRule(p)
		if err != nil {
			return nil, fmt.Errorf("standart qoida %q: %w", p, err)
		}
		m.rules = append(m.rules, r)
	}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "!") {
			return nil, fmt.Errorf("%d-qator: «!» (qayta qóşiş) yóq — róyxat faqat yashiradi", i+1)
		}
		r, err := parseRule(line)
		if err != nil {
			return nil, fmt.Errorf("%d-qator: %w", i+1, err)
		}
		m.rules = append(m.rules, r)
	}
	return m, nil
}

func parseRule(p string) (rule, error) {
	r := rule{dirOnly: strings.HasSuffix(p, "/")}
	p = strings.TrimSuffix(p, "/")
	r.anchored = strings.Contains(p, "/")
	p = strings.TrimPrefix(p, "/")
	if p == "" || strings.Contains(p, "\\") {
		return r, fmt.Errorf("yaroqsiz qoida")
	}
	r.segs = strings.Split(p, "/")
	for _, s := range r.segs {
		if s == "" || s == "." || s == ".." {
			return r, fmt.Errorf("yaroqsiz qoida (bóş, . yoki .. qism)")
		}
		if s == "**" {
			continue
		}
		if _, err := path.Match(s, "x"); err != nil {
			return r, fmt.Errorf("yaroqsiz naqş %q", s)
		}
	}
	return r, nil
}

// Ignored — rel (papka ildiziga nisbatan, "/" bilan) nusxaga kirmaydimi. Papka yashirilsa — içi ham.
func (m *Matcher) Ignored(rel string, isDir bool) bool {
	if !isDir && allowedNames[path.Base(rel)] {
		return false
	}
	segs := strings.Split(rel, "/")
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			continue
		}
		if r.anchored {
			if matchSegs(r.segs, segs) {
				return true
			}
		} else if ok, _ := path.Match(r.segs[0], segs[len(segs)-1]); ok {
			return true
		}
	}
	return false
}

// matchSegs — naqş qismlari yól qismlariga ("**" — 0 yoki kóp qism).
func matchSegs(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if matchSegs(pat[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	if ok, _ := path.Match(pat[0], segs[0]); !ok {
		return false
	}
	return matchSegs(pat[1:], segs[1:])
}
