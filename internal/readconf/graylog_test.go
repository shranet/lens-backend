package readconf

import (
	"slices"
	"strings"
	"testing"
)

const graylogConf = `project eskiz
graylog http://192.168.10.116:9000 https://10.0.0.2:9000/   # ikkinçisi zaxira
graylog_stream 5f1c0a2b3c4d5e6f7a8b9c0d
graylog_stream 5f1c0a2b3c4d5e6f7a8b9c0d 0123456789abcdef01234567
graylog_open request_id smsc_id facility event message level
graylog_hide text full_message
graylog_hide_if message facility=smssender event=submit_sm
`

func TestParseLogGraylog(t *testing.T) {
	c, err := ParseLog(graylogConf)
	if err != nil {
		t.Fatal(err)
	}
	g := c.Graylog
	if c.Project != "eskiz" || g == nil ||
		!slices.Equal(g.URLs, []string{"http://192.168.10.116:9000", "https://10.0.0.2:9000"}) ||
		!slices.Equal(g.Streams, []string{"5f1c0a2b3c4d5e6f7a8b9c0d", "0123456789abcdef01234567"}) ||
		!slices.Equal(g.Open, []string{"request_id", "smsc_id", "facility", "event", "message", "level"}) ||
		!slices.Equal(g.Hide, []string{"text", "full_message"}) ||
		len(g.HideIf) != 1 || g.HideIf[0].Field != "message" ||
		!slices.Equal(g.HideIf[0].When, []Cond{{"facility", "smssender"}, {"event", "submit_sm"}}) {
		t.Fatalf("%+v", g)
	}

	base := "project eskiz\ngraylog http://192.168.10.116:9000\ngraylog_stream 5f1c0a2b3c4d5e6f7a8b9c0d\n"
	for _, tc := range []struct{ conf, want string }{
		{"project eskiz\ngraylog_open message\n", "graylog URL qatori yöq"},
		{"project eskiz\ngraylog http://192.168.10.116:9000\ngraylog_open message\n", "graylog_stream qatori yöq"},
		{base, "graylog_open qatori yöq"},
		{base + "graylog_open level\n", "message uçun qaror"},
		{base + "graylog_open message level\ngraylog_hide level\n", "ham graylog_open"},
		{base + "graylog_open message\ngraylog_hide_if text event=x\n", "graylog_open da bölişi kerak"},
		{base + "graylog_open message event\ngraylog_hide_if message message=x\n", "özi yaşirilişi mumkin"},
		{base + "graylog_open message event text\ngraylog_hide_if message text=x\ngraylog_hide_if text event=y\n", "özi yaşirilişi mumkin"},
		{base + "graylog_open message\ngraylog_hide_if message event=x\n", "şart maydoni event graylog_open"},
		{base + "graylog_open message\ngraylog_hide_if message event\n", "MAYDON=QIYMAT"},
		{base + "graylog_open message event\ngraylog_hide_if message event=\n", "şart qiymati"},
		{base + "graylog_open message gl2_source_node\n", "ïçki maydoni"},
		{base + "graylog_open message a/b\n", "maydon nomi"},
		{base + "graylog http://192.168.10.117:9000\n", "bitta qator"},
		{base + "graylog_stream ABC\n", "24 ta hex"},
		{base + "graylog_foo x\n", "nomaʼlum kalit söz"},
	} {
		if _, err := ParseLog(tc.conf); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v (kutilgan %q)", tc.conf, err, tc.want)
		}
	}
	for _, u := range []string{"http://8.8.8.8:9000", "http://192.168.10.116", "ftp://10.0.0.1:21", "http://u:p@10.0.0.1:9000",
		"http://10.0.0.1:9000/api", "http://10.0.0.1:9000?x=1", "http://graylog.lan:9000", "http://127.0.0.1:9000",
		"http://[fd00::1]:9000", "http://10.0.0.1:99999"} {
		if _, err := ParseLog("project eskiz\ngraylog " + u + "\n"); err == nil || !strings.Contains(err.Error(), "ïçki tarmoq") {
			t.Errorf("%s: %v", u, err)
		}
	}
}

func TestCheckLogGraylog(t *testing.T) {
	r := CheckLog(graylogConf, "")
	if !r.OK || r.Graylog == nil || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "deploy.json topilmadi: Graylog") {
		t.Fatalf("%+v", r)
	}
	r = CheckLog("project eskiz\ngraylog http://10.0.0.1:9000\ngraylog_stream 5f1c0a2b3c4d5e6f7a8b9c0d\n"+
		"graylog_open message sms_text full_message event\ngraylog_hide_if message event=x\n", "eskiz")
	if !r.OK || len(r.Warnings) != 2 {
		t.Fatalf("%+v", r)
	}
	for _, frag := range []string{"graylog_open sms_text", "full_message esa oçiq"} {
		if !slices.ContainsFunc(r.Warnings, func(w string) bool { return strings.Contains(w, frag) }) {
			t.Errorf("%q yöq: %q", frag, r.Warnings)
		}
	}
	if r = CheckLog("project eskiz\ngraylog http://10.0.0.1:9000\ngraylog_stream 5f1c0a2b3c4d5e6f7a8b9c0d\ngraylog_open message\n", "eskiz"); len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "message oçiq") {
		t.Fatalf("%+v", r)
	}
}
