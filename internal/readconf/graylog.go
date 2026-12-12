package readconf

// log-read.conf dagi graylog qatorlari: qaysi Graylog va stream lar öqiladi, qaysi maydonlar AI ga qaytadi. Röyxatda
// yöq maydon taşlanadi (oq röyxat), hide — qiymat ***(uzunlik) bilan almaşadi, hide_if — şartlar bajarilgan xabarda.

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Graylog qatorlari çegaralari.
const (
	GraylogMaxURLs    = 2
	GraylogMaxStreams = 10
	GraylogMaxFields  = 200
	GraylogMaxHideIf  = 50
	GraylogMaxConds   = 5
)

// GraylogMessage — Graylog ning asosiy matn maydoni: u uçun qaror (open yoki hide) majburiy.
const GraylogMessage = "message"

var (
	graylogStream = regexp.MustCompile(`^[0-9a-f]{24}$`)
	graylogField  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$`)
	// graylogValue — hide_if şarti qiymati: böşliqsiz, köriladigan ASCII (aniq tenglik bilan soliştiriladi).
	graylogValue = regexp.MustCompile(`^[\x21-\x7e]{1,200}$`)
	// graylogRisky — open da tursa ogohlantiriladigan nom qismlari (SMS matni, sirlar).
	graylogRisky = []string{"text", "body", "content", "payload", "password", "passwd", "pwd", "token", "secret",
		"otp", "pin", "cookie", "authorization", "session", "key", "card"}
)

// Graylog — log-read.conf dagi graylog qatorlari.
type Graylog struct {
	URLs    []string `json:"urls"`
	Streams []string `json:"streams"`
	Open    []string `json:"open"`
	Hide    []string `json:"hide"`
	HideIf  []HideIf `json:"hide_if,omitempty"`
}

// HideIf — When dagi hamma şart bajarilgan xabarda Field yaşiriladi.
type HideIf struct {
	Field string `json:"field"`
	When  []Cond `json:"when"`
}

// Cond — maydon=qiymat (aniq tenglik).
type Cond struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// add — bitta graylog* qatori (f[0] — kalit söz).
func (g *Graylog) add(f []string) error {
	switch f[0] {
	case "graylog":
		if g.URLs != nil || len(f) < 2 || len(f) > 1+GraylogMaxURLs {
			return fmt.Errorf("graylog URL [URL] — bitta qator, 1–%d manzil", GraylogMaxURLs)
		}
		for _, s := range f[1:] {
			u, err := graylogURL(s)
			if err != nil {
				return err
			}
			g.URLs = append(g.URLs, u)
		}
	case "graylog_stream":
		if len(f) < 2 {
			return errors.New("graylog_stream ID [ID...]")
		}
		for _, s := range f[1:] {
			if !graylogStream.MatchString(s) {
				return fmt.Errorf("stream id 24 ta hex belgi (kiçik harf): %s", s)
			}
			if !slices.Contains(g.Streams, s) {
				g.Streams = append(g.Streams, s)
			}
		}
	case "graylog_open", "graylog_hide":
		if len(f) < 2 {
			return fmt.Errorf("%s MAYDON [MAYDON...]", f[0])
		}
		list := &g.Open
		if f[0] == "graylog_hide" {
			list = &g.Hide
		}
		for _, s := range f[1:] {
			if err := checkGraylogField(s); err != nil {
				return err
			}
			if !slices.Contains(*list, s) {
				*list = append(*list, s)
			}
		}
	case "graylog_hide_if":
		if len(f) < 3 || len(f) > 2+GraylogMaxConds {
			return fmt.Errorf("graylog_hide_if MAYDON ŞART=QIYMAT [ŞART=QIYMAT...] (1–%d şart)", GraylogMaxConds)
		}
		if err := checkGraylogField(f[1]); err != nil {
			return err
		}
		h := HideIf{Field: f[1]}
		for _, s := range f[2:] {
			k, v, ok := strings.Cut(s, "=")
			if !ok {
				return fmt.Errorf("şart MAYDON=QIYMAT körinişida: %s", s)
			}
			if err := checkGraylogField(k); err != nil {
				return err
			}
			if !graylogValue.MatchString(v) {
				return fmt.Errorf("şart qiymati 1–200 ta böşliqsiz ASCII belgi: %s", s)
			}
			h.When = append(h.When, Cond{k, v})
		}
		g.HideIf = append(g.HideIf, h)
	default:
		return fmt.Errorf("nomaʼlum kalit söz: %s", f[0])
	}
	return nil
}

// graylogURL — faqat http(s)://<ïçki IPv4>:port (yöl, login, sörov qismisiz); qaytadi — normal körinişi.
func graylogURL(s string) (string, error) {
	bad := fmt.Errorf("graylog manzili http(s)://<ïçki tarmoq IPv4>:PORT körinişida bölişi kerak: %s", s)
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", bad
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", bad
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return "", bad
	}
	return u.Scheme + "://" + u.Host, nil
}

// checkGraylogField — maydon nomi; Graylog ning ïçki maydonlari (gl2_*, streams) heç qaçon qaytmaydi.
func checkGraylogField(s string) error {
	if !graylogField.MatchString(s) {
		return fmt.Errorf("maydon nomi [A-Za-z0-9_.-], 100 belgigaça: %s", s)
	}
	if strings.HasPrefix(s, "gl2_") || s == "streams" {
		return fmt.Errorf("%s — Graylog ning ïçki maydoni, u doim taşlanadi; röyxatdan olib taşlang", s)
	}
	return nil
}

// validate — qatorlar orasidagi qoidalar (fayl oxirida).
func (g *Graylog) validate() error {
	switch {
	case g.URLs == nil:
		return errors.New("graylog_* qatorlari bor, lekin graylog URL qatori yöq")
	case len(g.Streams) == 0:
		return errors.New("graylog_stream qatori yöq: qaysi stream öqilişi aniq yozilişi kerak")
	case len(g.Streams) > GraylogMaxStreams:
		return fmt.Errorf("stream lar köpi bilan %d ta", GraylogMaxStreams)
	case len(g.Open) == 0:
		return errors.New("graylog_open qatori yöq: kamida bitta oçiq maydon kerak")
	case len(g.Open)+len(g.Hide) > GraylogMaxFields:
		return fmt.Errorf("maydonlar köpi bilan %d ta", GraylogMaxFields)
	case len(g.HideIf) > GraylogMaxHideIf:
		return fmt.Errorf("graylog_hide_if köpi bilan %d qator", GraylogMaxHideIf)
	case !slices.Contains(g.Open, GraylogMessage) && !slices.Contains(g.Hide, GraylogMessage):
		return errors.New("message uçun qaror yöq: uni graylog_open yoki graylog_hide ga yozing")
	}
	for _, s := range g.Open {
		if slices.Contains(g.Hide, s) {
			return fmt.Errorf("%s ham graylog_open, ham graylog_hide da", s)
		}
	}
	targets := map[string]bool{}
	for _, h := range g.HideIf {
		targets[h.Field] = true
	}
	for _, h := range g.HideIf {
		if !slices.Contains(g.Open, h.Field) {
			return fmt.Errorf("graylog_hide_if %s: maydon graylog_open da bölişi kerak (hide dagisi doim yaşirin)", h.Field)
		}
		for _, c := range h.When {
			// Şart maydoni doim oçiq bölişi kerak: aks holda şartning özi yaşirin qiymatni tekşiriş vositasi böladi.
			switch {
			case c.Field == h.Field || targets[c.Field]:
				return fmt.Errorf("graylog_hide_if %s: şart maydoni %s özi yaşirilişi mumkin — doim oçiq maydon tanlang", h.Field, c.Field)
			case !slices.Contains(g.Open, c.Field):
				return fmt.Errorf("graylog_hide_if %s: şart maydoni %s graylog_open da bölişi kerak", h.Field, c.Field)
			}
		}
	}
	return nil
}

// warnings — AI körib çiqişi kerak bölgan joylar (fayl baribir qöllanadi).
func (g *Graylog) warnings() []string {
	var out []string
	for _, s := range g.Open {
		parts := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == '_' || r == '.' || r == '-' })
		if s == "short_message" || slices.ContainsFunc(parts, func(p string) bool { return slices.Contains(graylogRisky, p) }) {
			out = append(out, fmt.Sprintf("graylog_open %s: nomidan SMS matni, sir yoki şaxsiy maʼlumotga öxşaydi — qiymati nima ekanini kodda tekşiring, kerak bölsa graylog_hide ga ötkazing", s))
		}
	}
	hideIfFor := func(field string) bool {
		return slices.ContainsFunc(g.HideIf, func(h HideIf) bool { return h.Field == field })
	}
	if slices.Contains(g.Open, GraylogMessage) && !hideIfFor(GraylogMessage) {
		out = append(out, "message oçiq va unga graylog_hide_if yöq: SMS matni yoki şaxsiy maʼlumot message ga yoziladigan log turi yöqligini kodda tekşiring")
	}
	if hideIfFor(GraylogMessage) && slices.Contains(g.Open, "full_message") && !hideIfFor("full_message") {
		out = append(out, "message uçun graylog_hide_if bor, full_message esa oçiq va unga şart yöq: full_message odatda message ning töliq nusxasi — şu şartlarni unga ham yozing yoki uni graylog_hide ga ötkazing")
	}
	return out
}
