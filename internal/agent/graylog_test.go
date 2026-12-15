package agent

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/readconf"
)

const testGraylogConf = `project eskiz
graylog http://192.168.10.116:9000 http://192.168.10.119:9000
graylog_stream 000000000000000000000001
graylog_open message facility api level request_id to err
graylog_hide sms_text full_message
graylog_hide_if message facility=smssender api=smpp
graylog_hide_if err facility=smsworker
`

func testGraylog(t *testing.T) *readconf.Graylog {
	t.Helper()
	c, err := readconf.ParseLog(testGraylogConf)
	if err != nil {
		t.Fatal(err)
	}
	return c.Graylog
}

func TestGraylogQuery(t *testing.T) {
	g := testGraylog(t)
	// Maydonsiz söz va ibora — aniq message: bilan (Graylog ularni hamma maydonlardan, yaşirinlaridan ham qidiradi).
	for _, tc := range []struct{ q, out, want string }{
		{"", "", ""},
		{`facility:smssender AND level:<=4`, `facility:smssender AND level:<=4`, "facility level"},
		{`(request_id:"0e50 ab" OR NOT api:single) AND timeout*`, `(request_id:"0e50 ab" OR NOT api:single) AND message:timeout*`, "api message request_id"},
		{`"connection lost"`, `message:"connection lost"`, "message"},
		{`(catcher OR "a b")`, `(message:catcher OR message:"a b")`, "message"},
		{`level:>-1`, `level:>-1`, "level"},
		{`to:998*`, `to:998*`, "to"},
	} {
		out, refs, err := graylogQuery(tc.q, g, false)
		if err != nil {
			t.Errorf("%q: %v", tc.q, err)
			continue
		}
		var got []string
		for _, f := range []string{"api", "facility", "level", "message", "request_id", "to"} {
			if refs[f] {
				got = append(got, f)
			}
		}
		if strings.Join(got, " ") != tc.want || out != tc.out {
			t.Errorf("%q: %q %v", tc.q, out, got)
		}
	}
	for _, tc := range []struct{ q, want string }{
		{`sms_text:salom`, "yaşirin maydon"},
		{`full_message:"x"`, "yaşirin maydon"},
		{`streams:abc`, "röyxatida yöq"},
		{`gl2_source_input:x`, "röyxatida yöq"},
		{`_exists_:sms_text`, "röyxatida yöq"},
		{`message:/ab.*/`, "qiymati"},
		{`message:abc~`, "qiymati"},
		{`api:[a TO b]`, "qiymati"},
		{`level:4^2`, "qiymati"},
		{`api:a\:b`, "qiymati"},
		{`-api:single`, "röyxatida yöq"},
		{`+timeout`, "tuşunarsiz"},
		{`a && b`, "tuşunarsiz"},
		{`(api:x`, "qavslar"},
		{`api:x)`, "qavslar"},
		{`api:`, "qiymat kerak"},
		{`"ab\"c"`, "ibora"},
		// Maskalangan telefon, IP, email ni raqamma-raqam taxmin qiliş.
		{`to:99894?1234515`, "* ? li qiymatda"},
		{`to:9989412*`, "* ? li qiymatda"},
		{`99894123*`, "* ? li qiymatda"},
		{`to:a*@mail.uz`, "* ? li qiymatda"},
		{`to:>998940000000`, "oraliqda"},
		{strings.Repeat("a", 501), "500 belgigaça"},
	} {
		if _, _, err := graylogQuery(tc.q, g, false); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v (kutilgan %q)", tc.q, err, tc.want)
		}
	}
	// full_pii (admin) — taxmin cheklovi yöq; aniq raqam va qisqa wildcard — hammaga.
	for _, tc := range []struct {
		q    string
		full bool
	}{{`to:9989412*`, true}, {`to:>998940000000`, true}, {`to:998941234515`, false}, {`level:45*`, false}, {`level:>4500`, false}} {
		if _, _, err := graylogQuery(tc.q, g, tc.full); err != nil {
			t.Errorf("%q full=%v: %v", tc.q, tc.full, err)
		}
	}
	// message yaşirin bölsa — maydonsiz söz yöq.
	c, _ := readconf.ParseLog("project e\ngraylog http://10.0.0.1:9000\ngraylog_stream 000000000000000000000001\ngraylog_open api\ngraylog_hide message\n")
	if _, _, err := graylogQuery("timeout", c.Graylog, false); err == nil || !strings.Contains(err.Error(), "message yaşirin") {
		t.Fatal(err)
	}
}

