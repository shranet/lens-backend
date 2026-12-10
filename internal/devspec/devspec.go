// Package devspec — dev konteyner config i (lens-docs/38-devcontainer.md): qat'iy tuzilma, tekshiruv va undan
// yaratiladigan build fayllari (Dockerfile, sshd sozlamasi, entrypoint, env). lens (panel saqlashi) va lens dev-runner
// (lens buzilgan bo'lishi mumkin — qayta tekshiradi) bir xil qoidalarni ishlatadi. Faqat std.
//
// Erkin Dockerfile yo'q: privileged, capability, qurilma, bind mount, port, host tarmog'i — sxemada umuman yo'q, ularni
// yozib bo'lmaydi. Asosiy image — ruxsat ro'yxatidagi rasmiy Debian/Ubuntu asosli image, aniq teg (JetBrains backend
// glibc talab qiladi: alpine/musl — rad). Loyiha servislari (PG, Redis…) — loyihaning o'z compose steki (Compose —
// fayl yo'li; claude dev steki, lens-docs/38 D4).
package devspec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	// PortBase — loyiha porti: PortBase + indeks (0..MaxPortIndex).
	PortBase     = 22100
	MaxPortIndex = 99
	// IDEPortBase — brauzer IDE (code-server) porti: IDEPortBase + o'sha indeks (SSH porti bilan juft).
	IDEPortBase = 23100
	// IDEContainerPort — code-server konteyner ichida tinglaydigan port.
	IDEContainerPort = 8080
	// CodeServerImage — code-server manbasi (rasmiy image, aniq teg): /usr/lib/code-server COPY --from bilan olinadi,
	// o'z Node i bilan (glibc 2.28+, hamma ruxsat etilgan asosiy image larda ishlaydi).
	CodeServerImage = "codercom/code-server:4.145.0"
	// MaxConfigBytes — config JSON i (baza CHECK bilan bir xil).
	MaxConfigBytes = 64 << 10
	MaxApt         = 64
	MaxEnv         = 50
	MaxEnvValue    = 1024
	// DevMemoryMB, DevCPUs, DevPids — dev konteynerning o'z chegaralari (owner qarori 2026-11-16).
	DevMemoryMB = 4096
	// DevMemoryJVMMB — brauzer IDE li Java/Kotlin stekli konteyner (jdtls + kotlin-language-server ~1,4 GB; owner qarori
	// 2026-11-29, lens-docs/38 24-qaror) — DevMemory.
	DevMemoryJVMMB = 6144
	DevCPUs        = 2.0
	DevPids        = 4096
	// renderVersion — build fayllari shakli; o'zgarsa Hash ham o'zgaradi (eski image lar qayta quriladi).
	renderVersion = "1"
)

// Fayl nomlari (build konteksti) — dev-runner shu nomlar bilan yozadi.
const (
	FileDockerfile  = "Dockerfile"
	FileSSHD        = "lens-sshd.conf"
	FileEntrypoint  = "lens-entrypoint.sh"
	FileProfile     = "lens-profile.sh"
	FileEnvironment = "lens-environment"
	// AuthorizedKeysDir — dev-runner papkasi (bind, faqat o'qish; papka — fayl emas: dev-runner faylni almashtirsa
	// konteyner yangisini ko'radi, o'chirilgan kalit ishlamay qoladi); /root volume i uni almashtira olmaydi.
	AuthorizedKeysDir  = "/etc/ssh/lens_keys"
	AuthorizedKeysPath = AuthorizedKeysDir + "/authorized_keys"
	// HostKeysDir — sshd host kaliti (volume: qayta qurishda "host key changed" bo'lmasin).
	HostKeysDir = "/etc/ssh/hostkeys"
	// WorkspaceDir — loyiha papkasi.
	WorkspaceDir = "/workspace"
	// HomeDir — root uyi (volume: JetBrains backend, keshlar, tarix).
	HomeDir = "/root"
)

// ReservedVolumes — dev konteynerning volume lari.
var ReservedVolumes = []string{"home", "hostkeys"}

// DevService — compose dagi dev konteyner servisi nomi.
const DevService = "dev"

