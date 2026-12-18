package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/pyrun"
	"github.com/shranet/lens-backend/internal/sqlguard"
)

// stubProxy — proksi soxta bazasi bilan: sörovlarni eslab qoladi, turli turdagi ustunlar qaytaradi.
func stubProxy(t *testing.T, dir string) (*pyProxy, *[]string) {
	t.Helper()
	var seen []string
	px := &pyProxy{ctx: context.Background(), dbs: []string{"shop"}, mode: pyrun.Modes[0]}
	px.exec = func(_ context.Context, db string, q sqlguard.Query) (pyResult, error) {
		seen = append(seen, db+": "+q.SQL)
		return pyResult{
			Columns: []string{"id", "price", "created_at", "paid", "meta", "name"},
			Types:   []string{"int8", "numeric", "timestamptz", "bool", "jsonb", "text"},
			Rows: [][]any{
				{"1", "10.5", "2026-12-01 10:00:00+05", "t", `{"k": 1}`, "a"},
				{"2", "20", "2026-12-02 10:00:00+05", "f", nil, nil},
				{"3", "30.5", "2026-12-03 10:00:00+05", nil, `{"k": 3}`, "c"},
			},
		}, nil
	}
	ln, err := net.Listen("unix", filepath.Join(dir, pyrun.SocketName))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(filepath.Join(dir, pyrun.SocketName), 0o666)
	hs := &http.Server{Handler: px.routes()}
	go func() { _ = hs.Serve(ln) }()
	t.Cleanup(func() { _ = hs.Close() })
	return px, &seen
}

func TestPyProxy(t *testing.T) {
	dir := t.TempDir()
	px, seen := stubProxy(t, dir)
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, pyrun.SocketName))
	}}}
	post := func(path string, body any) (int, map[string]any) {
		raw, _ := json.Marshal(body)
		resp, err := c.Post("http://slens"+path, "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if code, out := post("/databases", map[string]any{}); code != 200 || len(out["databases"].([]any)) != 1 {
		t.Fatalf("databases: %d %v", code, out)
	}
	for sql, frag := range map[string]string{
		"UPDATE orders SET paid = true": "rad etildi",
		"SELECT pg_sleep(100)":          "rad etildi",
		"SET statement_timeout = 0":     "rad etildi",
		"SELECT 1; SELECT 2":            "rad etildi",
		"":                              "böş",
	} {
		if code, out := post("/query", map[string]string{"db": "shop", "sql": sql}); code != 400 || !strings.Contains(out["error"].(string), frag) {
			t.Errorf("%q: %d %v", sql, code, out)
		}
	}
	if code, out := post("/query", map[string]string{"db": "boshqa", "sql": "SELECT 1"}); code != 400 || !strings.Contains(out["error"].(string), "ruxsat etilmagan") {
		t.Fatalf("boşqa baza: %d %v", code, out)
	}
	if len(*seen) != 0 {
		t.Fatalf("rad etilganlar bazaga ketdi: %v", *seen)
	}
	code, out := post("/query", map[string]string{"db": "shop", "sql": "SELECT id FROM orders"})
	if code != 200 || len(out["rows"].([]any)) != 3 || !strings.Contains((*seen)[0], "LIMIT") {
		t.Fatalf("query: %d %v %v", code, out, *seen)
	}
	px.queries = px.mode.MaxQueries
	if code, out := post("/query", map[string]string{"db": "shop", "sql": "SELECT 1"}); code != 400 || !strings.Contains(out["error"].(string), "sörov") {
		t.Fatalf("sörovlar çegarasi: %d %v", code, out)
	}
	if q, r := px.stats(); q != px.mode.MaxQueries || r != 3 {
		t.Fatalf("stats: %d %d", q, r)
	}
}

