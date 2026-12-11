package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shranet/lens-backend/internal/pyrun"
	"github.com/shranet/lens-backend/internal/sqlguard"
)

// stubProxy — proksi soxta bazasi bilan: so'rovlarni eslab qoladi, turli turdagi ustunlar qaytaradi.
func stubProxy(t *testing.T, dir string) (*pyProxy, *[]string) {
	t.Helper()
	var seen []string
	px := &pyProxy{ctx: context.Background(), dbs: []string{"shop"}}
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
		"":                              "bóş",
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
	px.queries = pyrun.MaxQueries
	if code, out := post("/query", map[string]string{"db": "shop", "sql": "SELECT 1"}); code != 400 || !strings.Contains(out["error"].(string), "so'rov") {
		t.Fatalf("so'rovlar çegarasi: %d %v", code, out)
	}
	if q, r := px.stats(); q != pyrun.MaxQueries || r != 3 {
		t.Fatalf("stats: %d %d", q, r)
	}
}

// TestPythonDocker — haqiqiy image va konteyner (tarmoqsiz, faqat óqiş): slens.py, turlar, scipy, tarmoq va yoziş
// yóqligi. Faqat SLENS_DOCKER_TEST=1 da (docker va image yiǵiş kerak).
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
    print("net", "ochiq")
except OSError:
    print("net", "yoq")
try:
    open("/etc/x", "w")
    print("fs", "yoziladi")
except OSError:
    print("fs", "faqat-oqish")
`
	cctx, cancel := context.WithTimeout(ctx, pyrun.Timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "docker", append([]string{"run", "--rm", "-i", "--network", "none", "--read-only",
		"--tmpfs", "/tmp:rw,size=128m,uid=1000,gid=1000", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--memory", pyrun.Memory, "--memory-swap", pyrun.Memory, "--pids-limit", pyrun.Pids,
		"--mount", "type=bind,src=" + dir + ",dst=" + pyrun.SocketDir + ",readonly", image}, pyrun.Args()...)...)
	cmd.Stdin = strings.NewReader(code)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	for _, want := range []string{"dbs ['shop']", "dtypes Int64 float64 datetime64", "boolean", "sum 61.0 paid 1 meta 1 nulls 1",
		"ttest True", "rows 3", "err True", "net yoq", "fs faqat-oqish"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%q yóq:\n%s", want, out)
		}
	}
}
