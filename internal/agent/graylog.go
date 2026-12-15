package agent

// Graylog (log-read.conf graylog qatorlari): sörov tekşiruvi, search API yöli, javobni maydon qoidalari bilan filtrlaş
// va maskalaş. Serverda cmd_graylog_read token ni öqib faqat search GET ni çaqiradi; slens token ni körmaydi.
//
// Yaşirin qiymatni sörov orqali topib bölmasligi uçun: query faqat oçiq maydonlar böyiça (hide dagisi — rad etiladi),
// hide_if maydoni böyiça qidirilsa — şu qoidalar şartiga mos xabarlar NOT bilan çiqarib taşlanadi; stream lar sörovga
// slens qöşadi (query da streams yozib bölmaydi).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/readconf"
)

const (
	graylogMaxQuery  = 500
	graylogMaxWindow = 24 * time.Hour
	graylogMaxBack   = 7 * 24 * time.Hour
	graylogMaxValue  = 2000
	graylogMaxTerms  = 500
	// full_pii siz: * ? li qiymatda va oraliq sonida köpi bilan şunça raqam — maskalangan telefon, IP ni raqamma-raqam
	// taxmin qilib bölmasin (aniq qiymat böyiça qidiriş mumkin).
	graylogMaxWildDigits  = 4
	graylogMaxRangeDigits = 6
	graylogTimeLayout     = "2006-01-02T15:04:05.000Z"
	graylogTokenDir       = "/etc/slens/graylog"
	// group_by — Views API (Graylog 5+; eski universal/terms yöq): bitta query, bitta pivot.
	graylogViewsPath = "/api/views/search/sync"
	graylogQueryID   = "00000000-0000-4000-8000-000000000001"
	graylogPivotID   = "00000000-0000-4000-8000-000000000002"
)

var (
	gqField  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$`)
	gqValue  = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_.@*?-][\p{L}\p{M}\p{N}_.@*?+-]{0,199}$`)
	gqRange  = regexp.MustCompile(`^(<=|>=|<|>)-?[0-9][0-9.]{0,30}$`)
	gqPhrase = regexp.MustCompile(`^"[^"\\\x00-\x1f\x7f]{1,200}"`)
)

