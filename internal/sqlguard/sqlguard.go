// Package sqlguard — administrator sörovi bazaga yetmasdan oldin tekşiriladi (owner qarori, 2026-11-02, 2026-11-03;
// lens-docs/16-db-read.md, 19-db-read-config.md). PostgreSQL ning öz parseri (libpg_query, WASM — cgo siz) bilan
// daraxt quriladi:
//   - faqat bitta SELECT; boşqa statement (CTE içidagi DELETE ham), SELECT INTO, FOR UPDATE/SHARE, $1 — rad;
//   - faqat ilova sxemalari: pg_catalog, information_schema, pg_toast, pg_temp va pg_* nomli jadval/view — rad (rol
//     nomlari, sozlamalar, boşqa sessiyalar, funksiya matnlari — AI ga kerak emas; metadata — db_schema da);
//   - funksiyalar — faqat ruxsat röyxati (sof içki funksiyalar); current_user kabi server qiymatlari — rad;
//   - ilova funksiyalari (pg_catalog dan taşqari) rad: SECURITY DEFINER funksiya egasi huquqi bilan yopiq ustunni
//     qaytaradi. Nomi bir xil overload, t.nom atribut yozuvi, ilova operatori va cast ini parser ajrata olmaydi —
//     ularni agent bazada tekşiradi (Query.Names).
//
// Maxfiy ustunlarni yaşiriş bu yerda EMAS — bazaning özida: deploy_readonly ga faqat ruxsat etilgan ustunlarga
// GRANT SELECT (ruvex-deploy pg_ro.sh --project). Yozişni READ ONLY tranzaksiya va rol huquqlari ham töxtatadi.
package sqlguard

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	// maxTokens, maxNesting — parser dan oldin (PostgreSQL ning öz tokenizer i bilan): parser (WASM) ~3500
	// çuqurlikda stek tölib panic qiladi va umumiy xotirasi buziladi; har çuqurlik darajasi kamida bitta token.
	// Odatiy hisobot sörovi bir neça yuz token, qavslar 10 dan kam çuqur.
	maxTokens  = 2000
	maxNesting = 100
	// maxDepth — daraxt aylanişi uçun qöşimça tösiq.
	maxDepth = 1000
)

// catalogSchema — funksiya nomida ruxsat etilgan yagona sxema (parser ham pg_catalog.extract kabi yozadi).
const catalogSchema = "pg_catalog"