// Config — loyihaning dev konteyner config i (bazada jsonb; panel va AI taklifi shu ko'rinishda).
type Config struct {
	// Base — asosiy image: "<repo>:<teg>[@sha256:…]" (BaseRepos dan, aniq teg).
	Base string `json:"base"`
	// Go, Node — qo'shimcha toolchain versiyasi ("" — yo'q): rasmiy image dan COPY --from.
	Go   string `json:"go"`
	Node string `json:"node"`
	// Apt — qo'shimcha Debian paketlari (faqat nomlar).
	Apt []string `json:"apt"`
	// Env — dev konteyner muhiti (statik, sir emas — bazada ochiq).
	Env map[string]string `json:"env"`
	// Compose — loyiha compose fayli, loyiha papkasiga nisbatan ("lens-backend/compose.yaml"); "" — yo'q. Dev konteyner
	// shu stekning <nom>_default tarmog'iga qo'shiladi (postgres:5432 ishlaydi).
	Compose string `json:"compose"`
	// IDE — brauzer IDE (code-server, owner qarori 2026-11-22): telefon yoki planshetdan Tailscale orqali
	// http://<Tailscale IP>:<IDEPort> — parolsiz (Tailscale tarmog'i faqat owner niki). omitempty: eski config lar
	// hash i o'zgarmasin (image lar qayta qurilmasin).
	IDE bool `json:"ide,omitempty"`
}

// BaseRepos — asosiy image uchun ruxsat etilgan rasmiy (Docker Hub library) image lar: hammasi Debian yoki Ubuntu asosli.
var BaseRepos = []string{"debian", "ubuntu", "buildpack-deps", "golang", "node", "python", "php", "ruby", "rust", "eclipse-temurin"}

var (
	baseTagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	digestPattern  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	goPattern      = regexp.MustCompile(`^1\.[0-9]{1,3}\.[0-9]{1,3}$`)
	nodePattern    = regexp.MustCompile(`^[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$`)
	aptPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,62}$`)
	envKeyPattern  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	// composePattern — loyiha papkasi ichidagi nisbiy yo'l: oddiy qismlar, .yaml/.yml, ".." va yashirin qismlar yo'q.
	composePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}(/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}){0,3}\.ya?ml$`)
	digitPattern   = regexp.MustCompile(`[0-9]`)
	// deniedEnvKeys, deniedEnvPrefixes, deniedEnvSuffixes — interpretator, shell, git, ssh va toolchain ni boshqa kod
	// bajarishga majburlaydigan o'zgaruvchilar (LD_PRELOAD, BASH_ENV, GIT_SSH_COMMAND, NODE_OPTIONS, GOFLAGS=-toolexec…):
	// config (AI taklifi ham) owner ning shell va IDE sessiyalariga kod qo'sha olmasin.
	deniedEnvKeys = []string{"PATH", "HOME", "SHELL", "USER", "LOGNAME", "TERM", "MAIL", "ENV", "BASH_ENV", "PROMPT_COMMAND",
		"PS1", "PS2", "PS4", "IFS", "CDPATH", "GLOBIGNORE", "SHELLOPTS", "BASHOPTS", "HISTFILE", "INPUTRC", "EDITOR", "VISUAL", "PAGER",
		"LESSOPEN", "LESSCLOSE", "MANPAGER", "BROWSER", "GCONV_PATH", "HOSTALIASES", "LOCALDOMAIN", "RES_OPTIONS", "TMPDIR",
		"RUBYOPT", "RUBYLIB", "JAVA_TOOL_OPTIONS", "GOFLAGS", "GOTOOLCHAIN", "GOENV", "CC", "CXX", "LDFLAGS", "CFLAGS", "CGO_CFLAGS",
		"CGO_LDFLAGS", "MAKEFLAGS", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR",
		// Tarmoq va ishonch: modul/paket manbasi, proksi, sertifikatlar (review 2026-11-16) — dev konteynerdagi build
		// boshqa (zararli) manbadan yoki MITM proksi orqali paket olmasin.
		"GOPROXY", "GOSUMDB", "GONOSUMDB", "GONOPROXY", "GOINSECURE", "GOPRIVATE", "GOVCS", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY",
		"NO_PROXY", "FTP_PROXY", "CURL_CA_BUNDLE", "REQUESTS_CA_BUNDLE", "PKG_CONFIG_PATH", "WGETRC", "CURL_HOME",
		// Kutubxona/interpretator sozlamasi va toolchain yo'llari (review 2026-11-16).
		"OPENSSL_CONF", "OPENSSL_MODULES", "PHPRC", "PHP_INI_SCAN_DIR", "CLASSPATH", "GLIBC_TUNABLES", "MALLOC_CONF", "GOROOT", "GOPATH",
		"GOMODCACHE", "GOCACHE", "GOBIN", "CONFIG_SITE", "TERMINFO", "LOCPATH", "NLSPATH", "TZDIR"}
	deniedEnvPrefixes = []string{"LD_", "DYLD_", "BASH_FUNC", "GIT_", "SSH_", "PYTHON", "PERL", "NODE_", "NPM_CONFIG_", "YARN_",
		"PIP_", "UV_", "RUBY", "GEM_", "BUNDLE_", "JDK_", "_JAVA", "JAVA_", "GRADLE_", "MAVEN_", "CARGO_", "RUSTC", "RUSTFLAGS",
		"COMPOSER_", "PHP_INI", "DOCKER_", "JETBRAINS_", "IDEA_", "PYCHARM_", "REMOTE_DEV_", "LC_", "LANG", "SSL_CERT_", "NIX_"}
	deniedEnvSuffixes = []string{"_OPTIONS", "_OPTS", "_FLAGS"}
)