// graylogQuery — query tekşiruvi va Graylog ga ketadigan şakli; refs — qidirilgan maydonlar. Ruxsat: maydon:qiymat,
// maydon:"ibora", maydon:>=son, söz, "ibora", AND/OR/NOT, qavslar. Regex, fuzzy, boost, oraliq, _exists_, escape — yöq.
// Maydonsiz söz va ibora Graylog da hamma maydonlardan (yaşirinlaridan ham) qidiriladi — natija soni yaşirin qiymatni
// bildirib qöyardi; şuning uçun ular aniq message: bilan yuboriladi. fullPII bölmasa — graylogGuess.
func graylogQuery(q string, g *readconf.Graylog, fullPII bool) (out string, refs map[string]bool, err error) {
	refs = map[string]bool{}
	if len(q) > graylogMaxQuery || !utf8.ValidString(q) {
		return "", nil, fmt.Errorf("query: %d belgigaça UTF-8 matn", graylogMaxQuery)
	}
	var b strings.Builder
	bare := false
	field := func(f string) error {
		switch {
		case slices.Contains(g.Hide, f):
			return fmt.Errorf("query: %s yaşirin maydon — u böyiça qidirib bölmaydi", f)
		case !gqField.MatchString(f) || !slices.Contains(g.Open, f):
			return fmt.Errorf("query: %s log-read.conf ning graylog_open röyxatida yöq", f)
		}
		refs[f] = true
		return nil
	}
	depth := 0
	for i := 0; i < len(q); {
		c := q[i]
		switch {
		case c == ' ':
			b.WriteByte(c)
			i++
		case c == '(':
			depth++
			b.WriteByte(c)
			i++
		case c == ')':
			if depth--; depth < 0 {
				return "", nil, fmt.Errorf("query: qavslar mos emas")
			}
			b.WriteByte(c)
			i++
		case c == '"':
			m := gqPhrase.FindString(q[i:])
			if m == "" {
				return "", nil, fmt.Errorf("query: ibora \"...\" 1–200 belgi, içida \" va \\ siz")
			}
			bare = true
			b.WriteString(readconf.GraylogMessage + ":" + m)
			i += len(m)
		default:
			j := i
			for j < len(q) && !strings.ContainsRune(" ()\"", rune(q[j])) {
				j++
			}
			w := q[i:j]
			i = j
			if w == "AND" || w == "OR" || w == "NOT" {
				b.WriteString(w)
				continue
			}
			f, v, ok := strings.Cut(w, ":")
			if !ok {
				if !gqValue.MatchString(w) {
					return "", nil, fmt.Errorf("query: tuşunarsiz qism %q (ruxsat: maydon:qiymat, söz, \"ibora\", AND/OR/NOT, qavslar)", w)
				}
				if !fullPII {
					if err := graylogGuess(w); err != nil {
						return "", nil, err
					}
				}
				bare = true
				b.WriteString(readconf.GraylogMessage + ":" + w)
				continue
			}
			if err := field(f); err != nil {
				return "", nil, err
			}
			b.WriteString(w)
			if v == "" {
				m := ""
				if i < len(q) {
					m = gqPhrase.FindString(q[i:])
				}
				if m == "" {
					return "", nil, fmt.Errorf("query: %s: dan keyin qiymat kerak", f)
				}
				b.WriteString(m)
				i += len(m)
				continue
			}
			if !gqValue.MatchString(v) && !gqRange.MatchString(v) {
				return "", nil, fmt.Errorf("query: %s qiymati %q — harf, raqam, _.@*?-+ yoki <,<=,>,>= va son (boşqasi uçun \"ibora\")", f, v)
			}
			if !fullPII {
				if err := graylogGuess(v); err != nil {
					return "", nil, err
				}
			}
		}
	}
	if depth != 0 {
		return "", nil, fmt.Errorf("query: qavslar mos emas")
	}
	if bare {
		if !slices.Contains(g.Open, readconf.GraylogMessage) {
			return "", nil, fmt.Errorf("query: message yaşirin — maydonsiz söz bilan qidirib bölmaydi, maydon:qiymat yozing")
		}
		refs[readconf.GraylogMessage] = true
	}
	return b.String(), refs, nil
}

// graylogGuess — qiymat maskalangan maʼlumotni (telefon, IP, email) qisman taxmin qiliş uçun yaraydimi: * ? bilan
// köp raqam yoki @, oraliqda katta son. Natija soni orqali yaşirin raqamlarni birma-bir topib bölardi.
func graylogGuess(v string) error {
	digits := 0
	for _, c := range v {
		if c >= '0' && c <= '9' {
			digits++
		}
	}
	switch {
	case gqRange.MatchString(v) && digits > graylogMaxRangeDigits:
		return fmt.Errorf("query: %q — oraliqda köpi bilan %d xonali son (telefon, ID ni taxmin qiliş yöq; aniq qiymatni yozing)", v, graylogMaxRangeDigits)
	case strings.ContainsAny(v, "*?") && (digits > graylogMaxWildDigits || strings.Contains(v, "@")):
		return fmt.Errorf("query: %q — * ? li qiymatda köpi bilan %d ta raqam va @ siz (telefon, IP, email ni taxmin qiliş yöq; aniq qiymatni yozing)", v, graylogMaxWildDigits)
	}
	return nil
}

// graylogFullQuery — tekşirilgan query (graylogQuery çiqişi) + hide_if çiqarişlari + stream lar.
func graylogFullQuery(q string, refs map[string]bool, g *readconf.Graylog) string {
	if strings.TrimSpace(q) == "" {
		q = "*"
	}
	var excl []string
	for _, h := range g.HideIf {
		if refs[h.Field] {
			conds := make([]string, len(h.When))
			for i, c := range h.When {
				conds[i] = c.Field + ":" + luceneQuote(c.Value)
			}
			excl = append(excl, "("+strings.Join(conds, " AND ")+")")
		}
	}
	streams := make([]string, len(g.Streams))
	for i, s := range g.Streams {
		streams[i] = "streams:" + s
	}
	out := "(" + q + ")"
	if len(excl) > 0 {
		out += " AND NOT (" + strings.Join(excl, " OR ") + ")"
	}
	return out + " AND (" + strings.Join(streams, " OR ") + ")"
}

func luceneQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// graylogReq — tekşirilgan sörov.
type graylogReq struct {
	g        *readconf.Graylog
	path     string
	body     string   // POST tanasi (group_by — Views API); böş bölsa GET
	show     []string // qaytadigan maydonlar (tartib böyiça)
	groupBy  string
	lines    int
	window   string
	queryOut string
	fullPII  bool
}

// prepareGraylog — sörov parametrlari va API yöli.
func prepareGraylog(req agentapi.LogsRequest, now time.Time) (graylogReq, error) {
	var r graylogReq
	rejected := func(msg string) error { return failure(agentapi.CodeRejected, msg) }
	if len(req.Sources) != 1 {
		return r, rejected("graylog boşqa manbalar bilan birga söralmaydi — alohida çaqiring")
	}
	if req.Grep != "" || req.App != "" {
		return r, rejected("graylog da grep va app yöq — query işlating (masalan facility:smssender AND level:<=4)")
	}
	c, err := readconf.ParseLog(req.Conf)
	if err != nil {
		return r, failure(agentapi.CodeConfigInvalid, "qöllangan log-read.conf xato: "+err.Error())
	}
	if c.Graylog == nil {
		return r, failure(agentapi.CodeNotConfigured, "Qöllangan log-read.conf da graylog qatorlari yöq.")
	}
	g := c.Graylog
	r.g, r.fullPII = g, req.FullPII
	if r.lines = req.Lines; r.lines == 0 {
		r.lines = logDefaultLine
	}
	if r.lines < 1 || r.lines > 1000 {
		return r, rejected("lines: 1..1000")
	}

	v := url.Values{}
	endpoint := "relative"
	var timerange map[string]any // group_by (Views API) uçun
	switch {
	case req.From != "" || req.To != "":
		if req.Since != "" {
			return r, rejected("since yoki from/to — ikkalasi emas")
		}
		from, err1 := time.Parse(time.RFC3339, req.From)
		to, err2 := time.Parse(time.RFC3339, req.To)
		switch {
		case err1 != nil || err2 != nil:
			return r, rejected("from va to — RFC 3339 (2026-12-12T09:00:00Z yoki +05:00 bilan)")
		case !to.After(from) || to.Sub(from) > graylogMaxWindow:
			return r, rejected("from..to oralığı 24 soatgaça bölişi kerak")
		case from.Before(now.Add(-graylogMaxBack)) || to.After(now.Add(time.Minute)):
			return r, rejected("from/to köpi bilan 7 kun orqaga")
		}
		endpoint = "absolute"
		v.Set("from", from.UTC().Format(graylogTimeLayout))
		v.Set("to", to.UTC().Format(graylogTimeLayout))
		timerange = map[string]any{"type": "absolute", "from": v.Get("from"), "to": v.Get("to")}
		r.window = from.UTC().Format(time.RFC3339) + ".." + to.UTC().Format(time.RFC3339)
	default:
		secs, ok := SinceSeconds(req.Since)
		if !ok {
			return r, rejected("since: 1m..24h (masalan 30m, 6h)")
		}
		v.Set("range", strconv.Itoa(secs))
		timerange = map[string]any{"type": "relative", "range": secs}
		r.window = "oxirgi " + cmp.Or(req.Since, "1h")
	}

	q, refs, err := graylogQuery(req.Query, g, req.FullPII)
	if err != nil {
		return r, rejected(err.Error())
	}
	r.queryOut = graylogFullQuery(q, refs, g)
	v.Set("query", r.queryOut)
	if len(g.Streams) == 1 {
		v.Set("filter", "streams:"+g.Streams[0])
	}

	if req.GroupBy != "" {
		// Şartli yaşiriladigan maydon böyiça son — yaşirin qiymatlarni körsatib qöyardi.
		if !slices.Contains(g.Open, req.GroupBy) || slices.ContainsFunc(g.HideIf, func(h readconf.HideIf) bool { return h.Field == req.GroupBy }) {
			return r, rejected("group_by: graylog_open dagi, hide_if siz maydon")
		}
		if len(req.Fields) > 0 {
			return r, rejected("group_by bilan fields berilmaydi")
		}
		r.groupBy = req.GroupBy
		r.path = graylogViewsPath
		r.body = graylogPivotBody(r.queryOut, timerange, g.Streams, req.GroupBy, min(r.lines, graylogMaxTerms))
		return r, nil
	}

	all := slices.Concat(g.Open, g.Hide)
	r.show = all
	if len(req.Fields) > 0 {
		r.show = nil
		for _, f := range req.Fields {
			if !slices.Contains(all, f) {
				return r, rejected("fields: " + f + " log-read.conf ning graylog_open/graylog_hide röyxatida yöq")
			}
			if !slices.Contains(r.show, f) {
				r.show = append(r.show, f)
			}
		}
	}
	// Graylog dan faqat keraklisi: körsatiladigan maydonlar va ularning hide_if şart maydonlari.
	fetch := slices.Clone(r.show)
	for _, h := range g.HideIf {
		if slices.Contains(r.show, h.Field) {
			for _, c := range h.When {
				if !slices.Contains(fetch, c.Field) {
					fetch = append(fetch, c.Field)
				}
			}
		}
	}
	if !slices.Contains(fetch, "timestamp") {
		fetch = append(fetch, "timestamp")
	}
	v.Set("fields", strings.Join(fetch, ","))
	v.Set("limit", strconv.Itoa(r.lines))
	v.Set("sort", "timestamp:desc")
	r.path = "/api/search/universal/" + endpoint + "?" + v.Encode()
	return r, nil
}

