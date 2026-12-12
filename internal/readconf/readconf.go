// Package readconf — db-read.conf va log-read.conf: parser (agent qöllaşda va har sörovda işlatadi), AI uçun tekşiruv
// (xato + ogohlantirişlar) va qöllanma (MCP read_conf_guide).
package readconf

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Fayllarning docs repodagi yöli va hajm çegarasi.
const (
	DBPath  = "deploy/db-read.conf"
	LogPath = "deploy/log-read.conf"
	MaxSize = 64 << 10
)

// Guide — AI uçun qöllanma (markdown).
//
//go:embed guide.md
var Guide string

var (
	// PGName — PostgreSQL nomi (baza, sxema, jadval, ustun).
	PGName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	// projectName — serverdagi loyiha nomi (/opt/<nom>, compose loyihasi); ruvex-deploy loyiha_nomi_togrimi bilan bir xil.
	projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

// SHA — matnning sha256 (hex); qöllangan holat bilan soliştiriş uçun.
func SHA(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// DB — db-read.conf. server qatori qabul qilinadi va e'tiborsiz qoladi: server — admin biriktirgani (slens bazasi).
type DB struct {
	DBs []string
	// Rules — postgresql_readonly_grants qatorlari: "db X", "hide X S T U", "open X v|m|f S N" (hide * — har baza).
	Rules  []string
	Bypass bool
}

func nameOrStar(s string) bool { return s == "*" || PGName.MatchString(s) }

// line — izohsiz maydonlar va qator raqami (böş qatorlar taşlanadi).
type line struct {
	n int
	f []string
}

func lines(text string) []line {
	var out []line
	for i, l := range strings.Split(text, "\n") {
		l, _, _ = strings.Cut(l, "#")
		if f := strings.Fields(l); len(f) > 0 {
			out = append(out, line{i + 1, f})
		}
	}
	return out
}

// ParseDB — db-read.conf (global CLAUDE.md formati; ruvex-deploy pg_ro.sh config_oqi bilan bir xil qoidalar).
func ParseDB(text string) (DB, error) {
	var c DB
	if len(text) > MaxSize {
		return c, fmt.Errorf("fayl juda katta (%d bayt, köpi bilan %d)", len(text), MaxSize)
	}
	type pending struct {
		kind string
		db   string
		rest string
	}
	var ps []pending
	for _, l := range lines(text) {
		n, f := l.n, l.f
		switch f[0] {
		case "server":
		case "bypass_rls":
			if len(f) != 1 || c.Bypass {
				return c, fmt.Errorf("%d-qator: bypass_rls — qiymatsiz, köpi bilan bitta qator", n)
			}
			c.Bypass = true
		case "db":
			if len(f) != 2 || !PGName.MatchString(f[1]) {
				return c, fmt.Errorf("%d-qator: notöğri db qatori", n)
			}
			if !slices.Contains(c.DBs, f[1]) {
				c.DBs = append(c.DBs, f[1])
			}
		case "hide":
			if len(f) != 3 {
				return c, fmt.Errorf("%d-qator: hide BAZA SXEMA.JADVAL.USTUN", n)
			}
			parts := strings.Split(f[2], ".")
			if len(parts) != 3 || !nameOrStar(f[1]) || !nameOrStar(parts[0]) || !nameOrStar(parts[1]) || !PGName.MatchString(parts[2]) {
				return c, fmt.Errorf("%d-qator: notöğri hide: %s", n, strings.Join(f, " "))
			}
			ps = append(ps, pending{"hide", f[1], strings.Join(parts, " ")})
		case "view", "matview", "foreign":
			if len(f) != 3 {
				return c, fmt.Errorf("%d-qator: %s BAZA SXEMA.NOM", n, f[0])
			}
			parts := strings.Split(f[2], ".")
			if len(parts) != 2 || !PGName.MatchString(f[1]) || !PGName.MatchString(parts[0]) || !PGName.MatchString(parts[1]) {
				return c, fmt.Errorf("%d-qator: notöğri %s: %s", n, f[0], strings.Join(f, " "))
			}
			kind := map[string]string{"view": "v", "matview": "m", "foreign": "f"}[f[0]]
			ps = append(ps, pending{"open", f[1], kind + " " + strings.Join(parts, " ")})
		default:
			return c, fmt.Errorf("%d-qator: nomaʼlum kalit söz: %s", n, f[0])
		}
	}
	if len(c.DBs) == 0 {
		return c, errors.New("birorta db qatori yöq")
	}
	for _, db := range c.DBs {
		c.Rules = append(c.Rules, "db "+db)
	}
	for _, p := range ps {
		if p.kind == "hide" && p.db == "*" {
			for _, db := range c.DBs {
				c.Rules = append(c.Rules, "hide "+db+" "+p.rest)
			}
			continue
		}
		if !slices.Contains(c.DBs, p.db) {
			return c, fmt.Errorf("%s qatoridagi baza db röyxatida yöq: %s", p.kind, p.db)
		}
		c.Rules = append(c.Rules, p.kind+" "+p.db+" "+p.rest)
	}
	return c, nil
}

// Log — log-read.conf.
type Log struct {
	Project string
	// Graylog — graylog qatorlari bölsa (böş — faqat server loglari).
	Graylog *Graylog
}

// ParseLog — log-read.conf: project NOM (majburiy), ixtiyoriy graylog_* qatorlari; server qatori qabul qilinadi va
// e'tiborsiz qoladi.
func ParseLog(text string) (Log, error) {
	var c Log
	if len(text) > MaxSize {
		return c, fmt.Errorf("fayl juda katta (%d bayt, köpi bilan %d)", len(text), MaxSize)
	}
	for _, l := range lines(text) {
		n, f := l.n, l.f
		switch {
		case f[0] == "project":
			if len(f) != 2 || c.Project != "" || !projectName.MatchString(f[1]) {
				return c, fmt.Errorf("%d-qator: notöğri project (bitta qator, nom [a-z0-9-])", n)
			}
			c.Project = f[1]
		case f[0] == "server":
		case strings.HasPrefix(f[0], "graylog"):
			if c.Graylog == nil {
				c.Graylog = &Graylog{}
			}
			if err := c.Graylog.add(f); err != nil {
				return c, fmt.Errorf("%d-qator: %w", n, err)
			}
		default:
			return c, fmt.Errorf("%d-qator: nomaʼlum kalit söz: %s", n, f[0])
		}
	}
	if c.Project == "" {
		return c, errors.New("project qatori yöq")
	}
	if c.Graylog != nil {
		if err := c.Graylog.validate(); err != nil {
			return c, err
		}
	}
	return c, nil
}

// Report — AI tekşiruvi natijasi: Error bölsa fayl qöllanmaydi; Warnings — qöllanadi, lekin körib çiqiş kerak.
type Report struct {
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Warnings []string `json:"warnings"`
	// db-read.conf
	DBs    []string `json:"dbs,omitempty"`
	Hidden []string `json:"hidden,omitempty"`
	Opened []string `json:"opened,omitempty"`
	Bypass bool     `json:"bypass_rls,omitempty"`
	// log-read.conf
	Project string   `json:"project,omitempty"`
	Graylog *Graylog `json:"graylog,omitempty"`
}

// secretHints — odatda yopiladigan ustun nomlari (birortasi ham hide da bölmasa — ogohlantiriş).
var secretHints = []string{"password", "passwd", "hash", "salt", "token", "secret", "otp", "api_key", "private"}

// CheckDB — ParseDB + ogohlantirişlar.
func CheckDB(text string) Report {
	r := Report{Warnings: []string{}}
	c, err := ParseDB(text)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.OK, r.DBs, r.Bypass = true, c.DBs, c.Bypass
	seen := map[string]int{}
	for _, l := range lines(text) {
		key := strings.Join(l.f, " ")
		if prev, ok := seen[key]; ok {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%d-qator %d-qatorni takrorlaydi: %s", l.n, prev, key))
			continue
		}
		seen[key] = l.n
		switch l.f[0] {
		case "server":
			r.Warnings = append(r.Warnings, fmt.Sprintf("%d-qator: server e'tiborsiz qoladi — slens da server proyektga panelda biriktiriladi; qatorni olib taşlang", l.n))
		case "hide":
			r.Hidden = append(r.Hidden, l.f[1]+" "+l.f[2])
		case "view", "matview", "foreign":
			r.Opened = append(r.Opened, l.f[0]+" "+l.f[1]+" "+l.f[2])
		}
	}
	if len(r.Hidden) == 0 {
		r.Warnings = append(r.Warnings, "birorta hide yöq: jadvallardagi barça ustunlar öqiladi — parol hash, token, sessiya, OTP, API kalit kabi ustunlar yopilganini tekşiring")
	} else if !slices.ContainsFunc(r.Hidden, func(h string) bool {
		return slices.ContainsFunc(secretHints, func(s string) bool { return strings.Contains(strings.ToLower(h), s) })
	}) {
		r.Warnings = append(r.Warnings, "hide larda parol/token/secret/otp kabi ustun yöq — kod va migratsiyalarda bunday ustunlar yöqligini tekşiring")
	}
	for _, o := range r.Opened {
		r.Warnings = append(r.Warnings, o+" oçiladi: u manba jadvallarni egasining huquqi bilan öqiydi — taʼrifini (manba ustunlarini) tekşiring va yopiq ustunni boşqa nom bilan çiqarsa, uni ham hide qiling")
	}
	if c.Bypass {
		r.Warnings = append(r.Warnings, "bypass_rls: deploy_readonly RLS siyosatlarini çetlab ötadi; rol server başiga bitta — şu serverdagi boşqa proyektlarga ham taʼsir qiladi. Faqat egasi rozi bölsa")
	}
	return r
}

// CheckLog — ParseLog + ogohlantirişlar; deployName — docs repodagi deploy/deploy.json project.name (böş — nomaʼlum).
func CheckLog(text, deployName string) Report {
	r := Report{Warnings: []string{}}
	c, err := ParseLog(text)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	name := c.Project
	r.OK, r.Project, r.Graylog = true, name, c.Graylog
	for _, l := range lines(text) {
		if l.f[0] == "server" {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%d-qator: server e'tiborsiz qoladi — slens da server proyektga panelda biriktiriladi; qatorni olib taşlang", l.n))
		}
	}
	if c.Graylog != nil {
		r.Warnings = append(r.Warnings, c.Graylog.warnings()...)
	}
	switch {
	case deployName == "" && c.Graylog != nil:
		r.Warnings = append(r.Warnings, "deploy/deploy.json topilmadi: Graylog dan taşqari manbalar (app, nginx, postgres) serverdagi /opt/<project> bölsagina işlaydi")
	case deployName == "":
		r.Warnings = append(r.Warnings, "deploy/deploy.json topilmadi yoki unda project.name yöq: project serverdagi /opt/<nom> va compose loyihasi nomi bilan bir xilligini qölda tekşiring")
	case deployName != name:
		r.Warnings = append(r.Warnings, fmt.Sprintf("project %q, deploy.json dagi project.name esa %q — serverdagi nom (/opt/<nom>) bilan bir xil bölişi kerak", name, deployName))
	}
	return r
}
