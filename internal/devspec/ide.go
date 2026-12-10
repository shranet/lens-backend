package devspec

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strings"
)

// Brauzer IDE ning JetBrains ga yaqin ko'rinishi (owner qarori 2026-11-23, lens-docs/38 19–23-qarorlar): Open VSX
// kengaytmalari aniq versiya va sha256 bilan, lens ning o'z kengaytmasi (ide/ — standart sozlamalar, faqat o'zgargan
// repolar ko'rinadigan Commit oynasi, mobil rejim, JetBrains Dark / Islands Dark rang mavzulari, Android Studio va PyCharm
// ranglari uchun semantik tokenlar, Kotlin/TOML/ProGuard grammatikalari, Explorer dagi "Android" ko'rinishi) va JetBrains Mono shrifti
// (code-server o'zi beradi — qurilmada o'rnatilishi shart emas). Hammasi code-server ning ichki (builtin) kengaytmalari papkasiga
// qo'yiladi: /root volume i (user kengaytmalari) ularni yopmaydi, image yangilansa — ular ham yangilanadi. Til serverlari
// (24-qaror) — konteyner steki bo'yicha, lsp.go.

// ideRenderVersion — IDE qismi (Dockerfile bosqichlari) shakli; lens kengaytmasi fayllari va kengaytmalar ro'yxati
// ideVersion ga o'zi qo'shiladi — ular o'zgarsa versiyani qo'lda oshirish shart emas.
const ideRenderVersion = "5"

// IDEBuiltinDir — code-server ichidagi builtin kengaytmalar papkasi (CodeServerImage dagi yo'l).
const IDEBuiltinDir = "/usr/lib/code-server/lib/vscode/extensions"

// Build kontekstidagi lens kengaytmasi fayllari.
const (
	FileIDEPackage      = "lens-ide-package.json"
	FileIDEExtension    = "lens-ide-extension.js"
	FileIDEIcon         = "lens-ide-commit.svg"
	FileIDEThemeDark    = "lens-ide-theme-dark.json"
	FileIDEThemeIslands = "lens-ide-theme-islands.json"
	FileIDEFontsCSS     = "lens-ide-fonts.css"
	FileIDEGoPackages   = "lens-ide-go-packages.js"
	FileIDEDiffColors   = "lens-ide-diff-colors.js"
	// Android ko'rinishi va Java/Kotlin semantik ranglari (lens-docs/38 23-qaror).
	FileIDEAndroidProject  = "lens-ide-android-project.js"
	FileIDEAndroidView     = "lens-ide-android-view.js"
	FileIDEAndroidSemantic = "lens-ide-android-semantic.js"
	// Python ichki nomlari PyCharm dagidek (lens-docs/38 23-qaror).
	FileIDEPythonSemantic = "lens-ide-python-semantic.js"
	// Kotlin grammatikasi (fwcd.kotlin 0.2.36 dan, MIT — litsenziya matni yonida; til serverisiz).
	FileIDEKotlinGrammar  = "lens-ide-kotlin.tmLanguage.json"
	FileIDEKotlinLanguage = "lens-ide-kotlin-language.json"
	FileIDEKotlinLicense  = "lens-ide-kotlin-grammar.LICENSE.txt"
	// TOML grammatikasi (libs.versions.toml; lens ning o'zi yozgan — VS Code da ichki TOML yo'q).
	FileIDETomlGrammar = "lens-ide-toml.tmLanguage.json"
	// ProGuard qoidalari grammatikasi (proguard-rules.pro; lens ning o'zi yozgan).
	FileIDEProguardGrammar = "lens-ide-proguard.tmLanguage.json"
	// lens semantik tokenlari til serverlaridan ustun (exclusive selektor; lens-docs/38 24-qaror).
	FileIDESemanticExclusive = "lens-ide-semantic-exclusive.js"
	// Commit oynasida test fayllarni aniqlash (Testlarni yashirish).
	FileIDETestPaths = "lens-ide-test-paths.js"
)