func (a *Agent) handleGraylog(ctx context.Context, req agentapi.LogsRequest) (agentapi.LogsResult, error) {
	start := time.Now()
	if !ValidFolder(req.Folder) || !folderPattern.MatchString(req.Project) {
		return agentapi.LogsResult{}, failure(agentapi.CodeRejected, "proyekt nomi yaroqsiz")
	}
	r, err := prepareGraylog(req, time.Now())
	if err != nil {
		return agentapi.LogsResult{}, err
	}
	srv, err := checkServer(req.Server)
	if err != nil {
		return agentapi.LogsResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, logTimeout)
	defer cancel()
	run, err := a.runRemote(ctx, srv, "graylog_read", nil,
		map[string]string{"GRAYLOG_URLS": strings.Join(r.g.URLs, " "), "YOL": r.path, "TANA": r.body}, req.Project)
	if err != nil {
		return agentapi.LogsResult{}, a.remoteErr("Graylog ni öqiş", err)
	}
	if ctx.Err() != nil {
		return agentapi.LogsResult{}, failure(agentapi.CodeInternal, "Graylog javobi vaqtida kelmadi — qisqaroq oraliq yoki kamroq lines bilan qayta urinib köring")
	}
	body := run.stdout
	if i := strings.LastIndex(body, "\n@@HTTP "); i >= 0 {
		body = body[:i]
	}
	tokenFile := graylogTokenDir + "/" + req.Project + ".token"
	switch run.code {
	case 0:
	case 255:
		a.log.Warn("graylog_read: ssh", "server", srv.addr(), "stderr", tail(run.stderr, 500))
		return agentapi.LogsResult{}, sshFail(run.stderr)
	case 3:
		return agentapi.LogsResult{}, failure(agentapi.CodeServerNoRoot, "Serverga kiriş huquqi yetarli emas — owner ga ayting.")
	case 4:
		return agentapi.LogsResult{}, failure(agentapi.CodeSourceMissing, "Proyekt serverida curl yöq — owner örnatsin.")
	case 8:
		return agentapi.LogsResult{}, failure(agentapi.CodeNotConfigured, "Proyekt serverida Graylog token fayli yöq yoki notöğri: "+
			tokenFile+" (root, 600; bitta token yoki har manzilga bitta qator) — owner qöysin. "+short(lastXato(run.stdout)))
	case 9:
		return agentapi.LogsResult{}, failure(agentapi.CodeNotConfigured, "Graylog token ni rad etdi (401/403): "+tokenFile+
			" dagi token va uning stream ruxsatini tekşiring. "+maskLog(short(lastXato(run.stdout)), false))
	case 10:
		return agentapi.LogsResult{}, failure(agentapi.CodeSourceMissing, maskLog(short(lastXato(run.stdout)), false))
	case 11:
		return agentapi.LogsResult{}, failure(agentapi.CodeRejected, "Graylog sörovni rad etdi: "+graylogError(body))
	default:
		return agentapi.LogsResult{}, a.internal(fmt.Sprintf("graylog skripti %d kod bilan tugadi", run.code), fmt.Errorf("%s", lastOut(run)))
	}
	var content string
	if r.groupBy != "" {
		content, err = graylogPivot(body, r)
	} else {
		content, err = graylogMessages(body, r)
	}
	if f := (*agentapi.Failure)(nil); errors.As(err, &f) {
		return agentapi.LogsResult{}, f
	}
	if err != nil {
		return agentapi.LogsResult{}, a.internal("graylog javobi", err)
	}
	content, truncated := capTail(content, logMaxSection)
	return agentapi.LogsResult{Sections: []agentapi.LogSection{{Source: agentapi.LogSourceGraylog, Status: "ok",
		Content: content, Truncated: truncated}}, Millis: time.Since(start).Milliseconds()}, nil
}