// EnvKeyDenied — kalit ruxsat etilmagan ro'yxatda (prefiks/qo'shimcha bilan).
func EnvKeyDenied(k string) bool {
	if slices.Contains(deniedEnvKeys, k) {
		return true
	}
	for _, p := range deniedEnvPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	for _, sfx := range deniedEnvSuffixes {
		if strings.HasSuffix(k, sfx) {
			return true
		}
	}
	return false
}

// Maydon xatolari kodlari (panel "devcontainer.field.<kod>" ni tarjima qiladi).
const (
	CodeBase     = "base"
	CodeAlpine   = "alpine"
	CodeTag      = "tag"
	CodeVersion  = "version"
	CodeApt      = "apt"
	CodeEnvKey   = "env_key"
	CodeEnvValue = "env_value"
	CodeTooMany  = "too_many"
	CodeDup      = "duplicate"
	CodeReserved = "reserved"
	CodeSize     = "size"
	CodeCompose  = "compose"
	// CodeAptUnknown — paket nomi shu asosiy image relizida yo'q (ma'lum xato nomlar — packages.go): parametrlar
	// package (yozilgan) va suggest (to'g'ri nom).
	CodeAptUnknown = "apt_unknown"
)

// FieldCodes — hamma kodlar (lens-web bilan kontrakt).
var FieldCodes = []string{CodeBase, CodeAlpine, CodeTag, CodeVersion, CodeApt, CodeEnvKey, CodeEnvValue, CodeTooMany, CodeDup,
	CodeReserved, CodeSize, CodeCompose, CodeAptUnknown}

// Issue — maydon xatosi: kod va (bo'lsa) parametrlar (masalan apt_unknown: package, suggest).
type Issue struct {
	Code   string
	Params map[string]any
}

// Errors — maydon ("config.base", "config.env") → xato. Birinchi xato maydon bo'yicha saqlanadi.
type Errors map[string]Issue

func (e Errors) Error() string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + e[k].Code
		if p, ok := e[k].Params["package"]; ok {
			parts[i] += fmt.Sprintf(" (%v → %v)", p, e[k].Params["suggest"])
		}
	}
	return "devspec: " + strings.Join(parts, ", ")
}

func (e Errors) add(field, code string) { e.addIssue(field, Issue{Code: code}) }

func (e Errors) addIssue(field string, is Issue) {
	if _, ok := e[field]; !ok {
		e[field] = is
	}
}

// ErrDecode — JSON o'qilmadi (noma'lum maydon, tur, hajm).
var ErrDecode = errors.New("devspec: config JSON yaroqsiz")

