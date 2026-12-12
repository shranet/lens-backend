package devspec

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Brauzer IDE da til serverlari (owner qarori 2026-11-29, lens-docs/38 24-qaror; 21-qaror (a) ni qisman almaştiradi):
// Ctrl+bosiş / Ctrl+B (e'longa ötiş), Alt+F7 (işlatilgan joylar), Shift+F6 (nomini özgartiriş), Ctrl+Alt+B
// (amalga oşiriş), F2 (keyingi xato) — haqiqiy til serveri bilan, lekin **konteyner steki böyiça**: Python konteynerida
// gopls, Go konteynerida pyright işlamaydi. Stek — config ning özidan (AI taklif qilgan va owner saqlagan base, go, apt):
// dev-runner faqat config ni köradi, repo fayllarini emas. JS/TS — VS Code ning öz tsserver i (özgarmagan).
//
// Ranglar til serverisiz bölgandagidek qoladi (owner: "rang özgarmasligi hammasida bölsin"): serverlarning semantik
// tokenlari öçiq yoki lens niki ustun (ide/semantic-exclusive.js), kengaytmalarning grammatikalari va boşqa tillarning
// fayllarini öziga olişi build da olib taşlanadi (ide/lsp-strip.js), işlatilmagan/eskirgan nomlarni xiralaştiriş,
// code lens va inlay hint lar şu tillarda öçiq — muharrir va diff ning ikki tomoni bir xil.

// Stack — dev konteynerdagi til steki.
type Stack string

const (
	StackGo     Stack = "go"
	StackPython Stack = "python"
	// StackJVM — Java va Kotlin (Android ham).
	StackJVM Stack = "jvm"
)

// Stacks — config dan aniqlangan steklar (tartib — IDELanguages dagidek):
//   - Go: go toolchain qöşilgan yoki asosiy image golang;
//   - Python: asosiy image python yoki apt da python3 / python3-*;
//   - JVM: asosiy image eclipse-temurin yoki apt da JDK/JRE (openjdk-<N>-jdk|jre). JDK siz (masalan faqat NDK li
//     Android konteyneri) — yöq: Gradle importi va kotlin-language-server ga JDK kerak.
func Stacks(c Config) []Stack {
	ref, _, _ := strings.Cut(c.Base, "@")
	repo, _, _ := strings.Cut(ref, ":")
	has := map[Stack]bool{
		StackGo:     c.Go != "" || repo == "golang",
		StackPython: repo == "python",
		StackJVM:    repo == "eclipse-temurin",
	}
	for _, p := range c.Apt {
		switch {
		case p == "python3" || strings.HasPrefix(p, "python3-"):
			has[StackPython] = true
		case jdkPattern.MatchString(p):
			has[StackJVM] = true
		}
	}
	var out []Stack
	for _, l := range IDELanguages {
		if has[l.Stack] {
			out = append(out, l.Stack)
		}
	}
	return out
}

// IDELanguage — stek uçun til serveri: Open VSX kengaytmalari (aniq versiya, sha256) va standart sozlamalar.
type IDELanguage struct {
	Stack      Stack
	Extensions []IDEExtension
	// Settings — lens.lens-lsp kengaytmasining configurationDefaults iga qöşiladi (user özgartirsa — özinikisi ustun).
	Settings map[string]any
}

// quietEditor — til serveri bor tillarda muharrir körinişi til serverisiz bölgandagidek: işlatilmagan/eskirgan nom
// xiralaşmaydi (diff ning HEAD tomonida bu yöq — ikki tomon har xil bölardi), code lens (qator qöşadi) va inlay
// hint yöq. Xato va ogohlantiriş çiziqlari qoladi (F2 — keyingi xato).
func quietEditor() map[string]any {
	return map[string]any{
		"editor.showUnused":         false,
		"editor.showDeprecated":     false,
		"editor.codeLens":           false,
		"editor.inlayHints.enabled": "off",
	}
}

// GoplsVersion — gopls (BSD-3-Clause) — image ga go install bilan, modul sum.golang.org bilan tekşiriladi; builder —
// GoplsBuilder (statik binar: CGO_ENABLED=0 — har asosiy image da işlaydi, loyihaning öz go si bilan).
const (
	GoplsVersion = "v0.24.0"
	GoplsBuilder = "golang:1.27.4"
	// goplsPath — konteynerdagi joyi (IDE töplamida).
	goplsPath = IDEMountDir + "/bin/gopls"
)