// graylogError — Graylog xato javobidan qisqa matn.
func graylogError(body string) string {
	var e struct {
		Message string `json:"message"`
	}
	msg := body
	if json.Unmarshal([]byte(body), &e) == nil && e.Message != "" {
		msg = e.Message
	}
	return maskLog(short(msg), false)
}

func decodeJSON(body string, v any) error {
	d := json.NewDecoder(strings.NewReader(body))
	d.UseNumber()
	return d.Decode(v)
}

// graylogString — maydon qiymati matn sifatida (son — öz körinişida, massiv/obyekt — JSON).
func graylogString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// graylogValue — körsatiladigan qiymat: maydon nomi bilan maskalanadi (nomidan sir ekani bilinsa — qiymat ham
// yaşirinadi), qisqartiriladi, kerak bölsa qöştirnoqqa olinadi.
func graylogValue(name, val string, fullPII bool) string {
	m := maskLog(name+"="+val, fullPII)
	if rest, ok := strings.CutPrefix(m, name+"="); ok {
		m = rest
	} else {
		m = "***"
	}
	if utf8.RuneCountInString(m) > graylogMaxValue {
		m = string([]rune(m)[:graylogMaxValue]) + "…"
	}
	if m == "" || strings.ContainsAny(m, " =\"\\") || strings.ContainsFunc(m, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return strconv.Quote(m)
	}
	return m
}

func graylogMessages(body string, r graylogReq) (string, error) {
	var res struct {
		Messages []struct {
			Message map[string]any `json:"message"`
		} `json:"messages"`
		Total json.Number `json:"total_results"`
	}
	if err := decodeJSON(body, &res); err != nil {
		return "", err
	}
	hidden := map[string]int{}
	lines := make([]string, 0, len(res.Messages))
	for i := len(res.Messages) - 1; i >= 0; i-- {
		msg := res.Messages[i].Message
		var b strings.Builder
		b.WriteString(graylogString(msg["timestamp"]))
		for _, f := range r.show {
			raw, ok := msg[f]
			if !ok || f == "timestamp" {
				continue
			}
			val := graylogString(raw)
			b.WriteString(" " + f + "=")
			if slices.Contains(r.g.Hide, f) || hideIfMatch(r.g, f, msg) {
				if !slices.Contains(r.g.Hide, f) {
					hidden[f]++
				}
				fmt.Fprintf(&b, "***(%d)", utf8.RuneCountInString(val))
				continue
			}
			b.WriteString(graylogValue(f, val, r.fullPII))
		}
		lines = append(lines, b.String())
	}
	var head strings.Builder
	fmt.Fprintf(&head, "# graylog: %d / %s xabar (eng yangilari), %s\n# query: %s\n", len(lines), res.Total, r.window, r.queryOut)
	for _, f := range slices.Sorted(maps.Keys(hidden)) {
		fmt.Fprintf(&head, "# hide_if bilan yaşirildi: %s — %d ta\n", f, hidden[f])
	}
	if len(lines) == 0 {
		return head.String() + "(böş)", nil
	}
	return head.String() + strings.Join(lines, "\n"), nil
}

