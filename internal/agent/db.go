package agent

// Prod bazani faqat öqiş (ruvex-lens deployagent/db.go dan). Server — backend dan (admin biriktirgan), ruxsat etilgan
// bazalar — admin qöllagan db-read.conf matnidan (git dagi emas). Ulaniş maʼlumoti — serverdan (cmd_readonly_session:
// har safar yangi parol, PostgreSQL da 10 daqiqa amal qiladi, agentda faqat RAM da 9 daqiqa), serverga — ssh -L tunnel. Sörov READ ONLY tranzaksiyada, bitta statement, vaqt va hajm çeklangan. Maxfiy
// ustunlarni bazaning özi yaşiradi (deploy_readonly ga faqat ruxsat etilgan ustunlarga GRANT).
// Bu yerdagi SQL — begona (proyekt) bazasiga katalog sörovlari, sqlc ga tegişli emas.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/readconf"
	"github.com/shranet/lens-backend/internal/sqlguard"
)

const (
	dbJobTimeout     = 25 * time.Second
	statementTimeout = 15 * time.Second
	credTTL          = 9 * time.Minute
	credTimeout      = 20 * time.Second
	rollbackTimeout  = 2 * time.Second
	dbConnectTimeout = 8 * time.Second
	dbMaxRows        = 200
	dbMaxCell        = 500
	dbMaxBytes       = 1 << 20
	dbMaxWireBytes   = 16 << 20
	dbMaxSchemaRows  = 2000
	dbMaxSQL         = 20_000
	dbNull           = "NULL"
	authFailedCode   = "28P01"
	pgNoDatabaseCode = "3D000"
)

var errWireCap = fmt.Errorf("natija juda katta (%d MB dan ortiq) — kamroq ustun yoki qisqaroq qiymat sörang", dbMaxWireBytes>>20)

const (
	// appObjectsSQL — sörovdagi nomlardan ilova obyektlari (pg_catalog dan taşqari, kengaytmaga tegişli emas):
	// SECURITY DEFINER ilova funksiyasi egasi huquqi bilan yopiq ustunni qaytaradi — bunday nom bölsa rad.
	appObjectsSQL = `WITH app AS (
  SELECT p.oid, p.proname FROM pg_proc p
  WHERE p.pronamespace <> 'pg_catalog'::regnamespace
    AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')
)
SELECT kind, name FROM (
  SELECT 'funksiya' AS kind, proname::text AS name FROM app WHERE proname = ANY($1)
  UNION ALL
  SELECT 'operator', o.oprname::text FROM pg_operator o JOIN app ON app.oid = o.oprcode WHERE o.oprname = ANY($2)
  UNION ALL
  SELECT 'cast', t.typname::text FROM pg_cast c JOIN app ON app.oid = c.castfunc JOIN pg_type t ON t.oid = c.casttarget
  WHERE t.typname = ANY($3)
) s LIMIT 1`
	listDatabasesSQL = `SELECT datname::text FROM pg_database
WHERE datallowconn AND NOT datistemplate AND datname = ANY($1) ORDER BY datname`
	// schemaSQL — rol öqiy oladigan narsalar: jadval, ustunlar, indekslar (yopiq ustun nomi körinmaydi).
	schemaSQL = `WITH cols AS (
  SELECT c.oid AS relid, format('%I.%I', n.nspname, c.relname) AS obj, c.relkind, a.attnum, a.attname::text AS name,
         format_type(a.atttypid, a.atttypmod) AS typ, NOT a.attnotnull AS nullable,
         pg_get_expr(d.adbin, d.adrelid) AS def, col_description(c.oid, a.attnum) AS cmt
  FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
  JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
  LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
  WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND NOT c.relispartition
    AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'
    AND has_column_privilege(c.oid, a.attnum, 'SELECT')
), rels AS (SELECT DISTINCT relid, obj, relkind FROM cols)
SELECT tur, obj, name, typ, nullable, def, cmt FROM (
  SELECT 0 AS o, 0 AS k, 'jadval' AS tur, r.obj, NULL AS name,
         CASE r.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'matview' WHEN 'f' THEN 'foreign'
           ELSE format('~%s qator', greatest(c.reltuples, 0)::bigint) END AS typ,
         NULL AS nullable, NULL AS def, obj_description(r.relid, 'pg_class') AS cmt
  FROM rels r JOIN pg_class c ON c.oid = r.relid
  UNION ALL
  SELECT 1, attnum, 'ustun', obj, name, typ, CASE WHEN nullable THEN 'NULL' ELSE 'NOT NULL' END, def, cmt FROM cols
  UNION ALL
  SELECT 2, 0, 'indeks', r.obj, i.relname::text, pg_get_indexdef(x.indexrelid), NULL, NULL, NULL
  FROM rels r JOIN pg_index x ON x.indrelid = r.relid JOIN pg_class i ON i.oid = x.indexrelid
  WHERE x.indexprs IS NULL AND x.indpred IS NULL
    AND NOT EXISTS (SELECT 1 FROM unnest(x.indkey) k WHERE NOT has_column_privilege(r.relid, k, 'SELECT'))
) s ORDER BY obj, o, k, name LIMIT $1`
)