// KotlinLS — kotlin-language-server (fwcd, MIT) relizi: GitHub dagi server.zip (sha256 — 2026-11-29 da yuklab hisoblangan;
// reliz özgarmaydi). fwcd.kotlin kengaytmasi serverni özi yuklab olardi — image da oldindan, yöli sozlamada.
var KotlinLS = struct {
	Version, URL, SHA256 string
}{"1.3.13", "https://github.com/fwcd/kotlin-language-server/releases/download/1.3.13/server.zip",
	"4fe7d71d087b307c7869036171bd9d8c6a4284cd7c25b89098b0a24eb2d9b6d2"}

// kotlinLSPath — konteynerdagi joyi (IDE töplamida).
const kotlinLSPath = IDEMountDir + "/kls/server/bin/kotlin-language-server"

// IDELanguages — 2026-11-29 da tekşirilgan (Open VSX, stabil versiyalar, sha256 Open VSX dagi bilan bir xil).
var IDELanguages = []IDELanguage{
	{
		Stack: StackGo,
		// Go (MIT) — gopls bilan; Open VSX dagi yagona rasmiy Go kengaytmasi.
		Extensions: []IDEExtension{{"golang.Go", "0.58.0", "bc638d118041fe91c2b437c7bc478adac9e1b9525490ab39770f4bf10f58a78d", ""}},
		Settings: map[string]any{
			"go.alternateTools":                  map[string]any{"gopls": goplsPath},
			"go.toolsManagement.checkForUpdates": "off",
			"go.toolsManagement.autoUpdate":      false,
			"go.showWelcome":                     false,
			"go.survey.prompt":                   false,
			"go.lintOnSave":                      "off",
			"go.vetOnSave":                       "off",
			"go.diagnostic.vulncheck":            "Off",
			"go.enableCodeLens":                  map[string]any{"runtest": false},
			// importShortcut — import yöli pkg.go.dev havolasi emas (tagiga çiziq çizardi), Ctrl+bosiş — paketga.
			// go.mod dagi code lens lar (tidy, govulncheck…) — gopls ning özida öçiriladi: "[go.mod]" kalitini
			// configurationDefaults ga yozib bölmaydi — nuqtali til nomi code-server 4.145 da HAMMA kengaytmalarning standart
			// sozlamalarini buzadi (mavzu ham yöqoldi; 2026-11-29 sinovi).
			"gopls": map[string]any{"ui.semanticTokens": false, "ui.importShortcut": "Definition",
				"ui.codelenses": map[string]any{"generate": false, "regenerate_cgo": false, "reset_go_mod_diagnostics": false,
					"run_govulncheck": false, "test": false, "tidy": false, "upgrade_dependency": false, "vendor": false, "vulncheck": false}},
			"[go]": quietEditor(),
		},
	},
	{
		Stack: StackPython,
		// basedpyright (MIT) — pyright ustiga qurilgan, faol yangilanadi (Open VSX dagi ms-pyright.pyright 2025-06 dan beri
		// yangilanmagan). Semantik tokenlari bor, sozlamada öçirilmaydi — lens niki ustun (semantic-exclusive.js).
		Extensions: []IDEExtension{{"detachhead.basedpyright", "1.40.2", "9c87b0b992714ca2f9298cb7e98bda621612f0ee96121a8e77ee7fcccce2f351", ""}},
		Settings: map[string]any{
			// "recommended" har satrda ogohlantiriş beradi — PyCharm ga yaqin "standard".
			"basedpyright.analysis.typeCheckingMode":               "standard",
			"basedpyright.disableTaggedHints":                      true,
			"basedpyright.analysis.inlayHints.variableTypes":       false,
			"basedpyright.analysis.inlayHints.callArgumentNames":   false,
			"basedpyright.analysis.inlayHints.functionReturnTypes": false,
			"basedpyright.analysis.inlayHints.genericTypes":        false,
			// Debian/Ubuntu apt da faqat python3 bor (python — python image larida ham python3 bor).
			"python.pythonPath": "python3",
			// "fromEnvironment" (standart) serverni Python kengaytmasi (ms-python) orqali qidiradi — u yöq, kengaytma
			// işga tuşmasdi; özidagi server.
			"basedpyright.importStrategy": "useBundled",
			"[python]":                    quietEditor(),
		},
	},
	{
		Stack: StackJVM,
		Extensions: []IDEExtension{
			// Java (EPL-2.0, Red Hat; jdtls) — linux-x64 .vsix öz JRE si bilan (jdtls 1.58 ga Java 25 kerak — asosiy
			// image dagi JDK 17/21 yetmaydi).
			{"redhat.java", "1.58.0", "45049a2273c78814287fb31a45255e5ce1fdbe34161bb9f1ba8f62a6aa84bdfc", "linux-x64"},
			// Kotlin (MIT) — kotlin-language-server (KotlinLS) bilan. JetBrains ning rasmiy Kotlin LSP si
			// (JetBrains.kotlin-server 0.0.162) olinmadi: alfa, server (~375 MB, içida JBR) birinçi oçilişda
			// download.jetbrains.com dan yuklanadi, JetBrains Free Plugin litsenziyasi (özgartiriş taqiqlangan) va
			// litsenziya oynasi webview da — http dagi IDE da webview işlamaydi.
			{"fwcd.kotlin", "0.2.36", "79be50d4de08f29e0fabe30e9ee094eb86ce5eeae28bdd02bcc6dc6593453a2d", ""},
		},
		Settings: map[string]any{
			// dev konteyner 4 GB: jdtls 2 GB örniga 1 GB.
			"java.jdt.ls.vmargs": "-XX:+UseParallelGC -XX:GCTimeRatio=4 -XX:AdaptiveSizePolicyWeight=90 " +
				"-Dsun.zip.disableMemoryMapping=true -Xmx1G -Xms100m -Xlog:disable",
			"redhat.telemetry.enabled": false,
			// Gradle importi öçiq: Android loyihasini jdtls import qila olmaydi (AGP plagini — "Plugin com.android.application
			// was not found"), xato bilan fayllar navigatsiyasiz qoladi, loyiha papkasiga .gradle/ yoziladi va Gradle
			// tarqatmasi internetdan yuklanadi. Öçiq bölsa — paket e'lonidan manba ildizini topib (invisible project)
			// loyiha içidagi navigatsiya işlaydi; Maven loyihalari import qilinadi.
			"java.import.gradle.enabled": false,
			// "Hybrid" — alohida sintaksis serveri ham (ikkinçi JVM, ~300 MB); konteyner 4 GB.
			"java.server.launchMode": "Standard",
			// kotlin-language-server Gradle siz (Android: AGP) stdlib ni ham topolmaydi — har satrda soxta "Unresolved
			// reference: Int" xatolari; xatolar öçiq, navigatsiya (loyiha içidagi e'lonlar) işlaydi.
			"kotlin.diagnostics.enabled":             false,
			"java.inlayHints.parameterNames.enabled": "none",
			"java.showBuildStatusOnStart.enabled":    "off",
			"kotlin.languageServer.path":             kotlinLSPath,
			"kotlin.debugAdapter.enabled":            false,
			"kotlin.java.opts":                       "-Xmx1g",
			"kotlin.inlayHints.typeHints":            false,
			"kotlin.inlayHints.parameterHints":       false,
			"kotlin.inlayHints.chainedHints":         false,
			"[java]":                                 quietEditor(),
			"[kotlin]":                               quietEditor(),
		},
	},
}