var (
	// allowedFuncs — sof içki funksiyalar: yozmaydi, sessiyaga ta'sir qilmaydi, boşqa SQL ni bajarmaydi, server
	// haqida ma'lumot bermaydi, katta qiymatni bir zumda yasamaydi (repeat, lpad, format('%999999s') yöq). Röyxatda
	// yöq — rad. Prod bazani xotirasiz qoldirmaslik uçun (lens-docs/16, "Yuk çegaralari"):
	//   - qator generatori yöq (generate_series; WITH RECURSIVE ham rad) — qatorlar faqat haqiqiy jadvallardan;
	//   - çegarasiz yiğuvçi agregatlar yöq: array_agg, jsonb_agg, jsonb_object_agg (va ARRAY(subquery)) PostgreSQL
	//     da ~134 mln elementgaça xotirani ösib boradi (bir neça GB). string_agg, json_agg, json_object_agg — matn
	//     buferi, PostgreSQL ning özi 1 GB da xato beradi; ular qoladi (agentning 16 MiB natija çegarasi faqat
	//     uzatişni çeklaydi, bazadagi xotirani emas — u statement_timeout, parallel/sörov çegarasi va rol sozlamalari).
	allowedFuncs = setOf(
		// agregatlar va oyna funksiyalari
		"count", "sum", "avg", "min", "max", "string_agg", "json_agg", "json_object_agg", "bool_and", "bool_or", "every", "stddev", "stddev_pop", "stddev_samp", "variance",
		"var_pop", "var_samp", "percentile_cont", "percentile_disc", "mode", "corr", "covar_pop", "covar_samp",
		"row_number", "rank", "dense_rank", "percent_rank", "cume_dist", "ntile", "lag", "lead", "first_value",
		"last_value", "nth_value",
		// matn
		"length", "char_length", "character_length", "octet_length", "bit_length", "lower", "upper", "initcap",
		"substr", "substring", "left", "right", "trim", "btrim", "ltrim", "rtrim", "replace", "translate",
		"split_part", "strpos", "position", "starts_with", "reverse", "concat", "concat_ws", "overlay",
		"regexp_replace", "regexp_match", "regexp_matches", "regexp_like", "regexp_count", "regexp_substr",
		"regexp_instr", "regexp_split_to_array", "regexp_split_to_table", "string_to_array", "string_to_table",
		"array_to_string", "md5", "encode", "decode", "to_hex", "ascii", "chr", "quote_ident", "quote_literal",
		"quote_nullable", "normalize", "is_normalized", "like_escape", "similar_to_escape",
		// son
		"abs", "ceil", "ceiling", "floor", "round", "trunc", "mod", "div", "power", "pow", "sqrt", "cbrt", "exp",
		"ln", "log", "log10", "sign", "width_bucket", "random", "pi", "degrees", "radians", "scale",
		// sana va vaqt
		"now", "clock_timestamp", "statement_timestamp", "transaction_timestamp", "date_trunc", "date_part",
		"extract", "date_bin", "age", "make_date", "make_time", "make_timestamp", "make_timestamptz",
		"make_interval", "justify_days", "justify_hours", "justify_interval", "to_char", "to_date", "to_timestamp",
		"to_number", "timezone", "isfinite", "date_add", "date_subtract", "overlaps",
		// massiv va JSON
		"array_length", "array_upper", "array_lower", "array_ndims", "array_dims", "cardinality", "array_position",
		"array_positions", "array_remove", "array_replace", "array_append", "array_prepend", "array_cat", "unnest",
		"generate_subscripts", "to_json", "to_jsonb", "row_to_json", "array_to_json",
		"json_build_object", "jsonb_build_object", "json_build_array", "jsonb_build_array", "json_object",
		"jsonb_object", "json_extract_path", "json_extract_path_text", "jsonb_extract_path",
		"jsonb_extract_path_text", "json_array_length", "jsonb_array_length", "json_array_elements",
		"json_array_elements_text", "jsonb_array_elements", "jsonb_array_elements_text", "json_each",
		"json_each_text", "jsonb_each", "jsonb_each_text", "json_object_keys", "jsonb_object_keys", "json_typeof",
		"jsonb_typeof", "jsonb_path_query", "jsonb_path_query_array", "jsonb_path_query_first",
		"jsonb_path_exists", "jsonb_path_match", "jsonb_pretty", "jsonb_strip_nulls", "json_strip_nulls",
		"jsonb_set", "jsonb_insert",
		// matn qidiruvi (ts_stat, ts_rewrite — yöq: matndagi SQL ni bajaradi)
		"to_tsvector", "to_tsquery", "plainto_tsquery", "phraseto_tsquery", "websearch_to_tsquery", "ts_rank",
		"ts_rank_cd", "ts_headline", "setweight", "strip", "numnode", "querytree",
		// tur özgartiriş va boşqalar
		"num_nulls", "num_nonnulls", "gen_random_uuid", "date", "text", "int4", "int8", "numeric", "float8", "bool",
		"timestamp", "timestamptz", "interval", "coalesce", "nullif", "greatest", "least",
	)
	// replacedFuncs — yuk sababli olib taşlanganlar: AI ga örniga nima işlatişni aytadi.
	replacedFuncs = map[string]string{
		"generate_series":  "qator generatori prod bazaga yuk beradi; qatorlarni jadvaldan oling",
		"array_agg":        "çegarasiz xotira; string_agg(x::text, ',') yoki json_agg işlating",
		"jsonb_agg":        "çegarasiz xotira; json_agg işlating",
		"jsonb_object_agg": "çegarasiz xotira; json_object_agg işlating",
		"format":           "kenglik (%999999s) katta qiymat yasaydi; concat yoki concat_ws işlating",
	}

	// allowedFuncPrefixes — PostGIS (ST_*): kengaytma funksiyalari (agent ilova funksiyasi tekşiruvida kengaytmaga
	// tegişlilarni hisoblamaydi — ular superuser örnatgan, ilova yozgan SECURITY DEFINER emas).
	allowedFuncPrefixes = []string{"st_"}

	// catalogSchemas — AI murojaat qila olmaydigan sxemalar (va pg_toast*, pg_temp*).
	catalogSchemas = setOf("pg_catalog", "information_schema")
)