// IDEFontsDir — shrift fayllari code-server ning statik papkasida: brauzer ularni {{BASE}}/_static/... dan oladi.
const IDEFontsDir = "/usr/lib/code-server/src/browser/media/lens-fonts"

// ideWorkbenchHTML — code-server sahifasi: shrift CSS i shu yerga ulanadi (workbench.css dan keyin).
const ideWorkbenchHTML = "/usr/lib/code-server/lib/vscode/out/vs/code/browser/workbench/workbench.html"

var (
	//go:embed ide/package.json
	idePackage string
	//go:embed ide/extension.js
	ideExtension string
	//go:embed ide/commit.svg
	ideIcon string
	//go:embed ide/theme-dark.json
	ideThemeDark string
	//go:embed ide/theme-islands.json
	ideThemeIslands string
	//go:embed ide/fonts.css
	ideFontsCSS string
	//go:embed ide/go-packages.js
	ideGoPackages string
	//go:embed ide/diff-colors.js
	ideDiffColors string
	//go:embed ide/android-project.js
	ideAndroidProject string
	//go:embed ide/android-view.js
	ideAndroidView string
	//go:embed ide/android-semantic.js
	ideAndroidSemantic string
	//go:embed ide/python-semantic.js
	idePythonSemantic string
	//go:embed ide/kotlin.tmLanguage.json
	ideKotlinGrammar string
	//go:embed ide/kotlin-language.json
	ideKotlinLanguage string
	//go:embed ide/kotlin-grammar.LICENSE.txt
	ideKotlinLicense string
	//go:embed ide/toml.tmLanguage.json
	ideTomlGrammar string
	//go:embed ide/proguard.tmLanguage.json
	ideProguardGrammar string
	//go:embed ide/semantic-exclusive.js
	ideSemanticExclusive string
	//go:embed ide/test-paths.js
	ideTestPaths string
)

// ideFiles — build kontekstidagi lens kengaytmasi fayllari va ularning kengaytma papkasidagi nomi.
var ideFiles = []struct{ Context, Name string }{
	{FileIDEPackage, "package.json"},
	{FileIDEExtension, "extension.js"},
	{FileIDEIcon, "commit.svg"},
	{FileIDEThemeDark, "theme-dark.json"},
	{FileIDEThemeIslands, "theme-islands.json"},
	{FileIDEGoPackages, "go-packages.js"},
	{FileIDEDiffColors, "diff-colors.js"},
	{FileIDEAndroidProject, "android-project.js"},
	{FileIDEAndroidView, "android-view.js"},
	{FileIDEAndroidSemantic, "android-semantic.js"},
	{FileIDEPythonSemantic, "python-semantic.js"},
	{FileIDEKotlinGrammar, "kotlin.tmLanguage.json"},
	{FileIDEKotlinLanguage, "kotlin-language.json"},
	{FileIDEKotlinLicense, "kotlin-grammar.LICENSE.txt"},
	{FileIDETomlGrammar, "toml.tmLanguage.json"},
	{FileIDEProguardGrammar, "proguard.tmLanguage.json"},
	{FileIDESemanticExclusive, "semantic-exclusive.js"},
	{FileIDETestPaths, "test-paths.js"},
}

// ideContents — build kontekstidagi IDE fayllari mazmuni (BuildFiles va ideVersion uchun bitta ro'yxat).
func ideContents() map[string]string {
	return map[string]string{
		FileIDEPackage: idePackage, FileIDEExtension: ideExtension, FileIDEIcon: ideIcon,
		FileIDEThemeDark: ideThemeDark, FileIDEThemeIslands: ideThemeIslands, FileIDEFontsCSS: ideFontsCSS,
		FileIDEGoPackages: ideGoPackages, FileIDEDiffColors: ideDiffColors,
		FileIDEAndroidProject: ideAndroidProject, FileIDEAndroidView: ideAndroidView, FileIDEAndroidSemantic: ideAndroidSemantic,
		FileIDEPythonSemantic: idePythonSemantic,
		FileIDEKotlinGrammar:  ideKotlinGrammar, FileIDEKotlinLanguage: ideKotlinLanguage, FileIDEKotlinLicense: ideKotlinLicense,
		FileIDETomlGrammar: ideTomlGrammar, FileIDEProguardGrammar: ideProguardGrammar,
		FileIDESemanticExclusive: ideSemanticExclusive, FileIDETestPaths: ideTestPaths,
	}
}

