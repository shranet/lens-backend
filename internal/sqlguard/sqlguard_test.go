package sqlguard_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/shranet/lens-backend/internal/sqlguard"
)

func TestAllowed(t *testing.T) {
	for _, sql := range []string{
		"SELECT 1",
		"select id, email from users where created_at > now() - interval '7 days' order by id limit 10",
		"WITH t AS (SELECT id FROM orders) SELECT count(*) FROM t JOIN users u ON u.id = t.id",
		"SELECT * FROM (SELECT a FROM x UNION ALL SELECT b FROM y) s",
		"SELECT status, count(*) FROM payments GROUP BY 1 HAVING count(*) > 2 ORDER BY 2 DESC",
		"VALUES (1), (2)",
		"SELECT 1;",
		"/* izoh */ SELECT 'DELETE FROM users' AS matn -- izoh",
		"SELECT * FROM users u WHERE EXISTS (SELECT * FROM orders o WHERE o.user_id = u.id)",
		"SELECT to_json(u), u.* FROM users u", // maxfiylikni baza huquqlari hal qiladi
		"SELECT ST_AsText(geom) FROM places",
		"SELECT pg_catalog.lower(name) FROM users",
		"SELECT current_date, now(), extract(year FROM created_at) FROM public.orders",
		"SELECT data->>'city', jsonb_each(data) FROM users",
		"SELECT status, string_agg(id::text, ',' ORDER BY id), json_agg(email) FROM users GROUP BY status",
		"WITH t AS (SELECT id FROM orders) SELECT * FROM t WHERE id = ANY (ARRAY[1, 2, 3])",
		"SELECT * FROM users WHERE id IN (SELECT user_id FROM orders)",
		"SELECT E'it\\'s' AS s, $$NOT NOT$$ AS t",
	} {
		if err := sqlguard.CheckSelect(sql); err != nil {
			t.Errorf("%q: %v", sql, err)
		}
	}
}

func TestRejected(t *testing.T) {
	for sql, want := range map[string]string{
		"DELETE FROM users":                                             "SELECT",
		"UPDATE users SET name = 'x'":                                   "SELECT",
		"INSERT INTO users VALUES (1)":                                  "SELECT",
		"SELECT 1; DELETE FROM users":                                   "bitta",
		"WITH d AS (DELETE FROM users RETURNING id) SELECT * FROM d":    "Delete",
		"WITH u AS (UPDATE users SET a = 1 RETURNING *) SELECT 1":       "Update",
		"SELECT * INTO copy FROM users":                                 "INTO",
		"SELECT * FROM users FOR UPDATE":                                "FOR UPDATE",
		"SELECT * FROM users FOR KEY SHARE":                             "FOR UPDATE",
		"SELECT * FROM users WHERE id = $1":                             "parametr",
		"SELECT pg_sleep(100)":                                          "pg_sleep",
		"SELECT * FROM pg_roles":                                        "pg_roles",
		"SELECT * FROM pg_catalog.pg_settings":                          "pg_catalog",
		"SELECT * FROM information_schema.tables":                       "information_schema",
		"SELECT (SELECT rolname FROM pg_roles LIMIT 1)":                 "pg_roles",
		"WITH r AS (SELECT * FROM pg_authid) SELECT 1":                  "pg_authid",
		"SELECT version()":                                              "version",
		"SELECT current_setting('port')":                                "current_setting",
		"SELECT pg_get_viewdef('v'::regclass)":                          "pg_get_viewdef",
		"SELECT current_user":                                           "current_user",
		"SELECT session_user":                                           "current_user",
		"SELECT get_hash(1)":                                            "get_hash",
		"SELECT public.lower(name) FROM users":                          "ichki funksiyalar",
		`SELECT "LOWER"(name) FROM users`:                               "LOWER",
		"SELECT ('SELECT 1'::text).ts_stat":                             "funksiya chaqiruvi",
		"SELECT * FROM ts_stat('SELECT 1')":                             "ts_stat",
		"SELECT pg_catalog.PG_SLEEP(1)":                                 "pg_sleep",
		"SELECT set_config('statement_timeout', '0', false)":            "set_config",
		"SELECT pg_advisory_lock(1)":                                    "pg_advisory_lock",
		"SELECT pg_notify('c', 'x')":                                    "pg_notify",
		"SELECT nextval('users_id_seq')":                                "nextval",
		"SELECT * FROM dblink('host=x', 'select 1') AS t(a int)":        "dblink",
		"SELECT lo_import('/etc/passwd')":                               "lo_import",
		"SET statement_timeout = 0":                                     "SELECT",
		"COMMIT":                                                        "SELECT",
		"COPY users TO PROGRAM 'id'":                                    "SELECT",
		"EXPLAIN ANALYZE DELETE FROM users":                             "SELECT",
		"CALL p()":                                                      "SELECT",
		"DO $$ BEGIN DELETE FROM users; END $$":                         "SELECT",
		"LOCK users":                                                    "SELECT",
		"SELECT g FROM generate_series(1, 10) g":                        "generate_series",
		"SELECT array_agg(md5(g::text)) FROM generate_series(1, 1e7) g": "array_agg",
		"SELECT array_agg(id) FROM users":                               "array_agg",
		"SELECT jsonb_agg(u) FROM users u":                              "jsonb_agg",
		"SELECT jsonb_object_agg(id, email) FROM users":                 "jsonb_object_agg",
		"SELECT format('%999999999s', 'x')":                             "format",
		"SELECT ARRAY(SELECT md5(id::text) FROM users)":                 "ARRAY(SELECT",
		"WITH RECURSIVE t(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM t) SELECT count(*) FROM t": "RECURSIVE",
		"SELEC 1": "tahlil",
		"":        "bitta",
	} {
		err := sqlguard.CheckSelect(sql)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: kutilgan %q, keldi %v", sql, want, err)
		}
	}
}

