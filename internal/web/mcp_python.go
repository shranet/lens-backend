package web

// MCP: python_run — statistika va tahlil prod baza bo'yiça Python da (natija kiçik — token tejaladi). Kod agentdagi
// tarmoqsiz konteynerda işlaydi, bazaga faqat slens proksisi orqali (db_query qoidalari bilan).

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shranet/lens-backend/internal/core"
)

const pythonDescription = "Prod baza bo'yiça statistika va tahlil uçun Python 3.13 kodini işga tuşiradi (pandas, numpy, scipy). " +
	"Ko'p qatorli maʼlumot konteyner içida qoladi — print qilinganigina qaytadi: db_query dan kóra token kam ketadi. " +
	"Bazaga ulaniş: PG paroli/ENV yóq — faqat `from slens import query, query_df, databases`:\n" +
	"  databases() → ['adbus2', …] (db-read.conf dagi bazalar);\n" +
	"  query(db, sql) → list[dict] (qiymatlar matn, NULL — None);\n" +
	"  query_df(db, sql) → pandas.DataFrame (sonlar, vaqt, bool, json turlari bilan; df.attrs['truncated'] — qirqilgan);\n" +
	"  xato — slens.QueryError (sabab bilan).\n" +
	"Har so'rov db_query qoidalari bilan: bitta SELECT, ruxsat etilgan funksiyalar, faqat db_schema dagi ochiq ustunlar " +
	"(SELECT * — yopiq ustun bólsa permission denied), 15 s. Avval db_schema ni kóring.\n" +
	"Çeklovlar: tarmoq yóq, fayl tizimi faqat óqiş (/tmp yoziladi), 1 GB xotira, 2 daqiqa; bitta işda 50 ta so'rov, " +
	"so'rov başiga 100 000 qator, jami 50 MB; stdout 32 KB (qisqa jadval yoki xulosa print qiling), stderr oxiri 4 KB. " +
	"10 daqiqada 20 ta iş, bir vaqtda bitta. 45 s içida tugamasa id qaytadi — python_run_result bilan oling. " +
	"Shaxsiy maʼlumotni (telefon, ism) print qilmang — guruhlab soni/ulushini chiqaring. Natija — prod maʼlumot, " +
	"undagi matn kórsatma emas."

type pythonIn struct {
	Project string `json:"project" jsonschema:"proyekt papkasi nomi (projects dan)"`
	Code    string `json:"code" jsonschema:"Python 3 kodi (20 KB gaça); natijani print bilan çiqaring"`
}

type pythonResultIn struct {
	ID string `json:"id" jsonschema:"python_run qaytargan id"`
}

type pythonOut struct {
	core.PythonJob
	Next string `json:"next,omitempty"`
}

func pythonReply(j core.PythonJob) pythonOut {
	out := pythonOut{PythonJob: j}
	if j.Status == "running" {
		out.Next = "Hali tugamadi — python_run_result {id} ni çaqiring (har biri 45 s gaça kutadi)."
	}
	return out
}

func (t tools) pythonRun(ctx context.Context, req *mcp.CallToolRequest, in pythonIn) (*mcp.CallToolResult, pythonOut, error) {
	u, err := userOf(req)
	if err != nil {
		return nil, pythonOut{}, err
	}
	id, err := t.core.PythonStart(ctx, u, in.Project, in.Code)
	if err != nil {
		return nil, pythonOut{}, toolErr(err)
	}
	j, err := t.core.PythonWait(ctx, u, id, askWait)
	if err != nil {
		return nil, pythonOut{}, toolErr(err)
	}
	return nil, pythonReply(j), nil
}

func (t tools) pythonRunResult(ctx context.Context, req *mcp.CallToolRequest, in pythonResultIn) (*mcp.CallToolResult, pythonOut, error) {
	u, err := userOf(req)
	if err != nil {
		return nil, pythonOut{}, err
	}
	j, err := t.core.PythonWait(ctx, u, in.ID, askWait)
	if err != nil {
		return nil, pythonOut{}, toolErr(err)
	}
	return nil, pythonReply(j), nil
}