func failure(code, msg string) *agentapi.Failure { return &agentapi.Failure{Code: code, Message: msg} }

const (
	msgUnreachable = "Prod serverga hozir ulanib bölmadi. Keyinroq qayta urinib köring; takrorlansa owner ga ayting."
)

// handleDB — bitta sörov (list, schema, query).
func (a *Agent) handleDB(ctx context.Context, req agentapi.DBRequest) (agentapi.DBResult, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, dbJobTimeout)
	defer cancel()
	if req.Folder != "" && !ValidFolder(req.Folder) {
		return agentapi.DBResult{}, failure(agentapi.CodeRejected, "proyekt papkasi nomi yaroqsiz")
	}
	if strings.TrimSpace(req.Conf) == "" {
		return agentapi.DBResult{}, failure(agentapi.CodeNotConfigured,
			"Bu proyekt uçun prod bazani öqiş yoqilmagan (db-read.conf admin tomonidan qöllanmagan).")
	}
	conf, err := readconf.ParseDB(req.Conf)
	if err != nil {
		return agentapi.DBResult{}, failure(agentapi.CodeConfigInvalid, "qöllangan db-read.conf xato: "+err.Error())
	}
	srv, err := checkServer(req.Server)
	if err != nil {
		return agentapi.DBResult{}, err
	}
	var database string
	switch req.Kind {
	case agentapi.DBKindList:
	case agentapi.DBKindSchema, agentapi.DBKindQuery:
		if !readconf.PGName.MatchString(req.DB) || !slices.Contains(conf.DBs, req.DB) {
			return agentapi.DBResult{}, failure(agentapi.CodeRejected, fmt.Sprintf("baza %q — bu proyektga ruxsat etilmagan (ruxsat: %s)",
				req.DB, strings.Join(conf.DBs, ", ")))
		}
		database = req.DB
	default:
		return agentapi.DBResult{}, failure(agentapi.CodeRejected, "sörov turi yaroqsiz")
	}
	var query sqlguard.Query
	if req.Kind == agentapi.DBKindQuery {
		sql := strings.TrimSpace(req.SQL)
		if sql == "" || len(sql) > dbMaxSQL || !utf8.ValidString(sql) || strings.ContainsRune(sql, 0) {
			return agentapi.DBResult{}, failure(agentapi.CodeRejected, "SQL böş yoki juda uzun")
		}
		if query, err = sqlguard.Prepare(sql, dbMaxRows+1); err != nil {
			return agentapi.DBResult{}, failure(agentapi.CodeRejected, "rad etildi: "+err.Error())
		}
	}
	var res agentapi.DBResult
	err = a.readTx(ctx, srv, conf.DBs, database, statementTimeout, func(tx pgx.Tx) error {
		switch req.Kind {
		case agentapi.DBKindList:
			rows, err := tx.Query(ctx, listDatabasesSQL, conf.DBs)
			if err != nil {
				return pgError(err)
			}
			names, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return pgError(err)
			}
			res = agentapi.DBResult{Databases: names, Columns: []string{}, Rows: [][]string{}}
			return nil
		case agentapi.DBKindSchema:
			rows, err := tx.Query(ctx, schemaSQL, dbMaxSchemaRows+1)
			res, err = collect(rows, err, dbMaxSchemaRows)
			return err
		default:
			if err := checkAppObjects(ctx, tx, query.Names); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, query.SQL, pgx.QueryResultFormats{pgx.TextFormatCode})
			res, err = collect(rows, err, dbMaxRows)
			return err
		}
	})
	if err != nil {
		return res, err
	}
	res.Millis = time.Since(start).Milliseconds()
	return res, nil
}