// Decode — qat'iy o'qish: noma'lum maydon (privileged, ports, volumes, services…), ortiqcha ma'lumot va MaxConfigBytes
// dan katta — xato. Natija Normalize qilingan, lekin tekshirilmagan (Validate alohida).
func Decode(raw []byte) (Config, error) {
	if len(raw) > MaxConfigBytes {
		return Config{}, ErrDecode
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("%w: %v", ErrDecode, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Config{}, ErrDecode
	}
	Normalize(&c)
	return c, nil
}

// Normalize — bo'sh joylar olib tashlanadi, nil ro'yxat va map lar bo'sh, apt tartiblanadi (bir xil config — bir xil
// hash).
func Normalize(c *Config) {
	c.Base, c.Go, c.Node, c.Compose = strings.TrimSpace(c.Base), strings.TrimSpace(c.Go), strings.TrimSpace(c.Node),
		strings.TrimSpace(c.Compose)
	apt := make([]string, 0, len(c.Apt))
	for _, p := range c.Apt {
		if p = strings.TrimSpace(p); p != "" {
			apt = append(apt, p)
		}
	}
	sort.Strings(apt)
	c.Apt = apt
	if c.Env == nil {
		c.Env = map[string]string{}
	}
}

// Validate — hamma qoidalar; xato bo'lsa Errors (maydon → kod).
func Validate(c Config) error {
	e := Errors{}
	if code := checkBase(c.Base); code != "" {
		e.add("config.base", code)
	}
	if c.Go != "" && !goPattern.MatchString(c.Go) {
		e.add("config.go", CodeVersion)
	}
	if c.Node != "" && !nodePattern.MatchString(c.Node) {
		e.add("config.node", CodeVersion)
	}
	if len(c.Apt) > MaxApt {
		e.add("config.apt", CodeTooMany)
	}
	seen := map[string]bool{}
	for _, p := range c.Apt {
		switch {
		case !aptPattern.MatchString(p):
			e.add("config.apt", CodeApt)
		case seen[p]:
			e.add("config.apt", CodeDup)
		default:
			if suggest, ok := AptSuggestion(c.Base, p); ok {
				e.addIssue("config.apt", Issue{Code: CodeAptUnknown, Params: map[string]any{"package": p, "suggest": suggest}})
			}
		}
		seen[p] = true
	}
	checkEnv(e, "config.env", c.Env)
	if c.Compose != "" && (!composePattern.MatchString(c.Compose) || slices.Contains(strings.Split(c.Compose, "/"), "..")) {
		e.add("config.compose", CodeCompose)
	}
	if raw, err := json.Marshal(c); err == nil && len(raw) > MaxConfigBytes {
		e.add("config", CodeSize)
	}
	if len(e) > 0 {
		return e
	}
	return nil
}

// checkBase — "" yoki kod: repo ruxsat ro'yxatida, teg aniq (raqamli, latest emas), alpine/musl emas.
func checkBase(ref string) string {
	ref, digest, hasDigest := strings.Cut(ref, "@")
	if hasDigest && !digestPattern.MatchString(digest) {
		return CodeTag
	}
	repo, tag, ok := strings.Cut(ref, ":")
	if !ok || !slices.Contains(BaseRepos, repo) {
		return CodeBase
	}
	return checkTag(tag)
}

// checkTag — aniq versiya: raqam bor, "latest" emas; musl (alpine) varianti — JetBrains backend ishlamaydi.
func checkTag(tag string) string {
	lower := strings.ToLower(tag)
	switch {
	case !baseTagPattern.MatchString(tag) || !digitPattern.MatchString(tag) || strings.Contains(lower, "latest"):
		return CodeTag
	case strings.Contains(lower, "alpine") || strings.Contains(lower, "musl"):
		return CodeAlpine
	}
	return ""
}

// checkEnv — kalit: katta harf/raqam/"_" va ruxsat etilmagan ro'yxatda emas (EnvKeyDenied); qiymat: chop etiladigan ASCII, qo'shtirnoq, apostrof, "\",
// "$", "`" siz (shell profili, /etc/environment va compose — hammasida qochirishsiz xavfsiz).
func checkEnv(e Errors, field string, env map[string]string) {
	if len(env) > MaxEnv {
		e.add(field, CodeTooMany)
	}
	for k, v := range env {
		switch {
		case !envKeyPattern.MatchString(k):
			e.add(field, CodeEnvKey)
		case EnvKeyDenied(k):
			e.add(field, CodeReserved)
		case !safeValue(v):
			e.add(field, CodeEnvValue)
		}
	}
}

func safeValue(v string) bool {
	if len(v) > MaxEnvValue {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c < 0x20 || c > 0x7e || strings.IndexByte("\"'\\$`", c) >= 0 {
			return false
		}
	}
	return true
}

// ideImageVersion — dev image dagi IDE qismi shakli (code-server havolasi, entrypoint dagi start sikli, port). IDE ning
// o'zi (code-server, kengaytmalar, til serverlari) — versiyali to'plamda (IDEBundleVersion): u image hash iga kirmaydi —
// IDE yangilansa image qayta qurilmaydi va konteyner qayta yaratilmaydi.
const ideImageVersion = "bundle1"

// DevMemory — dev konteyner xotira chegarasi (MB): IDE li JVM stekida DevMemoryJVMMB, qolganlarida DevMemoryMB.
func DevMemory(c Config) int {
	if c.IDE && slices.Contains(Stacks(c), StackJVM) {
		return DevMemoryJVMMB
	}
	return DevMemoryMB
}

// Hash — config va build fayllari shakli bo'yicha 12 belgili hex (dev image tegi): bir xil config — qayta qurilmaydi.
func Hash(c Config) string {
	Normalize(&c)
	raw, _ := json.Marshal(c) // map kalitlari tartiblangan — deterministik
	version := renderVersion
	if c.IDE {
		version += "+ide" + ideImageVersion
	}
	sum := sha256.Sum256(append([]byte(version+"\n"), raw...))
	return hex.EncodeToString(sum[:])[:12]
}

// Port — indeks bo'yicha port.
func Port(index int) int { return PortBase + index }

// ValidPort — agent: lens bergan port diapazonda.
func ValidPort(p int) bool { return p >= PortBase && p <= PortBase+MaxPortIndex }

// IDEPort — SSH portiga juft brauzer IDE porti (port indeksi bir xil; ish kontrakti o'zgarmaydi).
func IDEPort(sshPort int) int { return sshPort - PortBase + IDEPortBase }

// ProjectRepo — loyiha papkasining o'zi (owner 2026-11-19: bir nechta repo li loyiha — bitta umumiy dev konteyner):
// /workspace = butun loyiha papkasi. "_" repo qolipiga tushmaydi (haqiqiy repo bilan to'qnashmaydi) va URL yo'lida
// o'zgarmaydi ("." yo'l segmenti sifatida normallashib yo'qolardi). Baza CHECK lari ham shu qiymatni qabul qiladi.
const ProjectRepo = "_"

// repoPattern — repo nomi (runner qoidasi: loyiha papkasidagi git repo; baza CHECK bilan bir xil).
var repoPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)

// ValidRepo — dev konteyner birligi: loyiha repo si yoki ProjectRepo.
func ValidRepo(name string) bool { return name == ProjectRepo || repoPattern.MatchString(name) }

// GitRepo — haqiqiy repo nomi (ProjectRepo emas).
func GitRepo(name string) bool { return repoPattern.MatchString(name) }

// hostNamePattern — havolalardagi host nomi (owner 2026-11-26: "ubuntupc" — PC ning Tailscale nomi, hosts da): kichik
// harf, raqam, "-" va "."; har bo'lak harf yoki raqamdan boshlanib tugaydi.
var hostNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// ValidHostName — dev-runner sozlamasi (DEVRUNNER_PUBLIC_HOST) va hisoboti: bo'sh emas, ko'pi bilan 253 belgi, IP emas
// (manzil — hostIp da).
func ValidHostName(s string) bool {
	if s == "" || len(s) > 253 || !hostNamePattern.MatchString(s) {
		return false
	}
	_, err := netip.ParseAddr(s)
	return err != nil
}