// Query — bazaga yuboriladigan tekşirilgan sörov: SELECT * FROM (<sörov>) LIMIT n (qator çegarasi serverda).
type Query struct {
	SQL   string
	Names Names
}

// Names — sörovdagi nomlar, agent bazada tekşiradi (ilova funksiyasi, operatori yoki cast i bölsa — rad).
type Names struct {
	// Functions — çaqirilgan funksiyalar va t.nom atribut yozuvlari (PostgreSQL t.nom ni ustun topilmasa nom(t)
	// deb öqiydi) nomlari.
	Functions []string
	// Operators — işlatilgan operatorlar (=, ||, ->>…).
	Operators []string
	// Types — cast qilingan turlar (x::tur).
	Types []string
}

// CheckSelect — sörov bitta, faqat öqiydigan SELECT bölsa nil; aks holda sababi (administratorga körinadi).
func CheckSelect(sql string) error {
	_, err := parseSelect(sql)
	return err
}

// Prepare — tekşirilgan sörov, server tomonida qator çegarasi bilan. Sörov parser çiqargan körinişda (deparse)
// öraladi — izoh, nuqtali vergul yoki qöştirnoq hiylasi öramni buzolmaydi; öralgan matn ham qayta tekşiriladi.
func Prepare(sql string, limit int) (Query, error) {
	tree, err := parseSelect(sql)
	if err != nil {
		return Query{}, err
	}
	names, err := collectNames(tree)
	if err != nil {
		return Query{}, err
	}
	inner, err := deparse(tree)
	if err != nil {
		return Query{}, fmt.Errorf("SQL qayta yiğilmadi: %w", err)
	}
	wrapped := fmt.Sprintf("SELECT * FROM (%s) AS lens_q LIMIT %d", inner, limit)
	if _, err := parseSelect(wrapped); err != nil {
		return Query{}, fmt.Errorf("SQL öralmadi: %w", err)
	}
	return Query{SQL: wrapped, Names: names}, nil
}

func parseSelect(sql string) (*pg.ParseResult, error) {
	if err := checkSize(sql); err != nil {
		return nil, err
	}
	tree, err := parse(sql)
	if err != nil {
		return nil, fmt.Errorf("SQL tahlil qilinmadi: %w", err)
	}
	if len(tree.GetStmts()) != 1 {
		return nil, fmt.Errorf("faqat bitta sörov (keldi: %d)", len(tree.GetStmts()))
	}
	if tree.GetStmts()[0].GetStmt().GetSelectStmt() == nil {
		return nil, errors.New("faqat SELECT (yoki WITH … SELECT) ruxsat etilgan")
	}
	if err := walk(tree.ProtoReflect(), 0); err != nil {
		return nil, err
	}
	return tree, nil
}

// --- Parser (WASM) himoyasi --------------------------------------------------------------------------------------

// Parser bir vaqtda bitta: har parallel çaqiruv alohida WASM nusxasi (yuzlab MB) yaratadi va xotira qaytmaydi.
// Panic dan keyin uning umumiy xotirasi buziladi (keyingi parse lar xato beradi yoki qotadi) — parser boşqa
// çaqirilmaydi, hamma sörov darhol rad etiladi; Broken() — jarayonni qayta işga tuşiriş uçun.
var (
	parserMu     sync.Mutex
	parserBroken atomic.Bool

	errParserBroken = errors.New("SQL tekşiruvi töxtatildi (parser xatosi) — qayta işga tuşiriş kerak")
)

// Broken — parser panic qilgan: jarayon qayta işga tuşirilişi kerak.
func Broken() bool { return parserBroken.Load() }

// checkSize — parser dan oldin PostgreSQL ning tokenizer i bilan (rekursiv emas): tokenlar soni va qavslar
// çuqurligi. Özimizning lexer yöq — satr, izoh, E'…', $$…$$ ni PostgreSQL özi ajratadi.
func checkSize(sql string) error {
	res, err := guarded(func() (*pg.ScanResult, error) { return pgquery.Scan(sql) })
	if err != nil {
		return fmt.Errorf("SQL tahlil qilinmadi: %w", err)
	}
	tokens, depth := 0, 0
	for _, t := range res.GetTokens() {
		switch t.GetToken() {
		case pg.Token_SQL_COMMENT, pg.Token_C_COMMENT:
			continue
		case pg.Token_ASCII_40, pg.Token_ASCII_91: // ( [
			depth++
			if depth > maxNesting {
				return fmt.Errorf("sörov juda çuqur (qavslar %d dan köp içma-iç) — soddalaştiring", maxNesting)
			}
		case pg.Token_ASCII_41, pg.Token_ASCII_93: // ) ]
			depth = max(depth-1, 0)
		}
		tokens++
		if tokens > maxTokens {
			return fmt.Errorf("sörov juda murakkab (%d dan köp token) — soddalaştiring", maxTokens)
		}
	}
	return nil
}