// IDEFont — JetBrains Mono (SIL OFL 1.1) veb shrifti: rasmiy repo tegidan, sha256 bilan tekshiriladi.
type IDEFont struct {
	File   string
	SHA256 string
}

// ideFontVersion — JetBrains Mono relizi (github.com/JetBrains/JetBrainsMono, 2026-11-26 da tekshirilgan).
const ideFontVersion = "v2.304"

var IDEFonts = []IDEFont{
	{"JetBrainsMono-Regular.woff2", "a9cb1cd82332b23a47e3a1239d25d13c86d16c4220695e34b243effa999f45f2"},
	{"JetBrainsMono-Italic.woff2", "cb6a1b246318ed3885d7dffa14a2609297fe80e9b8e500bea33b52fa312a36a4"},
	{"JetBrainsMono-Bold.woff2", "c503cc5ec5f8b2c7666b7ecda1adf44bd45f2e6579b2eba0fc292150416588a2"},
	{"JetBrainsMono-BoldItalic.woff2", "3a013466c0eee979fb9d42c2d7a8887cd3645dc8b897cfc5b71781cf982efc5a"},
}

// URL — shrift fayli manzili (relizi tegi bo'yicha — o'zgarmaydi).
func (f IDEFont) URL() string {
	return "https://raw.githubusercontent.com/JetBrains/JetBrainsMono/" + ideFontVersion + "/fonts/webfonts/" + f.File
}

// IDEExtension — Open VSX kengaytmasi (publisher.name, versiya, .vsix sha256 — Open VSX dagi bilan tekshirilgan).
type IDEExtension struct {
	ID      string
	Version string
	SHA256  string
	// Platform — platformaga xos .vsix (masalan "linux-x64": redhat.java o'z JRE si bilan); "" — universal.
	Platform string
}

// IDEExtensions — JetBrains ga yaqinlik uchun (2026-11-23 da tekshirilgan, hammasi stabil versiya). Webview li
// kengaytmalar (Git Graph, GitLens) yo'q: IDE http da, brauzer secure context bermaydi — webview oynalari bo'sh
// ochiladi (GitLens ning bo'sh oynalarini yashirib bo'lmadi). Blame, fayl tarixi, git log — VS Code ning o'zida.
var IDEExtensions = []IDEExtension{
	// IntelliJ IDEA klaviaturasi (MIT).
	{"k--kato.intellij-idea-keybindings", "1.7.8", "b5d779545eb4f755c4ebdf6f362fbe5120441fd5298627f14235165fea1c6cc1", ""},
	// Darcula mavzusi (MIT).
	{"rokoroku.vscode-theme-darcula", "1.2.3", "9cc94cc567c066418a2381b49034d2ddf62845bd865df95c266e37bbc4d04e9a", ""},
	// JetBrains ikonkalari (MIT; kodsiz — faqat ikonka mavzusi).
	{"chadalen.vscode-jetbrains-icon-theme", "2.40.0", "5887900e1a3b4ef49d52aec6b20a8acd5dede317e3dedef6dd69e123528b61ad", ""},
	// Jinja2 shablonlari sintaksisi (MIT; .j2, .jinja, .jinja2 va templates/ dagi .html — lens kengaytmasi sozlamasi).
	{"samuelcolvin.jinjahtml", "0.21.0", "95783cb21336d858b4d12da6f45055df26372959c34d0e8818582908c9eccc1d", ""},
}

