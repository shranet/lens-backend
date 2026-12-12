package devspec

import _ "embed"

// Guide — AI uçun devbox.json qóllanmasi (MCP devbox_guide; oxiriga FactsText qóşiladi).
//
//go:embed guide.md
var Guide string

// CodeText — maydon xatosi kodi tuşuntirişi (MCP devbox_check).
var CodeText = map[string]string{
	CodeBase:       "base repo ruxsat etilmagan (debian, ubuntu, buildpack-deps, golang, node, python, php, ruby, rust, eclipse-temurin)",
	CodeAlpine:     "alpine/musl image mumkin emas",
	CodeTag:        "teg aniq versiya bólişi kerak (raqam bilan, latest emas; digest — sha256:<64 hex>)",
	CodeVersion:    "versiya formati: go 1.X.Y, node X.Y.Z",
	CodeApt:        "paket nomi yaroqsiz ([a-z0-9][a-z0-9+.-]*)",
	CodeEnvKey:     "env nomi yaroqsiz yoki ta'qiqlangan (tizim/toolchain/proksi ózgaruvçisi)",
	CodeEnvValue:   "env qiymati yaroqsiz (bosma ASCII, qóştirnoq, \\, $ va ` siz, 1024 belgigaça)",
	CodeTooMany:    "juda kóp element (apt ≤ 64, env ≤ 50)",
	CodeDup:        "takror element",
	CodeReserved:   "band qilingan nom",
	CodeSize:       "config juda katta (64 KiB)",
	CodeCompose:    "compose yóli yaroqsiz",
	CodeAptUnknown: "paket şu base image relizida yóq",
	CodePip:        "pip yóli yaroqsiz: proyekt papkasiga nisbatan .txt (masalan adbus-control/requirements.txt), kópi bilan 8 ta",
	CodePipPython:  "pip uçun Python kerak: base python:<versiya> yoki apt da python3-venv",
}