func parse(sql string) (*pg.ParseResult, error) {
	return guarded(func() (*pg.ParseResult, error) { return pgquery.Parse(sql) })
}

func deparse(tree *pg.ParseResult) (string, error) {
	return guarded(func() (string, error) { return pgquery.Deparse(tree) })
}

// guarded — parser çaqiruvi: bittadan; buzilgan bölsa — çaqirilmaydi; panic — xato va parser buzilgan deb belgilanadi.
func guarded[T any](f func() (T, error)) (res T, err error) {
	if parserBroken.Load() {
		return res, errParserBroken
	}
	parserMu.Lock()
	defer parserMu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			parserBroken.Store(true)
			err = errParserBroken
		}
	}()
	return f()
}

// --- Daraxt tekşiruvi -------------------------------------------------------------------------------------------

func walk(m protoreflect.Message, depth int) error {
	if depth > maxDepth {
		return errors.New("sörov juda çuqur")
	}
	if err := visit(m); err != nil {
		return err
	}
	var err error
	rangeFields(m, func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsList() && fd.Message() != nil:
			l := v.List()
			for i := 0; i < l.Len() && err == nil; i++ {
				err = walk(l.Get(i).Message(), depth+1)
			}
		case !fd.IsList() && !fd.IsMap() && fd.Message() != nil:
			err = walk(v.Message(), depth+1)
		}
		return err == nil
	})
	return err
}

// rangeFields — örnatilgan maydonlar e'lon tartibida. protoreflect Message.Range tartibi ataylab beqaror (har binar
// boşqaça): birinçi topilgan xato (va AI ga matn) har safar bir xil bölişi uçun Range işlatilmaydi.
func rangeFields(m protoreflect.Message, f func(protoreflect.FieldDescriptor, protoreflect.Value) bool) {
	fields := m.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if !m.Has(fd) {
			continue
		}
		if !f(fd, m.Get(fd)) {
			return
		}
	}
}

// walkWith — daraxtni aylanadi (tekşiruvsiz), har tugunda f.
func walkWith(m protoreflect.Message, depth int, f func(protoreflect.Message)) error {
	if depth > maxDepth {
		return errors.New("sörov juda çuqur")
	}
	f(m)
	var err error
	rangeFields(m, func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsList() && fd.Message() != nil:
			l := v.List()
			for i := 0; i < l.Len() && err == nil; i++ {
				err = walkWith(l.Get(i).Message(), depth+1, f)
			}
		case !fd.IsList() && !fd.IsMap() && fd.Message() != nil:
			err = walkWith(v.Message(), depth+1, f)
		}
		return err == nil
	})
	return err
}

func visit(m protoreflect.Message) error {
	name := string(m.Descriptor().Name())
	switch {
	case strings.HasSuffix(name, "Stmt") && name != "SelectStmt" && name != "RawStmt": // RawStmt — parser örami
		return fmt.Errorf("faqat SELECT: %s ruxsat etilmagan", strings.TrimSuffix(name, "Stmt"))
	case name == "IntoClause":
		return errors.New("SELECT INTO ruxsat etilmagan")
	case name == "LockingClause":
		return errors.New("FOR UPDATE/SHARE ruxsat etilmagan")
	case name == "ParamRef":
		return errors.New("parametr ($1) ruxsat etilmagan — qiymatni sörovga yozing")
	}
	switch n := m.Interface().(type) {
	case *pg.FuncCall:
		return checkFunc(n.GetFuncname())
	case *pg.RangeVar:
		return checkRelation(n.GetSchemaname(), n.GetRelname())
	case *pg.WithClause:
		if n.GetRecursive() {
			return errors.New("WITH RECURSIVE ruxsat etilmagan (çegarasiz qator generatori)")
		}
	case *pg.SubLink:
		if n.GetSubLinkType() == pg.SubLinkType_ARRAY_SUBLINK {
			return errors.New("ARRAY(SELECT …) ruxsat etilmagan — string_agg yoki oddiy qatorlar bilan oling")
		}
	case *pg.SQLValueFunction:
		if n.GetOp() >= pg.SQLValueFunctionOp_SVFOP_CURRENT_ROLE { // current_user, session_user, current_catalog…
			return errors.New("server/sessiya qiymatlari (current_user, current_catalog…) ruxsat etilmagan")
		}
	case *pg.A_Indirection:
		// (ifoda).nom — PostgreSQL uni nom(ifoda) funksiya çaqiruvi deb öqişi mumkin (istalgan tur) — ruxsat
		// röyxatini çetlab ötadi. Faqat (ifoda).* va [indeks].
		for _, ind := range n.GetIndirection() {
			if f := ind.GetString_().GetSval(); f != "" {
				return fmt.Errorf("(ifoda).%s ruxsat etilmagan — PostgreSQL uni funksiya çaqiruvi deb öqişi mumkin", f)
			}
		}
	}
	return nil
}