func TestGraylogFullQuery(t *testing.T) {
	g := testGraylog(t)
	full := func(q string) string {
		out, refs, err := graylogQuery(q, g, false)
		if err != nil {
			t.Fatal(err)
		}
		return graylogFullQuery(out, refs, g)
	}
	if q := full("api:x"); q != "(api:x) AND (streams:000000000000000000000001)" {
		t.Fatal(q)
	}
	// message böyiça (maydonsiz söz) — message ning hide_if şartlari çiqarib taşlanadi; err niki — yöq.
	if q := full("timeout"); q != `(message:timeout) AND NOT ((facility:"smssender" AND api:"smpp")) AND (streams:000000000000000000000001)` {
		t.Fatal(q)
	}
	if q := full("err:x OR message:y"); !strings.Contains(q, `NOT ((facility:"smssender" AND api:"smpp") OR (facility:"smsworker"))`) {
		t.Fatal(q)
	}
	if q := full(""); !strings.HasPrefix(q, "(*) AND") {
		t.Fatal(q)
	}
	if luceneQuote(`a"b\`) != `"a\"b\\"` {
		t.Fatal(luceneQuote(`a"b\`))
	}
}

func TestPrepareGraylog(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	base := agentapi.LogsRequest{Sources: []string{"graylog"}, Conf: testGraylogConf}
	r, err := prepareGraylog(base, now)
	if err != nil {
		t.Fatal(err)
	}
	path, raw, _ := strings.Cut(r.path, "?")
	v, _ := url.ParseQuery(raw)
	if path != "/api/search/universal/relative" || v.Get("range") != "3600" || v.Get("limit") != "200" ||
		v.Get("sort") != "timestamp:desc" || v.Get("filter") != "streams:000000000000000000000001" ||
		v.Get("fields") != "message,facility,api,level,request_id,to,err,sms_text,full_message,timestamp" ||
		!strings.Contains(r.path, "query=%28%2A%29") {
		t.Fatal(r.path)
	}
	// fields: faqat söralgani + hide_if şart maydonlari (körsatilmaydi).
	req := base
	req.Fields, req.From, req.To, req.Lines = []string{"message"}, "2026-12-11T10:00:00+05:00", "2026-12-11T12:00:00Z", 50
	if r, err = prepareGraylog(req, now); err != nil {
		t.Fatal(err)
	}
	_, raw, _ = strings.Cut(r.path, "?")
	v, _ = url.ParseQuery(raw)
	if !strings.HasPrefix(r.path, "/api/search/universal/absolute?") || v.Get("from") != "2026-12-11T05:00:00.000Z" ||
		v.Get("to") != "2026-12-11T12:00:00.000Z" || v.Get("fields") != "message,facility,api,timestamp" ||
		strings.Join(r.show, ",") != "message" || v.Get("limit") != "50" {
		t.Fatal(r.path, r.show)
	}
	req = base
	req.GroupBy, req.Since = "facility", "6h"
	if r, err = prepareGraylog(req, now); err != nil || r.path != graylogViewsPath ||
		!strings.Contains(r.body, `"timerange":{"range":21600,"type":"relative"}`) ||
		!strings.Contains(r.body, `"row_groups":[{"fields":["facility"],"limit":200,"type":"values"}]`) ||
		!strings.Contains(r.body, `"filters":[{"id":"000000000000000000000001","type":"stream"}]`) ||
		!strings.Contains(r.body, `"query_string":"(*) AND (streams:000000000000000000000001)"`) ||
		!strings.HasPrefix(r.body, `{"queries":[{`) {
		t.Fatal(r.path, r.body, err)
	}
	req.Since, req.From, req.To = "", "2026-12-11T10:00:00Z", "2026-12-11T12:00:00Z"
	if r, err = prepareGraylog(req, now); err != nil ||
		!strings.Contains(r.body, `"timerange":{"from":"2026-12-11T10:00:00.000Z","to":"2026-12-11T12:00:00.000Z","type":"absolute"}`) {
		t.Fatal(r.body, err)
	}
	for _, tc := range []struct {
		mod  func(*agentapi.LogsRequest)
		want string
	}{
		{func(r *agentapi.LogsRequest) { r.Sources = []string{"graylog", "app"} }, "birga"},
		{func(r *agentapi.LogsRequest) { r.Grep = "x" }, "grep"},
		{func(r *agentapi.LogsRequest) { r.Conf = "project eskiz\n" }, "graylog qatorlari yöq"},
		{func(r *agentapi.LogsRequest) { r.Conf = "foo\n" }, "xato"},
		{func(r *agentapi.LogsRequest) { r.Lines = 1001 }, "lines"},
		{func(r *agentapi.LogsRequest) { r.Since = "25h" }, "since"},
		{func(r *agentapi.LogsRequest) {
			r.From, r.To, r.Since = "2026-12-12T10:00:00Z", "2026-12-12T11:00:00Z", "1h"
		}, "ikkalasi emas"},
		{func(r *agentapi.LogsRequest) { r.From = "2026-12-12T10:00:00Z" }, "RFC 3339"},
		{func(r *agentapi.LogsRequest) { r.From, r.To = "2026-12-10T10:00:00Z", "2026-12-12T11:00:00Z" }, "24 soat"},
		{func(r *agentapi.LogsRequest) { r.From, r.To = "2026-12-01T10:00:00Z", "2026-12-01T11:00:00Z" }, "7 kun"},
		{func(r *agentapi.LogsRequest) { r.Fields = []string{"gl2_x"} }, "fields"},
		{func(r *agentapi.LogsRequest) { r.GroupBy = "sms_text" }, "group_by"},
		{func(r *agentapi.LogsRequest) { r.GroupBy = "message" }, "group_by"},
		{func(r *agentapi.LogsRequest) { r.GroupBy, r.Fields = "api", []string{"api"} }, "fields berilmaydi"},
		{func(r *agentapi.LogsRequest) { r.Query = "sms_text:x" }, "yaşirin"},
	} {
		req := base
		tc.mod(&req)
		if _, err := prepareGraylog(req, now); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v (kutilgan %q)", req, err, tc.want)
		}
	}
}