// readTx — bazaga ulaniş, READ ONLY tranzaksiya, statement_timeout; fn dan keyin rollback (heç narsa yozilmaydi).
func (a *Agent) readTx(ctx context.Context, srv target, dbs []string, database string, stmt time.Duration, fn func(tx pgx.Tx) error) error {
	conn, closeFn, err := a.connect(ctx, srv, dbs, database)
	if err != nil {
		return err
	}
	defer closeFn()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return pgError(err)
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
		defer cancel()
		_ = tx.Rollback(rctx)
	}()
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = "+strconv.FormatInt(stmt.Milliseconds(), 10)); err != nil {
		return pgError(err)
	}
	return fn(tx)
}

func checkAppObjects(ctx context.Context, tx pgx.Tx, n sqlguard.Names) error {
	if len(n.Functions)+len(n.Operators)+len(n.Types) == 0 {
		return nil
	}
	var kind, name string
	err := tx.QueryRow(ctx, appObjectsSQL, n.Functions, n.Operators, n.Types).Scan(&kind, &name)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return pgError(err)
	}
	return failure(agentapi.CodeRejected, fmt.Sprintf("rad etildi: %s %q — ilova obyekti (egasi huquqi bilan yopiq maʼlumotni qaytarişi mumkin)", kind, name))
}

// connect — sörangan bazaga; röyxat (database böş) — conf dagi bazalardan birinçi mavjudiga (pg_hba faqat
// şularga ruxsat beradi).
func (a *Agent) connect(ctx context.Context, server target, dbs []string, database string) (*pgx.Conn, func(), error) {
	if database != "" {
		return a.vdsConnect(ctx, server, database)
	}
	var err error
	for _, name := range dbs {
		var conn *pgx.Conn
		var closeFn func()
		if conn, closeFn, err = a.vdsConnect(ctx, server, name); err == nil {
			return conn, closeFn, nil
		}
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != pgNoDatabaseCode {
			return nil, nil, err
		}
	}
	return nil, nil, err
}

func (a *Agent) vdsConnect(ctx context.Context, server target, database string) (*pgx.Conn, func(), error) {
	cr, err := a.readonlyCreds(ctx, server)
	if err != nil {
		return nil, nil, err
	}
	t, release, err := a.tunnels.acquire(ctx, a, server)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := pgx.ParseConfig("")
	if err != nil {
		release()
		return nil, nil, err
	}
	cfg.Host, cfg.User, cfg.Password, cfg.Database = "127.0.0.1", cr.user, cr.password, database
	cfg.ConnectTimeout = dbConnectTimeout
	cfg.RuntimeParams = map[string]string{"application_name": "slens-agent", "default_transaction_read_only": "on"}
	cfg.TLSConfig, cfg.Fallbacks = nil, nil
	cfg.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "unix", t.sock)
		if err != nil {
			return nil, err
		}
		return &cappedConn{Conn: c, left: dbMaxWireBytes}, nil
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == authFailedCode {
			a.creds.drop(server.addr())
		}
		release()
		return nil, nil, pgError(err)
	}
	return conn, func() {
		cctx, cancel := context.WithTimeout(context.Background(), rollbackTimeout)
		defer cancel()
		_ = conn.Close(cctx)
		release()
	}, nil
}