// ideVersion — IDE to'plami versiyasi: to'plam build kontekstining (Dockerfile — hamma versiya va sha256 lar, lens
// kengaytmasi fayllari, til serverlari sozlamalari, ishga tushirish skripti) hash i. Til serverlari faqat config dagi
// steklar uchun: masalan Java kengaytmasi yangilansa Go konteynerlari uchun to'plam o'zgarmaydi.
func ideVersion(stacks []Stack) string {
	files := bundleFiles(languagesOf(stacks))
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s\n", len(ideRenderVersion), ideRenderVersion)
	for _, name := range sortedKeys(files) {
		fmt.Fprintf(h, "%s %d:%s\n", name, len(files[name]), files[name])
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// vsixName — Open VSX fayl nomi.
func (e IDEExtension) vsixName() string {
	if e.Platform != "" {
		return e.ID + "-" + e.Version + "@" + e.Platform + ".vsix"
	}
	return e.ID + "-" + e.Version + ".vsix"
}

// URL — Open VSX yuklab olish manzili.
func (e IDEExtension) URL() string {
	publisher, name, _ := strings.Cut(e.ID, ".")
	if e.Platform != "" {
		return fmt.Sprintf("https://open-vsx.org/api/%s/%s/%s/%s/file/%s", publisher, name, e.Platform, e.Version, e.vsixName())
	}
	return fmt.Sprintf("https://open-vsx.org/api/%s/%s/%s/file/%s", publisher, name, e.Version, e.vsixName())
}

// installedPrefix — code-server o'rnatgan papka nomining boshi (kichik harf; platformaga xosida davomi bor).
func (e IDEExtension) installedPrefix() string { return strings.ToLower(e.ID) + "-" + e.Version }

// ideWorkbenchCSS — code-server sahifasi stillari (Explorer dagi git ranglari tuzatishi — ideStage).
const ideWorkbenchCSS = "/usr/lib/code-server/lib/vscode/out/vs/code/browser/workbench/workbench.css"

// Explorer da tanlangan qator git rangini yo'qotardi (owner 2026-11-29: "M chiqadi, fayl nomining rangi o'zgarmaydi"):
// VS Code ning `.monaco-list:focus .selected .monaco-icon-label{color:inherit!important}` qoidasi ro'yxat fokusda bo'lganda
// (fayl bosilganda doim shunday) tanlangan o'zgargan faylning nomini ham, M belgisini ham oq qiladi. JetBrains da
// tanlangan fayl ham ko'k qoladi — qoida git rangi bor yorliqlarga (monaco-decoration-itemColor) qo'llanmaydi. Qoida
// topilmasa (code-server yangilanib shakli boshqa) — build yiqiladi.
const (
	ideSelectedRuleOld = `.monaco-list:focus .selected .monaco-icon-label,.monaco-list:focus .selected .monaco-icon-label:after{color:inherit!important}`
	ideSelectedRuleNew = `.monaco-list:focus .selected .monaco-icon-label:not(.monaco-decoration-itemColor),` +
		`.monaco-list:focus .selected .monaco-icon-label:not(.monaco-decoration-itemColor):after{color:inherit!important}`
)

// sedPattern — sed ifodasidagi matn (ajratuvchi "#"): regex maxsus belgilari qochiriladi.
func sedPattern(s string) string {
	return strings.NewReplacer(".", `\.`, "*", `\*`, "[", `\[`, "]", `\]`, "^", `\^`, "$", `\$`).Replace(s)
}

// ideStage — kengaytmalar alohida bosqichda (code-server image ida curl va code-server bor): .vsix kesh papkada
// (sha256 mos kelsa qayta yuklanmaydi), tekshiriladi, code-server o'zi ochadi; natija — faqat kengaytma papkalari.
// Til serveri kengaytmalari (config steklari bo'yicha, lsp.go) ham shu yerda; ularning ranglarga tegadigan qismlari
// (grammatika, semantik token turlari, boshqa tillarning fayllari) olib tashlanadi — ide/lsp-strip.js.
func ideStage(b *strings.Builder, langs []IDELanguage) {
	const dir = "/opt/lens-ide-ext"
	fmt.Fprintf(b, "FROM %s AS lens-ide\n", CodeServerImage)
	b.WriteString("USER root\n")
	exts := append([]IDEExtension{}, IDEExtensions...)
	for _, l := range langs {
		exts = append(exts, l.Extensions...)
	}
	if len(langs) > 0 {
		fmt.Fprintf(b, "COPY --chmod=644 %s /opt/lens-lsp-strip.js\n", FileIDELSPStrip)
	}
	b.WriteString("RUN --mount=type=cache,id=lens-dev-vsix,target=/cache set -eu; \\\n")
	for _, e := range exts {
		f := "/cache/" + e.vsixName()
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c --status || curl -fsSL -o %s '%s'; \\\n", e.SHA256, f, f, e.URL())
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c -; \\\n", e.SHA256, f)
		fmt.Fprintf(b, "    code-server --extensions-dir %s --install-extension %s; \\\n", dir, f)
	}
	if len(langs) > 0 {
		fmt.Fprintf(b, "    /usr/lib/code-server/lib/node /opt/lens-lsp-strip.js %s", dir)
		for _, l := range langs {
			for _, e := range l.Extensions {
				fmt.Fprintf(b, " %s", e.installedPrefix())
			}
		}
		b.WriteString("; \\\n")
	}
	fmt.Fprintf(b, "    rm -f %s/extensions.json %s/.obsolete\n", dir, dir)
	// Shrift: code-server ning statik papkasiga va sahifaga (workbench.css dan keyin) — sahifa o'zgarmagan bo'lsa (code-server
	// yangilanib shakli boshqa) build yiqiladi, jim o'tib ketmaydi. Explorer dagi tanlangan qator git rangi — xuddi shunday.
	fmt.Fprintf(b, "RUN --mount=type=cache,id=lens-dev-fonts,target=/cache set -eu; mkdir -p %s; \\\n", IDEFontsDir)
	for _, f := range IDEFonts {
		c := "/cache/" + ideFontVersion + "-" + f.File
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c --status || curl -fsSL -o %s '%s'; \\\n", f.SHA256, c, c, f.URL())
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c -; install -m 644 %s %s/%s; \\\n", f.SHA256, c, c, IDEFontsDir, f.File)
	}
	fmt.Fprintf(b, "    sed -i 's#workbench/workbench.css\">#&\\n\\t\\t<link rel=\"stylesheet\" href=\"{{BASE}}/_static/src/browser/media/lens-fonts/fonts.css\">#' %s; \\\n", ideWorkbenchHTML)
	fmt.Fprintf(b, "    grep -q 'lens-fonts/fonts.css' %s; \\\n", ideWorkbenchHTML)
	fmt.Fprintf(b, "    sed -i 's#%s#%s#' %s; \\\n", sedPattern(ideSelectedRuleOld), ideSelectedRuleNew, ideWorkbenchCSS)
	fmt.Fprintf(b, "    grep -qF '%s' %s\n", ideSelectedRuleNew, ideWorkbenchCSS)
	fmt.Fprintf(b, "COPY --chmod=644 %s %s/fonts.css\n", FileIDEFontsCSS, IDEFontsDir)
	// lens kengaytmasi (va til serverlari sozlamalari) — boshqa kengaytmalar yonida; papkalar 755 (COPY --chmod yaratgan
	// papkaga ham qo'yiladi).
	own := "/opt/lens-ide-ext/lens.lens-ide"
	for _, f := range ideFiles {
		fmt.Fprintf(b, "COPY --chmod=644 %s %s/%s\n", f.Context, own, f.Name)
	}
	lspStage(b, langs)
	fmt.Fprintf(b, "COPY --chmod=755 %s /opt/lens-start\n", FileIDEStart)
	b.WriteString("RUN find /opt/lens-ide-ext -maxdepth 1 -type d -name 'lens.*' -exec chmod 755 {} +\n")
	lspGopls(b, langs)
}

// bundleFinal — to'plamning o'zi (FROM scratch: faqat fayllar; dev-runner `docker build --output type=local` bilan
// papkaga chiqaradi, konteynerga IDEMountDir sifatida faqat o'qish uchun ulanadi): code-server (yamoqlari bilan),
// builtin kengaytmalar, ishga tushirish skripti va stek til serverlari.
func bundleFinal(b *strings.Builder, langs []IDELanguage) {
	b.WriteString("FROM scratch\n")
	b.WriteString("COPY --from=lens-ide /usr/lib/code-server /code-server\n")
	b.WriteString("COPY --from=lens-ide /opt/lens-ide-ext/ /code-server/lib/vscode/extensions/\n")
	b.WriteString("COPY --from=lens-ide /opt/lens-start /start\n")
	lspFinal(b, langs)
}

// IDEMountDir — konteynerdagi IDE to'plami (faqat o'qish): code-server, kengaytmalar, til serverlari, start.
const IDEMountDir = "/opt/lens-ide"

// FileIDEStart — to'plamdagi ishga tushirish skripti (build konteksti nomi).
const FileIDEStart = "lens-ide-start.sh"

// ideReconnectGraceSec — brauzer oynasi uzilgandan keyin code-server extension host ni (va til serverlarini) shuncha
// saqlaydi (standart 3 soat — har yopilgan/qayta yuklangan oyna jdtls, kotlin-language-server ni 3 soat ushlab, 4 GB
// chegaraga yetkazardi; owner 2026-11-29). 10 daqiqa: telefon uxlab qolsa yoki tarmoq qisqa uzilsa sessiya tiklanadi,
// tashlab ketilgan oyna esa tez bo'shaydi.
const ideReconnectGraceSec = 600

// startScript — to'plamdagi start: stek holati (lspInit) va code-server (parolsiz — port faqat Tailscale IP da,
// owner qarori 2026-11-22). To'plamda — bayroqlar ham konteyner qayta yaratilmasdan yangilanadi.
func startScript(langs []IDELanguage) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n# lens brauzer IDE (lens-docs/38 24-qaror): dev-runner ning versiyali to'plamidan.\nset -eu\n")
	b.WriteString(lspInit(langs))
	fmt.Fprintf(&b, "exec %s/code-server/bin/code-server --bind-addr 0.0.0.0:%d --auth none --disable-telemetry "+
		"--disable-update-check --reconnection-grace-time %d %s\n", IDEMountDir, IDEContainerPort, ideReconnectGraceSec, WorkspaceDir)
	return b.String()
}

// bundleFiles — to'plam build konteksti.
func bundleFiles(langs []IDELanguage) map[string]string {
	var b strings.Builder
	b.WriteString("# lens brauzer IDE to'plami (lens-docs/38 24-qaror) — dev-runner config steklaridan yaratgan.\n")
	ideStage(&b, langs)
	bundleFinal(&b, langs)
	files := map[string]string{FileDockerfile: b.String(), FileIDEStart: startScript(langs)}
	for name, body := range ideContents() {
		files[name] = body
	}
	for name, body := range lspFiles(langs) {
		files[name] = body
	}
	return files
}

// IDEBundleFiles — config uchun IDE to'plami build konteksti (IDE siz config — nil).
func IDEBundleFiles(c Config) map[string]string {
	if !c.IDE {
		return nil
	}
	return bundleFiles(languagesOf(Stacks(c)))
}

// IDEBundleVersion — config uchun IDE to'plami versiyasi (12 hex; IDE siz — ""): bir xil steklar — bitta to'plam.
func IDEBundleVersion(c Config) string {
	if !c.IDE {
		return ""
	}
	return ideVersion(Stacks(c))
}