func TestGraylogMessages(t *testing.T) {
	g := testGraylog(t)
	r := graylogReq{g: g, show: []string{"message", "facility", "api", "to", "err", "sms_text"}, window: "oxirgi 1h", queryOut: "(*)"}
	body := `{"total_results": 1532, "messages": [
		{"message": {"timestamp": "2026-12-12T10:00:02.000Z", "message": "deliver_sm 0a1b", "facility": "smssender", "api": "smpp", "sms_text": "Salom dunyo", "gl2_source_node": "x"}},
		{"message": {"timestamp": "2026-12-12T10:00:01.000Z", "message": "token=abc12345 sent to +998 90 123-45-67", "facility": "smscatcher", "api": "single", "to": 998901234567, "err": "x"}},
		{"message": {"timestamp": "2026-12-12T10:00:00.000Z", "message": "line1\nline2", "facility": "smsworker", "err": "https://api.telegram.org/bot123:AAA/send"}}
	]}`
	out, err := graylogMessages(body, r)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	want := []string{
		"# graylog: 3 / 1532 xabar (eng yangilari), oxirgi 1h",
		"# query: (*)",
		"# hide_if bilan yaşirildi: err — 1 ta",
		"# hide_if bilan yaşirildi: message — 1 ta",
		`2026-12-12T10:00:00.000Z message="line1\nline2" facility=smsworker err=***(40)`,
		`2026-12-12T10:00:01.000Z message="token=*** sent to +99890***67" facility=smscatcher api=single to=99890***67 err=x`,
		`2026-12-12T10:00:02.000Z message=***(15) facility=smssender api=smpp sms_text=***(11)`,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("\n%s\n---\n%s", out, strings.Join(want, "\n"))
	}
	// full_pii — telefon oçiq, sir baribir yopiq.
	r.fullPII = true
	if out, _ = graylogMessages(body, r); !strings.Contains(out, "to=998901234567") || !strings.Contains(out, "token=***") {
		t.Fatal(out)
	}
	if out, _ = graylogMessages(`{"total_results":0,"messages":[]}`, r); !strings.HasSuffix(out, "(böş)") {
		t.Fatal(out)
	}
	if _, err := graylogMessages("<html>", r); err == nil {
		t.Fatal("xato JSON ötdi")
	}
}