// cappedConn — serverdan öqiladigan baytlar çegarasi.
type cappedConn struct {
	net.Conn
	left int64
}

func (c *cappedConn) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errWireCap
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.Conn.Read(p)
	c.left -= int64(n)
	return n, err
}

// collect — maxRows qator, katak dbMaxCell belgi, jami dbMaxBytes (JSON hajmi).
func collect(rows pgx.Rows, err error, maxRows int) (agentapi.DBResult, error) {
	if err != nil {
		return agentapi.DBResult{}, pgError(err)
	}
	defer rows.Close()
	res := agentapi.DBResult{Columns: []string{}, Rows: [][]string{}}
	fields := rows.FieldDescriptions()
	size := 0
	for _, f := range fields {
		res.Columns = append(res.Columns, f.Name)
		size += jsonSize(f.Name)
	}
	for rows.Next() {
		if len(res.Rows) >= maxRows {
			res.Truncated = true
			break
		}
		raw := rows.RawValues()
		row := make([]string, len(raw))
		for i, v := range raw {
			row[i] = cell(v, fields[i].Format, dbMaxCell)
			size += jsonSize(row[i])
		}
		if size > dbMaxBytes {
			res.Truncated = true
			break
		}
		res.Rows = append(res.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return agentapi.DBResult{}, pgError(err)
	}
	return res, nil
}

func jsonSize(s string) int {
	n := len(s) + 3
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			n++
		case c < 0x20:
			n += 5
		case c == 0xE2 && i+2 < len(s) && s[i+1] == 0x80 && (s[i+2] == 0xA8 || s[i+2] == 0xA9):
			n += 3
		}
	}
	return n
}

func cell(v []byte, format int16, maxCell int) string {
	switch {
	case v == nil:
		return dbNull
	case format != pgx.TextFormatCode:
		return fmt.Sprintf("<%d bayt>", len(v))
	}
	s := strings.ToValidUTF8(string(v), "?")
	n := 0
	for i := range s {
		if n == maxCell {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

// pgError — tuşunarli matn: PostgreSQL xabari (sirsiz), boşqasi — umumiy.
func pgError(err error) error {
	var f *agentapi.Failure
	if errors.As(err, &f) {
		return f
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return &pgFailure{pg: pg}
	}
	switch {
	case errors.Is(err, errWireCap):
		return failure(agentapi.CodeRejected, errWireCap.Error())
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return failure(agentapi.CodeInternal, "sörov vaqti tugadi")
	}
	return failure(agentapi.CodeInternal, "baza: "+short(err.Error()))
}

// pgFailure — PostgreSQL xatosi (kod böyiça tekşiriş uçun asli içida).
type pgFailure struct{ pg *pgconn.PgError }

func (e *pgFailure) Error() string { return "PostgreSQL " + e.pg.Code + ": " + e.pg.Message }
func (e *pgFailure) Unwrap() error { return e.pg }

// pgCreds — deploy_readonly (faqat RAM da). until — keş muddati, serverUntil — PostgreSQL dagi VALID UNTIL.
type pgCreds struct {
	user, password     string
	until, serverUntil time.Time
}

// credCache — server böyiça; fetching — server başiga bitta olinayotgan sörov.
type credCache struct {
	mu       sync.Mutex
	m        map[string]pgCreds
	fetching map[string]chan struct{}
}

func (c *credCache) begin(server string) (cr pgCreds, cached bool, wait chan struct{}, mine bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cr, ok := c.m[server]; ok && time.Now().Before(cr.until) {
		return cr, true, nil, false
	}
	if ch, ok := c.fetching[server]; ok {
		return pgCreds{}, false, ch, false
	}
	if c.fetching == nil {
		c.fetching = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	c.fetching[server] = ch
	return pgCreds{}, false, ch, true
}

func (c *credCache) end(server string, ch chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.fetching, server)
	close(ch)
}

func (c *credCache) put(server string, cr pgCreds) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]pgCreds{}
	}
	c.m[server] = cr
}