// Build kontekstidagi til serveri fayllari (faqat steki bor config da).
const (
	// FileIDELSPPackage — lens.lens-lsp kengaytmasi (faqat configurationDefaults — şu konteyner steklari sozlamalari).
	FileIDELSPPackage = "lens-ide-lsp-package.json"
	// FileIDELSPStrip — build bosqiçidagi skript (ide/lsp-strip.js).
	FileIDELSPStrip = "lens-ide-lsp-strip.js"
)

//go:embed ide/lsp-strip.js
var ideLSPStrip string

// languagesOf — config steklarining til serverlari.
func languagesOf(stacks []Stack) []IDELanguage {
	var out []IDELanguage
	for _, l := range IDELanguages {
		if slices.Contains(stacks, l.Stack) {
			out = append(out, l)
		}
	}
	return out
}

// lspPackage — lens.lens-lsp package.json (steklar sozlamalari birlaştirilgan; json.Marshal kalitlarni tartiblaydi —
// deterministik).
func lspPackage(langs []IDELanguage) string {
	defaults := map[string]any{}
	for _, l := range langs {
		for k, v := range l.Settings {
			defaults[k] = v
		}
	}
	stacks := make([]string, len(langs))
	for i, l := range langs {
		stacks[i] = string(l.Stack)
	}
	pkg := map[string]any{
		"name":        "lens-lsp",
		"publisher":   "lens",
		"displayName": "lens: til serverlari sozlamalari",
		"description": "lens dev konteyner (lens-docs/38 24-qaror): steklar — " + strings.Join(stacks, ", "),
		"version":     "1.0.0",
		"license":     "UNLICENSED",
		"engines":     map[string]any{"vscode": "^1.101.0"},
		"contributes": map[string]any{"configurationDefaults": defaults},
	}
	raw, _ := json.MarshalIndent(pkg, "", "  ")
	return string(raw) + "\n"
}

