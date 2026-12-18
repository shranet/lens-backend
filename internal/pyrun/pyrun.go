// Package pyrun — python_run: AI yuborgan Python kodi bir martalik konteynerda (tarmoqsiz) işlaydi; prod bazaga
// faqat agent proksisi orqali (unix socket, har sörov db_query qoidalaridan ötadi). Bu paket — image va limitlar.
package pyrun

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Limitlar (owner qarori 2026-12-11); vaqt, xotira va sörovlar — rejimda (Modes).
const (
	// MaxCode — kod hajmi (bayt).
	MaxCode = 20 << 10
	// MaxRows — bitta sörovda qatorlar.
	MaxRows = 100_000
	// MaxCell — bitta qiymat (belgi); uzunroği qirqiladi.
	MaxCell = 10_000
	// MaxQueryBytes — bitta sörov natijasi (JSON).
	MaxQueryBytes = 32 << 20
	// MaxStdout, MaxStderr — AI ga qaytadigan çiqiş.
	MaxStdout = 32 << 10
	MaxStderr = 4 << 10
	// LogStdout, LogStderr — agentda saqlanadigan töliq çiqiş (panel «Python işlari»), boşidan şuncha bayt.
	LogStdout = 5 << 20
	LogStderr = 1 << 20
	// LogKeep — tugagan iş logi va tarixi saqlanadi (owner qarori 2026-12-18: 1 hafta).
	LogKeep = 7 * 24 * time.Hour
	// Pids — konteyner jarayonlari.
	Pids = "64"
	// SocketDir — konteynerdagi proksi papkasi (slens.py dagi _SOCKET bilan bir xil).
	SocketDir  = "/run/slens"
	SocketName = "q.sock"
	imageRepo  = "slens-python"
)

// Mode — python_run rejimi (owner qarori 2026-12-18: rejimlar kodda qatʼiy; standartdan boşqasi — faqat admin va
// admin panelda proyektga bergan muddatli ruxsat bilan).
type Mode struct {
	Name string
	// Timeout — konteyner işlaşi.
	Timeout time.Duration
	// Memory, CPUs — docker run qiymatlari.
	Memory string
	CPUs   string
	// MaxQueries, MaxTotalBytes — bitta işdagi sörovlar soni va jami natija.
	MaxQueries    int
	MaxTotalBytes int
	// Statement — bitta sörovning statement_timeout i.
	Statement time.Duration
	// NeedsGrant — faqat ruxsat bilan (standart — doim).
	NeedsGrant bool
}

// Standard — rejim berilmasa.
const Standard = "standart"

// Modes — hamma rejimlar (tartib — panel va MCP tavsifida).
var Modes = []Mode{
	{Name: Standard, Timeout: 2 * time.Minute, Memory: "1g", CPUs: "1", MaxQueries: 50, MaxTotalBytes: 50 << 20, Statement: 15 * time.Second},
	{Name: "uzun", Timeout: 30 * time.Minute, Memory: "2g", CPUs: "1", MaxQueries: 500, MaxTotalBytes: 500 << 20, Statement: 30 * time.Second, NeedsGrant: true},
	{Name: "tun", Timeout: 6 * time.Hour, Memory: "4g", CPUs: "1", MaxQueries: 5000, MaxTotalBytes: 2 << 30, Statement: 60 * time.Second, NeedsGrant: true},
}

// FindMode — nom böyiça ("" — standart).
func FindMode(name string) (Mode, bool) {
	if name == "" {
		name = Standard
	}
	for _, m := range Modes {
		if m.Name == name {
			return m, true
		}
	}
	return Mode{}, false
}

// Human — vaqt özbekça: 15 s, 2 daq, 6 soat, 1 soat 30 daq.
func Human(d time.Duration) string {
	h, m, sec := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	var parts []string
	if h > 0 {
		parts = append(parts, strconv.Itoa(h)+" soat")
	}
	if m > 0 {
		parts = append(parts, strconv.Itoa(m)+" daq")
	}
	if sec > 0 || len(parts) == 0 {
		parts = append(parts, strconv.Itoa(sec)+" s")
	}
	return strings.Join(parts, " ")
}

//go:embed slens.py
var helper string

// dockerfile — python + pandas, numpy, scipy (aniq versiyalar); slens yordamçisi site-packages da.
const dockerfile = `FROM python:3.13.9-slim
RUN --mount=type=cache,id=pip,target=/root/.cache/pip pip install --no-compile pandas==3.1.1 numpy==2.5.4 scipy==1.18.0
COPY --chmod=644 slens.py /usr/local/lib/python3.13/site-packages/slens.py
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 MPLCONFIGDIR=/tmp HOME=/tmp
USER 1000:1000
WORKDIR /tmp
`

// BuildFiles — image build konteksti.
func BuildFiles() map[string]string {
	return map[string]string{"Dockerfile": dockerfile, "slens.py": helper}
}

// Image — image nomi (Dockerfile yoki yordamçi özgarsa — yangi teg).
func Image() string {
	h := sha256.Sum256([]byte(dockerfile + "\x00" + helper))
	return imageRepo + ":" + hex.EncodeToString(h[:])[:12]
}

// Args — docker run dan keyingi buyruq: kod stdin dan; -I — atrof-muhit va joriy papka import qilinmaydi.
func Args() []string { return []string{"python", "-I", "-"} }