// Prepare — so'rov server tomonida LIMIT bilan o'raladi; izoh va nuqtali vergul o'ramni buzolmaydi.
func TestPrepare(t *testing.T) {
	for _, sql := range []string{
		"SELECT id FROM users ORDER BY id -- izoh",
		"SELECT 1;",
		"WITH t AS (SELECT 1 AS a) SELECT a FROM t",
		"VALUES (1), (2)",
		"SELECT ') AS x; DELETE FROM users; --' AS s",
	} {
		q, err := sqlguard.Prepare(sql, 201)
		if err != nil {
			t.Fatalf("%q: %v", sql, err)
		}
		if !strings.HasPrefix(q.SQL, "SELECT * FROM (") || !strings.HasSuffix(q.SQL, ") AS lens_q LIMIT 201") {
			t.Errorf("%q → %q", sql, q.SQL)
		}
	}
	if _, err := sqlguard.Prepare("DELETE FROM users", 201); err == nil {
		t.Fatal("DELETE o'raldi")
	}
	// Agent bazada tekshiradigan nomlar: funksiyalar va t.nom, operatorlar, cast turlari.
	q, err := sqlguard.Prepare("SELECT lower(u.name), u.hash_of, 1 + 2, x::text FROM users u, (SELECT 1 AS x) s", 201)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(q.Names.Functions, ","); got != "hash_of,lower,name" {
		t.Errorf("funksiyalar: %s", got)
	}
	if got := strings.Join(q.Names.Operators, ","); got != "+" {
		t.Errorf("operatorlar: %s", got)
	}
	if got := strings.Join(q.Names.Types, ","); got != "text" {
		t.Errorf("turlar: %s", got)
	}
}

// Juda chuqur yoki uzun ifoda parser ga berilmaydi (WASM stek to'lib, parser butunlay buzilardi). Hisob PostgreSQL
// ning o'z tokenizer i bilan — satr, izoh, E'…' hiylalari tokenlarni yashira olmaydi.
func TestDeepInputRejectedBeforeParser(t *testing.T) {
	deep := []string{
		"SELECT " + strings.Repeat("+", 4500) + "1 AS x",
		"SELECT " + strings.Repeat("NOT ", 4500) + "true",
		"SELECT " + strings.Repeat("1+", 4000) + "1",
		"SELECT 1" + strings.Repeat("::a", 3600),
		"SELECT " + strings.Repeat("ARRAY[", 3000) + "1" + strings.Repeat("]", 3000),
		"SELECT " + strings.Repeat("(SELECT ", 2400) + "1" + strings.Repeat(")", 2400),
		"SELECT E'\\'' AS a, " + strings.Repeat("1+", 3600) + "1 AS b, 'x' AS c",
		"SELECT 1 -- c\r, " + strings.Repeat("1+", 3600) + "1",
		"SELECT " + strings.Repeat("1 || ", 3990) + "1",
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 5 {
				for _, sql := range deep {
					if err := sqlguard.CheckSelect(sql); err == nil || !(strings.Contains(err.Error(), "murakkab") || strings.Contains(err.Error(), "chuqur")) {
						t.Errorf("%d belgi: %v", len(sql), err)
					}
				}
			}
		})
	}
	wg.Wait()
	if sqlguard.Broken() {
		t.Fatal("parser buzildi")
	}
	if err := sqlguard.CheckSelect("SELECT 1"); err != nil {
		t.Fatal(err)
	}
}