// hideIfMatch — f uçun hide_if qoidalaridan biri xabarga mosmi.
func hideIfMatch(g *readconf.Graylog, f string, msg map[string]any) bool {
	return slices.ContainsFunc(g.HideIf, func(h readconf.HideIf) bool {
		return h.Field == f && !slices.ContainsFunc(h.When, func(c readconf.Cond) bool { return graylogString(msg[c.Field]) != c.Value })
	})
}

// graylogPivotBody — Views API sörovi: query (graylogFullQuery), vaqt oralığı, stream filtri, field böyiça count.
func graylogPivotBody(query string, timerange map[string]any, streams []string, field string, limit int) string {
	filters := make([]map[string]string, len(streams))
	for i, s := range streams {
		filters[i] = map[string]string{"type": "stream", "id": s}
	}
	b, _ := json.Marshal(map[string]any{"queries": []any{map[string]any{
		"id":        graylogQueryID,
		"query":     map[string]string{"type": "elasticsearch", "query_string": query},
		"timerange": timerange,
		"filter":    map[string]any{"type": "or", "filters": filters},
		"search_types": []any{map[string]any{
			"id": graylogPivotID, "type": "pivot", "rollup": true, "sort": []any{}, "column_groups": []any{},
			"row_groups": []any{map[string]any{"type": "values", "fields": []string{field}, "limit": limit}},
			"series":     []any{map[string]string{"type": "count", "id": "count()"}},
		}},
	}}})
	return string(b)
}

// graylogPivot — Views API javobidan "son<TAB>qiymat" qatorlari (köpi birinçi).
func graylogPivot(body string, r graylogReq) (string, error) {
	type gErr struct {
		Description string `json:"description"`
	}
	var res struct {
		Errors  []gErr `json:"errors"`
		Results map[string]struct {
			Errors      []gErr `json:"errors"`
			SearchTypes map[string]struct {
				Rows []struct {
					Key    []any `json:"key"`
					Values []struct {
						Value json.Number `json:"value"`
					} `json:"values"`
					Source string `json:"source"`
				} `json:"rows"`
				Total json.Number `json:"total"`
			} `json:"search_types"`
		} `json:"results"`
	}
	if err := decodeJSON(body, &res); err != nil {
		return "", err
	}
	q := res.Results[graylogQueryID]
	if errs := slices.Concat(res.Errors, q.Errors); len(errs) > 0 {
		return "", failure(agentapi.CodeRejected, "Graylog sörovni rad etdi: "+maskLog(short(errs[0].Description), false))
	}
	st, ok := q.SearchTypes[graylogPivotID]
	if !ok {
		return "", errors.New("javobda pivot natijasi yöq")
	}
	type term struct {
		v string
		n int64
	}
	var terms []term
	var shown int64
	for _, row := range st.Rows {
		if row.Source != "leaf" || len(row.Key) != 1 || len(row.Values) == 0 {
			continue
		}
		n := graylogCount(row.Values[0].Value)
		terms = append(terms, term{graylogString(row.Key[0]), n})
		shown += n
	}
	slices.SortFunc(terms, func(a, b term) int {
		return cmp.Or(cmp.Compare(b.n, a.n), strings.Compare(a.v, b.v))
	})
	total := graylogCount(st.Total)
	var b strings.Builder
	fmt.Fprintf(&b, "# graylog: %s böyiça, jami %d xabar (maydonsiz yoki röyxatdan taşqari %d), %s\n# query: %s\n",
		r.groupBy, total, max(total-shown, 0), r.window, r.queryOut)
	for _, t := range terms {
		fmt.Fprintf(&b, "%d\t%s\n", t.n, graylogValue(r.groupBy, t.v, r.fullPII))
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// graylogCount — son (Graylog baʼzan 3.0 körinişida beradi).
func graylogCount(n json.Number) int64 {
	if i, err := n.Int64(); err == nil {
		return i
	}
	f, _ := n.Float64()
	return int64(f)
}