// checkRelation — faqat ilova sxemalari: katalog (pg_catalog, information_schema, pg_toast*, pg_temp*) va sxemasiz
// pg_* nomlar (pg_roles, pg_settings… — search_path da pg_catalog birinçi) — rad.
func checkRelation(schema, name string) error {
	ls, ln := strings.ToLower(schema), strings.ToLower(name)
	if catalogSchemas[ls] || strings.HasPrefix(ls, "pg_") || (schema == "" && strings.HasPrefix(ln, "pg_")) {
		return fmt.Errorf("%s — tizim katalogi ruxsat etilmagan (metadata: db_schema)", strings.TrimPrefix(schema+"."+name, "."))
	}
	return nil
}

// checkFunc — faqat ruxsat röyxatidagi funksiya, sxemasiz yoki pg_catalog bilan. Nomi registri saqlanadi:
// "LOWER"(x) — içki lower emas, boşqa (ilova) funksiya.
func checkFunc(parts []*pg.Node) error {
	var names []string
	for _, p := range parts {
		names = append(names, p.GetString_().GetSval())
	}
	if len(names) == 0 {
		return errors.New("funksiya nomi yöq")
	}
	fn := names[len(names)-1]
	if len(names) > 2 || (len(names) == 2 && names[0] != catalogSchema) {
		return fmt.Errorf("%s() — faqat içki funksiyalar (sxemasiz yoki pg_catalog.)", strings.Join(names, "."))
	}
	if allowedFuncs[fn] {
		return nil
	}
	for _, p := range allowedFuncPrefixes {
		if strings.HasPrefix(fn, p) {
			return nil
		}
	}
	if hint, ok := replacedFuncs[fn]; ok {
		return fmt.Errorf("%s() funksiyasi ruxsat etilmagan — %s", fn, hint)
	}
	return fmt.Errorf("%s() funksiyasi ruxsat etilmagan (faqat sof içki funksiyalar röyxati)", fn)
}

// collectNames — agent bazada tekşiradigan nomlar (Query.Names), takrorsiz.
func collectNames(tree *pg.ParseResult) (Names, error) {
	funcs, ops, types := map[string]bool{}, map[string]bool{}, map[string]bool{}
	err := walkWith(tree.ProtoReflect(), 0, func(m protoreflect.Message) {
		switch n := m.Interface().(type) {
		case *pg.FuncCall:
			if f := n.GetFuncname(); len(f) > 0 {
				funcs[f[len(f)-1].GetString_().GetSval()] = true
			}
		case *pg.ColumnRef:
			if f := n.GetFields(); len(f) >= 2 && f[len(f)-1].GetString_() != nil {
				funcs[f[len(f)-1].GetString_().GetSval()] = true
			}
		case *pg.A_Expr:
			if o := n.GetName(); len(o) > 0 {
				ops[o[len(o)-1].GetString_().GetSval()] = true
			}
		case *pg.TypeCast:
			if t := n.GetTypeName().GetNames(); len(t) > 0 {
				types[t[len(t)-1].GetString_().GetSval()] = true
			}
		}
	})
	return Names{Functions: sortedKeys(funcs), Operators: sortedKeys(ops), Types: sortedKeys(types)}, err
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}