// TestPythonDocker — haqiqiy image va konteyner (tarmoqsiz, faqat öqiş): slens.py, turlar, scipy, tarmoq va yoziş
// yöqligi. Faqat SLENS_DOCKER_TEST=1 da (docker va image yiğiş kerak).
func TestPythonDocker(t *testing.T) {
	if os.Getenv("SLENS_DOCKER_TEST") != "1" {
		t.Skip("SLENS_DOCKER_TEST=1 bilan işga tuşiring")
	}
	ctx := context.Background()
	image := pyrun.Image()
	if exec.Command("docker", "image", "inspect", image).Run() != nil {
		bdir, err := writeContext(t.TempDir(), "py-", pyrun.BuildFiles())
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("docker", "build", "-q", "-t", image, bdir).CombinedOutput(); err != nil {
			t.Fatalf("build: %v %s", err, out)
		}
	}
	dir := t.TempDir()
	_ = os.Chmod(dir, 0o755)
	stubProxy(t, dir)
	code := `
import socket
from slens import databases, query, query_df, QueryError
import scipy.stats as st
print("dbs", databases())
df = query_df("shop", "SELECT * FROM orders")
print("dtypes", df["id"].dtype, df["price"].dtype, str(df["created_at"].dtype), df["paid"].dtype)
print("sum", df["price"].sum(), "paid", int(df["paid"].sum()), "meta", df["meta"][0]["k"], "nulls", int(df["name"].isna().sum()))
print("ttest", round(float(st.ttest_1samp(df["price"].astype(float), 0).pvalue), 3) < 1)
print("rows", len(query("shop", "SELECT 1")))
try:
    query("boshqa", "SELECT 1")
except QueryError as e:
    print("err", "ruxsat etilmagan" in str(e))
try:
    socket.create_connection(("1.1.1.1", 53), timeout=3)
    print("net", "oçiq")
except OSError:
    print("net", "yoq")
try:
    open("/etc/x", "w")
    print("fs", "yoziladi")
except OSError:
    print("fs", "faqat-oqish")
`
	std := pyrun.Modes[0]
	cctx, cancel := context.WithTimeout(ctx, std.Timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "docker", append([]string{"run", "--rm", "-i", "--network", "none", "--read-only",
		"--tmpfs", "/tmp:rw,size=128m,uid=1000,gid=1000", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--memory", std.Memory, "--memory-swap", std.Memory, "--pids-limit", pyrun.Pids,
		"--mount", "type=bind,src=" + dir + ",dst=" + pyrun.SocketDir + ",readonly", image}, pyrun.Args()...)...)
	cmd.Stdin = strings.NewReader(code)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	for _, want := range []string{"dbs ['shop']", "dtypes Int64 float64 datetime64", "boolean", "sum 61.0 paid 1 meta 1 nulls 1",
		"ttest True", "rows 3", "err True", "net yoq", "fs faqat-oqish"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%q yöq:\n%s", want, out)
		}
	}
}

// Fondagi işlar: holat (yuryapti, natija, nomaʼlum — lost), log bölaklari (UTF-8 çegarasida), töxtatiş, eski loglar.
func TestPyJobs(t *testing.T) {
	a := New(Config{StateDir: t.TempDir()}, slog.New(slog.DiscardHandler))
	running, done := "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	ctx, cancel := context.WithCancel(context.Background())
	a.pyJobs.put(running, &pyJob{cancel: cancel, done: make(chan struct{})})
	for _, id := range []string{running, done} {
		if err := os.MkdirAll(a.pyLogDir(id), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeFileAtomic(filepath.Join(a.pyLogDir(done), pyResultFile), agentapi.PythonResult{Status: agentapi.PythonOK, Stdout: "42"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.pyStatus([]string{running, done, "cccccccccccc"})
	if err != nil || !st.Jobs[0].Running || st.Jobs[1].Result.Stdout != "42" || st.Jobs[2].Result.Status != agentapi.PythonLost {
		t.Fatalf("status: %+v %v", st, err)
	}
	if _, err := a.pyStatus([]string{"../../etc"}); err == nil {
		t.Fatal("yaroqsiz id qabul qilindi")
	}

	// Log: yurayotgan işda oxirgi tugallanmagan belgi keyingi bölakka qoladi.
	text := "salom öğ"
	if err := os.WriteFile(filepath.Join(a.pyLogDir(running), agentapi.PythonStdout), []byte(text[:len(text)-1]), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := a.pyLog(agentapi.PythonLogRequest{ID: running, Stream: agentapi.PythonStdout})
	if err != nil || l.Data != "salom ö" || l.Next != int64(len("salom ö")) || !l.Running {
		t.Fatalf("log: %+v %v", l, err)
	}
	for _, bad := range []agentapi.PythonLogRequest{{ID: running, Stream: "env"}, {ID: "x/../y", Stream: "stdout"}, {ID: running, Stream: "stdout", Offset: -1}} {
		if _, err := a.pyLog(bad); err == nil {
			t.Fatalf("%+v qabul qilindi", bad)
		}
	}

	if err := a.pyKill(agentapi.PythonJobRequest{ID: running}); err != nil || ctx.Err() == nil || !a.pyJobs.get(running).killed.Load() {
		t.Fatalf("kill: %v", err)
	}
	old := time.Now().Add(-pyrun.LogKeep - time.Hour)
	_ = os.Chtimes(a.pyLogDir(done), old, old)
	_ = os.Chtimes(a.pyLogDir(running), old, old)
	a.pyClean(time.Now())
	if _, err := os.Stat(a.pyLogDir(done)); err == nil {
		t.Fatal("eski log öçmadi")
	}
	if _, err := os.Stat(a.pyLogDir(running)); err != nil {
		t.Fatal("yurayotgan iş logi öçdi")
	}
}
