package readconf

import (
	"slices"
	"strings"
	"testing"
)

func TestParseDB(t *testing.T) {
	c, err := ParseDB(`# izoh
db   shop_main          # asosiy
db   shop_stat
hide *  public.users.password_hash
hide shop_main public.*.token
view shop_main public.v_daily
bypass_rls
`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"db shop_main", "db shop_stat",
		"hide shop_main public users password_hash", "hide shop_stat public users password_hash",
		"hide shop_main public * token",
		"open shop_main v public v_daily",
	}
	if !slices.Equal(c.Rules, want) {
		t.Fatalf("rules = %q", c.Rules)
	}
	if !c.Bypass || !slices.Equal(c.DBs, []string{"shop_main", "shop_stat"}) {
		t.Fatalf("conf = %+v", c)
	}
	bad := map[string]string{
		"":                        "birorta db",
		"db x\nfoo y":             "nomaʼlum",
		"db x\nhide y public.t.c": "röyxatida yöq",
		"db x\nhide x public.t":   "notöğri hide",
		"db x;drop":               "notöğri db",
		"db x\nview x public.v.w": "notöğri view",
	}
	for text, frag := range bad {
		if _, err := ParseDB(text); err == nil || !strings.Contains(err.Error(), frag) {
			t.Errorf("%q: err = %v, kutilgan %q", text, err, frag)
		}
	}
	// server qatori (eski format) qabul qilinadi va e'tiborsiz qoladi: server — admin biriktirgani.
	c, err = ParseDB("server shop.example.uz:2022\nserver local\ndb a\n")
	if err != nil || !slices.Equal(c.Rules, []string{"db a"}) {
		t.Fatalf("server qatori: %+v, %v", c, err)
	}
}

func TestParseLog(t *testing.T) {
	p, err := ParseLog("# x\nproject  shop   # izoh\nserver 1.2.3.4:2022\n")
	if err != nil || p.Project != "shop" || p.Graylog != nil {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := ParseLog("server 1.2.3.4\n"); err == nil {
		t.Fatal("project siz ötdi")
	}
	if _, err := ParseLog("project ../x\n"); err == nil {
		t.Fatal("yaroqsiz project ötdi")
	}
}

func TestCheck(t *testing.T) {
	r := CheckDB("server 1.2.3.4\ndb a\ndb a\nview a public.v\nbypass_rls\n")
	if !r.OK || len(r.Warnings) != 5 {
		t.Fatalf("%+v", r)
	}
	for _, frag := range []string{"server e'tiborsiz", "takrorlaydi", "birorta hide", "public.v oçiladi", "bypass_rls"} {
		if !slices.ContainsFunc(r.Warnings, func(w string) bool { return strings.Contains(w, frag) }) {
			t.Errorf("%q yöq: %q", frag, r.Warnings)
		}
	}
	r = CheckDB("db a\nhide a public.users.password_hash\n")
	if !r.OK || len(r.Warnings) != 0 || !slices.Equal(r.Hidden, []string{"a public.users.password_hash"}) {
		t.Fatalf("%+v", r)
	}
	if r = CheckDB("db a\nhide a public.users.phone\n"); len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "parol/token") {
		t.Fatalf("%+v", r)
	}
	if r = CheckDB("foo"); r.OK || !strings.Contains(r.Error, "nomaʼlum") {
		t.Fatalf("%+v", r)
	}
	if r = CheckLog("project shop\n", "shop"); !r.OK || len(r.Warnings) != 0 || r.Project != "shop" {
		t.Fatalf("%+v", r)
	}
	if r = CheckLog("project shop\n", "shop2"); len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "shop2") {
		t.Fatalf("%+v", r)
	}
	if r = CheckLog("project shop\n", ""); len(r.Warnings) != 1 {
		t.Fatalf("%+v", r)
	}
	if r = CheckDB(strings.Repeat("#", MaxSize+1)); r.OK {
		t.Fatal("katta fayl ötdi")
	}
}
