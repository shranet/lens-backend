// Package pyrun — python_run: AI yuborgan Python kodi bir martalik konteynerda (tarmoqsiz) işlaydi; prod bazaga
// faqat agent proksisi orqali (unix socket, har so'rov db_query qoidalaridan ótadi). Bu paket — image va limitlar.
package pyrun

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"time"
)

// Limitlar (owner qarori 2026-12-11).
const (
	// Timeout — konteyner işlaşi.
	Timeout = 2 * time.Minute
	// MaxCode — kod hajmi (bayt).
	MaxCode = 20 << 10
	// MaxQueries — bitta işda so'rovlar.
	MaxQueries = 50
	// MaxRows — bitta so'rovda qatorlar.
	MaxRows = 100_000
	// MaxCell — bitta qiymat (belgi); uzunrog'i qirqiladi.
	MaxCell = 10_000
	// MaxQueryBytes — bitta so'rov natijasi (JSON).
	MaxQueryBytes = 32 << 20
	// MaxTotalBytes — bitta işdagi hamma so'rovlar.
	MaxTotalBytes = 50 << 20
	// MaxStdout, MaxStderr — AI ga qaytadigan çiqiş.
	MaxStdout = 32 << 10
	MaxStderr = 4 << 10
	// Memory, CPUs, Pids — konteyner resurslari.
	Memory = "1g"
	CPUs   = "1"
	Pids   = "64"
	// SocketDir — konteynerdagi proksi papkasi (slens.py dagi _SOCKET bilan bir xil).
	SocketDir  = "/run/slens"
	SocketName = "q.sock"
	imageRepo  = "slens-python"
)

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

// Image — image nomi (Dockerfile yoki yordamçi ózgarsa — yangi teg).
func Image() string {
	h := sha256.Sum256([]byte(dockerfile + "\x00" + helper))
	return imageRepo + ":" + hex.EncodeToString(h[:])[:12]
}

// Args — docker run dan keyingi buyruq: kod stdin dan; -I — atrof-muhit va joriy papka import qilinmaydi.
func Args() []string { return []string{"python", "-I", "-"} }