func TestGraylogPivot(t *testing.T) {
	r := graylogReq{g: testGraylog(t), groupBy: "to", window: "oxirgi 6h", queryOut: "(*)"}
	body := `{"results": {"` + graylogQueryID + `": {"errors": [], "search_types": {"` + graylogPivotID + `": {"total": 14, "rows": [
		{"key": ["998901234567"], "values": [{"key": ["count()"], "value": 3, "rollup": true, "source": "row-leaf"}], "source": "leaf"},
		{"key": ["smssender"], "values": [{"key": ["count()"], "value": 7.0, "rollup": true, "source": "row-leaf"}], "source": "leaf"},
		{"key": ["a b"], "values": [{"key": ["count()"], "value": 3, "rollup": true, "source": "row-leaf"}], "source": "leaf"},
		{"key": [], "values": [{"key": ["count()"], "value": 14, "rollup": true, "source": "row-inner"}], "source": "non-leaf"}]}}}}, "errors": []}`
	out, err := graylogPivot(body, r)
	if err != nil {
		t.Fatal(err)
	}
	want := "# graylog: to böyiça, jami 14 xabar (maydonsiz yoki röyxatdan taşqari 1), oxirgi 6h\n# query: (*)\n7\tsmssender\n3\t99890***67\n3\t\"a b\""
	if out != want {
		t.Fatalf("%q", out)
	}
	// Graylog qidiruv xatosi — rad etildi (ïçki xato emas).
	var f *agentapi.Failure
	_, err = graylogPivot(`{"results": {"`+graylogQueryID+`": {"errors": [{"description": "Unable to parse query"}], "search_types": {}}}}`, r)
	if !asFailure(err, &f) || f.Code != agentapi.CodeRejected || !strings.Contains(f.Message, "Unable to parse") {
		t.Fatal(err)
	}
	if _, err := graylogPivot(`{"results": {}}`, r); err == nil || asFailure(err, &f) {
		t.Fatal(err)
	}
}

func TestGraylogValue(t *testing.T) {
	for _, tc := range []struct{ name, val, want string }{
		{"api", "single", "single"},
		{"api_key", "abcdef12345", "***"},
		{"callback", "https://u:p@x.uz/cb?k=v", `"https://***:***@x.uz/cb?k=***"`},
		{"msg", "", `""`},
		{"msg", `a"b`, `"a\"b"`},
		{"card", "8600 1234 5678 9012", `****card****`},
	} {
		if got := graylogValue(tc.name, tc.val, false); got != tc.want {
			t.Errorf("%s=%s: %s (kutilgan %s)", tc.name, tc.val, got, tc.want)
		}
	}
	if got := graylogValue("m", strings.Repeat("ö", graylogMaxValue+5), false); !strings.HasSuffix(got, "…") || len([]rune(got)) != graylogMaxValue+1 {
		t.Fatal(len([]rune(got)))
	}
}