func (c *credCache) drop(server string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, server)
}

// readonlyCreds — serverdan yangi sessiya paroli (cmd_readonly_session); natija logga tuşmaydi. Keş — server
// manzili böyiça, credTTL (parol serverda 10 daqiqa amal qiladi — tugaşidan oldin yangisi olinadi).
func (a *Agent) readonlyCreds(ctx context.Context, srv target) (pgCreds, error) {
	server := srv.addr()
	for {
		cr, cached, ch, mine := a.creds.begin(server)
		if cached {
			return cr, nil
		}
		if mine {
			defer a.creds.end(server, ch)
			break
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return pgCreds{}, pgError(ctx.Err())
		}
	}
	ctx, cancel := context.WithTimeout(ctx, credTimeout)
	defer cancel()
	start := time.Now()
	run, err := a.runRemote(ctx, srv, "readonly_session", libsPG, nil)
	if err != nil {
		return pgCreds{}, a.remoteErr("bazaga kiriş parolini oliş", err)
	}
	switch run.code {
	case 0:
	case 255:
		a.log.Warn("readonly_session: ssh", "server", server, "stderr", tail(run.stderr, 500))
		return pgCreds{}, sshFail(run.stderr)
	case 3:
		return pgCreds{}, failure(agentapi.CodeServerNoRoot, "Serverga kiriş huquqi yetarli emas — owner ga ayting.")
	case 4:
		return pgCreds{}, failure(agentapi.CodePGDown, "Prod PostgreSQL işlamayapti yoki örnatilmagan — owner ga ayting.")
	case 5:
		return pgCreds{}, failure(agentapi.CodeRoleMissing, "Prod bazada öqiş roli hali sozlanmagan — admin panelda «Qöllaş» ni bossin.")
	default:
		return pgCreds{}, a.internal(fmt.Sprintf("bazaga kiriş parolini oliş: skript %d kod bilan tugadi", run.code), errors.New(lastOut(run)))
	}
	cr, err := parseSession(run.stdout)
	if err != nil {
		return pgCreds{}, a.internal("bazaga kiriş parolini oliş", err)
	}
	// Muddat — öz soatimiz böyiça (server soati farq qilişi mumkin), serverdagi muddatdan oşmaydi.
	cr.until = start.Add(credTTL)
	if !cr.serverUntil.IsZero() && cr.serverUntil.Before(time.Now().Add(credTTL)) {
		a.log.Warn("readonly_session: server muddati qisqa", "server", server, "until", cr.serverUntil)
	}
	a.creds.put(server, cr)
	return cr, nil
}

// parseSession — cmd_readonly_session çiqişi: PG_READONLY_USER, PG_READONLY_PASSWORD, PG_READONLY_UNTIL (RFC3339).
func parseSession(out string) (pgCreds, error) {
	var cr pgCreds
	for line := range strings.SplitSeq(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "PG_READONLY_USER":
			cr.user = v
		case "PG_READONLY_PASSWORD":
			cr.password = v
		case "PG_READONLY_UNTIL":
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				cr.serverUntil = t
			}
		}
	}
	if cr.user == "" || cr.password == "" {
		return cr, errors.New("skript çiqişida PG_READONLY_USER yoki PG_READONLY_PASSWORD yöq")
	}
	return cr, nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