// lspFiles — build kontekstiga qöşiladigan fayllar (steki yöq — böş).
func lspFiles(langs []IDELanguage) map[string]string {
	if len(langs) == 0 {
		return nil
	}
	return map[string]string{FileIDELSPPackage: lspPackage(langs), FileIDELSPStrip: ideLSPStrip}
}

// fwcdKotlinState — fwcd.kotlin birinçi oçilişda "server yuklab olinadi" sörovini beradi; javob berilmasa server
// işga tuşmaydi, oyna yopilsa language server ni user sozlamalarida öçirib qöyadi. Server töplamda
// (kotlin.languageServer.path) — sörov kerak emas: kengaytmaning öz holat fayli oldindan (faqat yöq bölsa; /root
// volume ida qoladi).
const fwcdKotlinState = HomeDir + "/.local/share/code-server/User/globalStorage/fwcd.kotlin"

// lspInit — start skriptiga (code-server dan oldin): steklar uçun /root dagi boşlanğiç holat.
func lspInit(langs []IDELanguage) string {
	if !slices.ContainsFunc(langs, func(l IDELanguage) bool { return l.Stack == StackJVM }) {
		return ""
	}
	return fmt.Sprintf("mkdir -p %s\n[ -s %s/config.json ] || echo '{\"initialized\":true}' > %s/config.json\n",
		fwcdKotlinState, fwcdKotlinState, fwcdKotlinState)
}

func hasStack(langs []IDELanguage, s Stack) bool {
	return slices.ContainsFunc(langs, func(l IDELanguage) bool { return l.Stack == s })
}

// lspStage — lens-ide bosqiçida: kotlin-language-server (unzip — şu bosqiçda, töplamga tuşmaydi) va til
// serverlari sozlamalari (lens.lens-lsp).
func lspStage(b *strings.Builder, langs []IDELanguage) {
	if len(langs) == 0 {
		return
	}
	fmt.Fprintf(b, "COPY --chmod=644 %s /opt/lens-ide-ext/lens.lens-lsp/package.json\n", FileIDELSPPackage)
	if hasStack(langs, StackJVM) {
		b.WriteString("RUN rm -f /etc/apt/apt.conf.d/docker-clean\n")
		b.WriteString("RUN --mount=type=cache,id=lens-dev-apt-cache,target=/var/cache/apt,sharing=locked \\\n")
		b.WriteString("    --mount=type=cache,id=lens-dev-apt-lists,target=/var/lib/apt/lists,sharing=locked \\\n")
		b.WriteString("    apt-get update && apt-get install -y --no-install-recommends unzip\n")
		f := "/cache/kotlin-language-server-" + KotlinLS.Version + ".zip"
		b.WriteString("RUN --mount=type=cache,id=lens-dev-tools,target=/cache set -eu; \\\n")
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c --status || curl -fsSL -o %s '%s'; \\\n", KotlinLS.SHA256, f, f, KotlinLS.URL)
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c -; \\\n", KotlinLS.SHA256, f)
		fmt.Fprintf(b, "    mkdir -p /opt/lens-kls; unzip -q %s -d /opt/lens-kls; test -x /opt/lens-kls/server/bin/kotlin-language-server\n", f)
	}
}

// lspGopls — Go uçun alohida bosqiçda gopls (yangi FROM — lens-ide bosqiçidan keyin).
func lspGopls(b *strings.Builder, langs []IDELanguage) {
	if !hasStack(langs, StackGo) {
		return
	}
	fmt.Fprintf(b, "FROM %s AS lens-gopls\n", GoplsBuilder)
	b.WriteString("RUN --mount=type=cache,id=gomod,target=/go/pkg/mod --mount=type=cache,id=gobuild,target=/root/.cache/go-build \\\n")
	fmt.Fprintf(b, "    CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-trimpath go install golang.org/x/tools/gopls@%s && /go/bin/gopls version\n", GoplsVersion)
}

// lspFinal — töplamga: til serverlari (yöllari — goplsPath, kotlinLSPath).
func lspFinal(b *strings.Builder, langs []IDELanguage) {
	if hasStack(langs, StackGo) {
		b.WriteString("COPY --from=lens-gopls /go/bin/gopls /bin/gopls\n")
	}
	if hasStack(langs, StackJVM) {
		b.WriteString("COPY --from=lens-ide /opt/lens-kls /kls\n")
	}
}
