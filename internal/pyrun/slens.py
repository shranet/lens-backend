"""slens — python_run içida prod bazaga öqiş sörovlari (proksi orqali; parol va tarmoq yöq).

    from slens import query, query_df, databases
    rows = query("adbus2", "SELECT id, status FROM ads_adcampaign LIMIT 10")   # list[dict]
    df = query_df("adbus2", "SELECT created_at, price FROM orders")              # pandas.DataFrame

Har sörov db_query qoidalaridan ötadi: bitta SELECT, ruxsat etilgan funksiyalar, faqat oçiq ustunlar, rejim vaqti (standart 15 s).
Xato — QueryError (sabab bilan).
"""

import http.client
import json
import socket

__all__ = ["QueryError", "databases", "query", "query_df"]

_SOCKET = "/run/slens/q.sock"


class QueryError(Exception):
    """Sörov rad etildi yoki bajarilmadi (sabab — matnda)."""


class _UnixConnection(http.client.HTTPConnection):
    def __init__(self):
        super().__init__("slens", timeout=120)

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(self.timeout)
        self.sock.connect(_SOCKET)


def _post(path, payload):
    conn = _UnixConnection()
    try:
        conn.request("POST", path, body=json.dumps(payload), headers={"Content-Type": "application/json"})
        resp = conn.getresponse()
        data = json.loads(resp.read() or b"{}")
    finally:
        conn.close()
    if resp.status != 200:
        raise QueryError(data.get("error", "HTTP %d" % resp.status))
    return data


def databases():
    """Öqiş mumkin bölgan bazalar (db-read.conf)."""
    return _post("/databases", {})["databases"]


def _raw(db, sql):
    return _post("/query", {"db": db, "sql": sql})


def query(db, sql):
    """SELECT natijasi: list[dict]; NULL — None, qiymatlar — matn (PostgreSQL text körinişi)."""
    r = _raw(db, sql)
    cols = r["columns"]
    return [dict(zip(cols, row)) for row in r["rows"]]


_INT = {"int2", "int4", "int8", "oid"}
_FLOAT = {"float4", "float8", "numeric", "money"}
_TIME = {"timestamp", "timestamptz", "date"}
_JSON = {"json", "jsonb"}


def query_df(db, sql):
    """SELECT natijasi pandas.DataFrame: ustun turlari PostgreSQL turidan (son, vaqt, bool, json)."""
    import pandas as pd

    r = _raw(db, sql)
    df = pd.DataFrame(r["rows"], columns=r["columns"], dtype=object)
    for i, (name, typ) in enumerate(zip(r["columns"], r["types"])):
        col = df.iloc[:, i]
        if typ in _INT:
            df.isetitem(i, pd.to_numeric(col).astype("Int64"))
        elif typ in _FLOAT:
            df.isetitem(i, pd.to_numeric(col.str.replace(r"[^0-9.eE+-]", "", regex=True) if typ == "money" else col))
        elif typ == "bool":
            df.isetitem(i, col.map({"t": True, "f": False, None: None}).astype("boolean"))
        elif typ in _TIME:
            df.isetitem(i, pd.to_datetime(col, utc=(typ == "timestamptz"), errors="coerce"))
        elif typ in _JSON:
            df.isetitem(i, col.map(lambda v: None if v is None else json.loads(v)))
    if r.get("truncated"):
        df.attrs["truncated"] = True
    return df
