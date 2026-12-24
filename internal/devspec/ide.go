package devspec

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// Brauzer IDE ning JetBrains ga yaqin körinişi (owner qarori 2026-11-23, lens-docs/38 19–23-qarorlar): Open VSX
// kengaytmalari aniq versiya va sha256 bilan, lens ning öz kengaytmasi (ide/ — standart sozlamalar, faqat özgargan
// repolar körinadigan Commit oynasi, mobil rejim, JetBrains Dark / Islands Dark rang mavzulari, Android Studio va PyCharm
// ranglari uçun semantik tokenlar, Kotlin/TOML/ProGuard grammatikalari, Explorer dagi "Android" körinişi) va JetBrains Mono şrifti
// (code-server özi beradi — qurilmada örnatilişi şart emas). Hammasi code-server ning içki (builtin) kengaytmalari papkasiga
// qöyiladi: /root volume i (user kengaytmalari) ularni yopmaydi, image yangilansa — ular ham yangilanadi. Til serverlari
// (24-qaror) — konteyner steki böyiça, lsp.go.

// ideRenderVersion — IDE qismi (Dockerfile bosqiçlari) şakli; lens kengaytmasi fayllari va kengaytmalar röyxati
// ideVersion ga özi qöşiladi — ular özgarsa versiyani qölda oşiriş şart emas.
const ideRenderVersion = "5"

// IDEBuiltinDir — code-server içidagi builtin kengaytmalar papkasi (CodeServerImage dagi yöl).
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
	// Android körinişi va Java/Kotlin semantik ranglari (lens-docs/38 23-qaror).
	FileIDEAndroidProject  = "lens-ide-android-project.js"
	FileIDEAndroidView     = "lens-ide-android-view.js"
	FileIDEAndroidSemantic = "lens-ide-android-semantic.js"
	// Python içki nomlari PyCharm dagidek (lens-docs/38 23-qaror).
	FileIDEPythonSemantic = "lens-ide-python-semantic.js"
	// Kotlin grammatikasi (fwcd.kotlin 0.2.36 dan, MIT — litsenziya matni yonida; til serverisiz).
	FileIDEKotlinGrammar  = "lens-ide-kotlin.tmLanguage.json"
	FileIDEKotlinLanguage = "lens-ide-kotlin-language.json"
	FileIDEKotlinLicense  = "lens-ide-kotlin-grammar.LICENSE.txt"
	// TOML grammatikasi (libs.versions.toml; lens ning özi yozgan — VS Code da içki TOML yöq).
	FileIDETomlGrammar = "lens-ide-toml.tmLanguage.json"
	// ProGuard qoidalari grammatikasi (proguard-rules.pro; lens ning özi yozgan).
	FileIDEProguardGrammar = "lens-ide-proguard.tmLanguage.json"
	// lens semantik tokenlari til serverlaridan ustun (exclusive selektor; lens-docs/38 24-qaror).
	FileIDESemanticExclusive = "lens-ide-semantic-exclusive.js"
	// Commit oynasida test fayllarni aniqlaş (Testlarni yaşiriş).
	FileIDETestPaths = "lens-ide-test-paths.js"
)

// Töplam layerlari (bundleFinal): code-server va kengaytmalar katta, lens ning özgarişlari kiçik. Har biri alohida
// layer — lens kengaytmasi yoki yamoq özgarsa faqat kiçik layer qayta yoziladi, yamalmagan code-server layeri hamma
// töplamlarda bitta (HDD da 1.5 GB ni qayta yoziş 7 daqiqa olardi va şu payt dev konteynerlarning extension host i
// 60 s da işga tuşolmay, git körinmay qolardi; owner 2026-12-23).
const (
	codeServerDir = "/usr/lib/code-server"
	// ideExtDir — boşqa kengaytmalar (.vsix dan; faqat ularning röyxati özgarsa yangilanadi).
	ideExtDir = "/opt/lens-ide-ext"
	// ideOwnDir — lens ning öz kengaytmalari (lens.lens-ide, lens.lens-lsp).
	ideOwnDir = "/opt/lens-ide-own"
)

// IDEFontsDir — şrift fayllari code-server ning statik papkasida: brauzer ularni {{BASE}}/_static/... dan oladi.
const IDEFontsDir = "/usr/lib/code-server/src/browser/media/lens-fonts"

// ideWorkbenchHTML — code-server sahifasi: şrift CSS i şu yerga ulanadi (workbench.css dan keyin).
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

// ideContents — build kontekstidagi IDE fayllari mazmuni (BuildFiles va ideVersion uçun bitta röyxat).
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

// IDEFont — JetBrains Mono (SIL OFL 1.1) veb şrifti: rasmiy repo tegidan, sha256 bilan tekşiriladi.
type IDEFont struct {
	File   string
	SHA256 string
}

// ideFontVersion — JetBrains Mono relizi (github.com/JetBrains/JetBrainsMono, 2026-11-26 da tekşirilgan).
const ideFontVersion = "v2.304"

var IDEFonts = []IDEFont{
	{"JetBrainsMono-Regular.woff2", "a9cb1cd82332b23a47e3a1239d25d13c86d16c4220695e34b243effa999f45f2"},
	{"JetBrainsMono-Italic.woff2", "cb6a1b246318ed3885d7dffa14a2609297fe80e9b8e500bea33b52fa312a36a4"},
	{"JetBrainsMono-Bold.woff2", "c503cc5ec5f8b2c7666b7ecda1adf44bd45f2e6579b2eba0fc292150416588a2"},
	{"JetBrainsMono-BoldItalic.woff2", "3a013466c0eee979fb9d42c2d7a8887cd3645dc8b897cfc5b71781cf982efc5a"},
}

// URL — şrift fayli manzili (relizi tegi böyiça — özgarmaydi).
func (f IDEFont) URL() string {
	return "https://raw.githubusercontent.com/JetBrains/JetBrainsMono/" + ideFontVersion + "/fonts/webfonts/" + f.File
}

// IDEExtension — Open VSX kengaytmasi (publisher.name, versiya, .vsix sha256 — Open VSX dagi bilan tekşirilgan).
type IDEExtension struct {
	ID      string
	Version string
	SHA256  string
	// Platform — platformaga xos .vsix (masalan "linux-x64": redhat.java öz JRE si bilan); "" — universal.
	Platform string
}

// IDEExtensions — JetBrains ga yaqinlik uçun (2026-11-23 da tekşirilgan, hammasi stabil versiya). Webview li
// kengaytmalar (Git Graph, GitLens) yöq: IDE http da, brauzer secure context bermaydi — webview oynalari böş
// oçiladi (GitLens ning böş oynalarini yaşirib bölmadi). Blame, fayl tarixi, git log — VS Code ning özida.
var IDEExtensions = []IDEExtension{
	// IntelliJ IDEA klaviaturasi (MIT).
	{"k--kato.intellij-idea-keybindings", "1.7.8", "b5d779545eb4f755c4ebdf6f362fbe5120441fd5298627f14235165fea1c6cc1", ""},
	// Darcula mavzusi (MIT).
	{"rokoroku.vscode-theme-darcula", "1.2.3", "9cc94cc567c066418a2381b49034d2ddf62845bd865df95c266e37bbc4d04e9a", ""},
	// JetBrains ikonkalari (MIT; kodsiz — faqat ikonka mavzusi).
	{"chadalen.vscode-jetbrains-icon-theme", "2.40.0", "5887900e1a3b4ef49d52aec6b20a8acd5dede317e3dedef6dd69e123528b61ad", ""},
	// Jinja2 şablonlari sintaksisi (MIT; .j2, .jinja, .jinja2 va templates/ dagi .html — lens kengaytmasi sozlamasi).
	{"samuelcolvin.jinjahtml", "0.21.0", "95783cb21336d858b4d12da6f45055df26372959c34d0e8818582908c9eccc1d", ""},
}

// ideVersion — IDE töplami versiyasi: töplam build kontekstining (Dockerfile — hamma versiya va sha256 lar, lens
// kengaytmasi fayllari, til serverlari sozlamalari, işga tuşiriş skripti) hash i. Til serverlari faqat config dagi
// steklar uçun: masalan Java kengaytmasi yangilansa Go konteynerlari uçun töplam özgarmaydi.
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

// URL — Open VSX yuklab oliş manzili.
func (e IDEExtension) URL() string {
	publisher, name, _ := strings.Cut(e.ID, ".")
	if e.Platform != "" {
		return fmt.Sprintf("https://open-vsx.org/api/%s/%s/%s/%s/file/%s", publisher, name, e.Platform, e.Version, e.vsixName())
	}
	return fmt.Sprintf("https://open-vsx.org/api/%s/%s/%s/file/%s", publisher, name, e.Version, e.vsixName())
}

// installedPrefix — code-server örnatgan papka nomining boşi (kiçik harf; platformaga xosida davomi bor).
func (e IDEExtension) installedPrefix() string { return strings.ToLower(e.ID) + "-" + e.Version }

// ideWorkbenchCSS — code-server sahifasi stillari (Explorer dagi git ranglari tuzatişi — ideStage).
const ideWorkbenchCSS = "/usr/lib/code-server/lib/vscode/out/vs/code/browser/workbench/workbench.css"

// Explorer da tanlangan qator git rangini yöqotardi (owner 2026-11-29: "M çiqadi, fayl nomining rangi özgarmaydi"):
// VS Code ning `.monaco-list:focus .selected .monaco-icon-label{color:inherit!important}` qoidasi röyxat fokusda bölganda
// (fayl bosilganda doim şunday) tanlangan özgargan faylning nomini ham, M belgisini ham oq qiladi. JetBrains da
// tanlangan fayl ham kök qoladi — qoida git rangi bor yorliqlarga (monaco-decoration-itemColor) qöllanmaydi. Qoida
// topilmasa (code-server yangilanib şakli boşqa) — build yiqiladi.
const (
	ideSelectedRuleOld = `.monaco-list:focus .selected .monaco-icon-label,.monaco-list:focus .selected .monaco-icon-label:after{color:inherit!important}`
	ideSelectedRuleNew = `.monaco-list:focus .selected .monaco-icon-label:not(.monaco-decoration-itemColor),` +
		`.monaco-list:focus .selected .monaco-icon-label:not(.monaco-decoration-itemColor):after{color:inherit!important}`
)

// Telefonda IDE desktop körinişida (owner 2026-12-23: kodni telefonda review qiliş): sahifa ideViewportWidth px kenglikda
// çiziladi va ekranga sigdirib kiçraytiriladi, barmoq bilan kattalaştirsa böladi. code-server viewport ni qurilma
// kengligiga qotirib zoom ni öçiradi; pinch ni yana ikki narsa bloklaydi (owner 2026-12-24: "zoom işlamadi", telefonda
// tekşirildi — har biri yolğiz yetmaydi):
//   - CSS dagi touch-action:none (workbench, röyxat qatorlari, sash...) — hammasi pinch-zoom ga;
//   - VS Code ning Gesture i (touch.ts): editor, röyxat va panellarda touchstart va touchmove ni preventDefault qiladi,
//     Chrome esa boşlanişi bekor qilingan touch ketma-ketligida pinch qilmaydi. touchstart endi bekor qilinmaydi
//     (sahifani aylantirişni touch-action, sintetik sichqonça va click ni touchend dagi preventDefault toxtatadi),
//     ikki barmoqli touch esa VS Code ga berilmaydi — uni brauzer pinch qiladi.
//
// Bir barmoq bilan aylantiriş, teginiş va uzoq bosiş (menyu) VS Code ning özida qoladi. Desktop brauzer (touch yöq)
// viewport ni hisobga olmaydi, Gesture esa umuman yaratilmaydi.
const ideViewportWidth = 1280

// ideWorkbenchJS — code-server sahifasining skripti (Gesture tuzatişi).
const ideWorkbenchJS = "/usr/lib/code-server/lib/vscode/out/vs/code/browser/workbench/workbench.js"

const (
	ideViewportOld = `<meta name="viewport" content="width=device-width, initial-scale=1.0, maximum-scale=1.0, minimum-scale=1.0, user-scalable=no">`
	ideTouchOld    = `touch-action:none`
	ideTouchNew    = `touch-action:pinch-zoom`

	ideGestureStartOld  = `onTouchStart(e){let t=Date.now();`
	ideGestureStartNew  = `onTouchStart(e){if(e.touches.length>1){this.dispatched=!1;return}let t=Date.now();`
	ideGestureStartPD   = `this.dispatchEvent(a)}this.dispatched&&(e.preventDefault(),e.stopPropagation(),this.dispatched=!1)}onTouchEnd(`
	ideGestureStartNoPD = `this.dispatchEvent(a)}this.dispatched=!1}onTouchEnd(`
	ideGestureMoveOld   = `onTouchMove(e){let t=Date.now();`
	ideGestureMoveNew   = `onTouchMove(e){if(e.touches.length>1){this.dispatched=!1;return}let t=Date.now();`
)

var ideViewportNew = fmt.Sprintf(`<meta name="viewport" content="width=%d, user-scalable=yes">`, ideViewportWidth)

// idePatch — code-server faylidagi aniq matn almaştiruvi (hamma uçraği); matn topilmasa (code-server yangilanib şakli
// boşqa) build yiqiladi, jim ötib ketmaydi.
type idePatch struct{ file, old, new string }

var idePatches = []idePatch{
	{ideWorkbenchCSS, ideSelectedRuleOld, ideSelectedRuleNew},
	{ideWorkbenchHTML, ideViewportOld, ideViewportNew},
	{ideWorkbenchCSS, ideTouchOld, ideTouchNew},
	{ideWorkbenchJS, ideGestureStartOld, ideGestureStartNew},
	{ideWorkbenchJS, ideGestureStartPD, ideGestureStartNoPD},
	{ideWorkbenchJS, ideGestureMoveOld, ideGestureMoveNew},
}

// sedPattern — sed ifodasidagi matn (ajratuvçi "#"): regex maxsus belgilari qoçiriladi.
func sedPattern(s string) string {
	return strings.NewReplacer(".", `\.`, "*", `\*`, "[", `\[`, "]", `\]`, "^", `\^`, "$", `\$`).Replace(s)
}

// ideStage — kengaytmalar alohida bosqiçda (code-server image ida curl va code-server bor): .vsix keş papkada
// (sha256 mos kelsa qayta yuklanmaydi), tekşiriladi, code-server özi oçadi; natija — faqat kengaytma papkalari.
// Til serveri kengaytmalari (config steklari böyiça, lsp.go) ham şu yerda; ularning ranglarga tegadigan qismlari
// (grammatika, semantik token turlari, boşqa tillarning fayllari) olib taşlanadi — ide/lsp-strip.js.
func ideStage(b *strings.Builder, langs []IDELanguage) {
	const dir = ideExtDir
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
	// Şrift: code-server ning statik papkasiga va sahifaga (workbench.css dan keyin) — sahifa özgarmagan bölsa (code-server
	// yangilanib şakli boşqa) build yiqiladi, jim ötib ketmaydi. Explorer dagi tanlangan qator git rangi — xuddi şunday.
	fmt.Fprintf(b, "RUN --mount=type=cache,id=lens-dev-fonts,target=/cache set -eu; mkdir -p %s; \\\n", IDEFontsDir)
	for _, f := range IDEFonts {
		c := "/cache/" + ideFontVersion + "-" + f.File
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c --status || curl -fsSL -o %s '%s'; \\\n", f.SHA256, c, c, f.URL())
		fmt.Fprintf(b, "    echo '%s  %s' | sha256sum -c -; install -m 644 %s %s/%s; \\\n", f.SHA256, c, c, IDEFontsDir, f.File)
	}
	fmt.Fprintf(b, "    sed -i 's#workbench/workbench.css\">#&\\n\\t\\t<link rel=\"stylesheet\" href=\"{{BASE}}/_static/src/browser/media/lens-fonts/fonts.css\">#' %s; \\\n", ideWorkbenchHTML)
	fmt.Fprintf(b, "    grep -q 'lens-fonts/fonts.css' %s; \\\n", ideWorkbenchHTML)
	for i, p := range idePatches {
		end := "; \\\n"
		if i == len(idePatches)-1 {
			end = "\n"
		}
		fmt.Fprintf(b, "    sed -i 's#%s#%s#g' %s; \\\n", sedPattern(p.old), p.new, p.file)
		fmt.Fprintf(b, "    grep -qF '%s' %s%s", p.new, p.file, end)
	}
	fmt.Fprintf(b, "COPY --chmod=644 %s %s/fonts.css\n", FileIDEFontsCSS, IDEFontsDir)
	// lens kengaytmasi (va til serverlari sozlamalari) — boşqa kengaytmalar yonida; papkalar 755 (COPY --chmod yaratgan
	// papkaga ham qöyiladi).
	own := ideOwnDir + "/lens.lens-ide"
	for _, f := range ideFiles {
		fmt.Fprintf(b, "COPY --chmod=644 %s %s/%s\n", f.Context, own, f.Name)
	}
	lspStage(b, langs)
	fmt.Fprintf(b, "COPY --chmod=755 %s /opt/lens-start\n", FileIDEStart)
	fmt.Fprintf(b, "RUN find %s -maxdepth 1 -type d -name 'lens.*' -exec chmod 755 {} +\n", ideOwnDir)
	lspGopls(b, langs)
}

// bundleFinal — töplamning özi (FROM scratch: faqat fayllar; konteynerga IDEMountDir sifatida faqat öqiş uçun
// ulanadi): code-server, kengaytmalar, yamoqlar, işga tuşiriş skripti va stek til serverlari. Layerlar kattadan
// kiçikka va kam özgaradigandan köp özgaradiganga (yuqoridagi izoh): yamalmagan code-server to'g'ridan-to'g'ri asl
// image dan, yamalgan fayllar va şriftlar ustidan alohida layer.
func bundleFinal(b *strings.Builder, langs []IDELanguage) {
	b.WriteString("FROM scratch\n")
	fmt.Fprintf(b, "COPY --from=%s %s /code-server\n", CodeServerImage, codeServerDir)
	fmt.Fprintf(b, "COPY --from=lens-ide %s/ /code-server/lib/vscode/extensions/\n", ideExtDir)
	lspFinal(b, langs)
	fmt.Fprintf(b, "COPY --from=lens-ide %s/ /code-server/lib/vscode/extensions/\n", ideOwnDir)
	for _, f := range idePatchedFiles() {
		fmt.Fprintf(b, "COPY --from=lens-ide %s /code-server%s\n", f, strings.TrimPrefix(f, codeServerDir))
	}
	fmt.Fprintf(b, "COPY --from=lens-ide %s/ /code-server%s/\n", IDEFontsDir, strings.TrimPrefix(IDEFontsDir, codeServerDir))
	b.WriteString("COPY --from=lens-ide /opt/lens-start /start\n")
}

// idePatchedFiles — yamalgan code-server fayllari (idePatches tartibida, takrorsiz).
func idePatchedFiles() []string {
	var files []string
	for _, p := range idePatches {
		if !slices.Contains(files, p.file) {
			files = append(files, p.file)
		}
	}
	return files
}

// IDEMountDir — konteynerdagi IDE töplami (faqat öqiş): code-server, kengaytmalar, til serverlari, start.
const IDEMountDir = "/opt/lens-ide"

// FileIDEStart — töplamdagi işga tuşiriş skripti (build konteksti nomi).
const FileIDEStart = "lens-ide-start.sh"

// ideReconnectGraceSec — brauzer oynasi uzilgandan keyin code-server extension host ni (va til serverlarini) şunça
// saqlaydi (standart 3 soat — har yopilgan/qayta yuklangan oyna jdtls, kotlin-language-server ni 3 soat uşlab, 4 GB
// çegaraga yetkazardi; owner 2026-11-29). 10 daqiqa: telefon uxlab qolsa yoki tarmoq qisqa uzilsa sessiya tiklanadi,
// taşlab ketilgan oyna esa tez böşaydi.
const ideReconnectGraceSec = 600

// startScript — töplamdagi start: stek holati (lspInit) va code-server (parolsiz — port faqat Tailscale IP da,
// owner qarori 2026-11-22). --disable-workspace-trust: /workspace — proyektning özi, Restricted Mode da git va
// kengaytmalar öçiq qolardi. Töplamda — bayroqlar ham konteyner qayta yaratilmasdan yangilanadi.
func startScript(langs []IDELanguage) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n# lens brauzer IDE (lens-docs/38 24-qaror): dev-runner ning versiyali töplamidan.\nset -eu\n")
	b.WriteString(lspInit(langs))
	fmt.Fprintf(&b, "exec %s/code-server/bin/code-server --bind-addr 0.0.0.0:%d --auth none --disable-telemetry "+
		"--disable-update-check --disable-workspace-trust --reconnection-grace-time %d %s\n", IDEMountDir, IDEContainerPort, ideReconnectGraceSec, WorkspaceDir)
	return b.String()
}

// bundleFiles — töplam build konteksti.
func bundleFiles(langs []IDELanguage) map[string]string {
	var b strings.Builder
	b.WriteString("# lens brauzer IDE töplami (lens-docs/38 24-qaror) — dev-runner config steklaridan yaratgan.\n")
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

// IDEBundleFiles — config uçun IDE töplami build konteksti (IDE siz config — nil).
func IDEBundleFiles(c Config) map[string]string {
	if !c.IDE {
		return nil
	}
	return bundleFiles(languagesOf(Stacks(c)))
}

// IDEBundleVersion — config uçun IDE töplami versiyasi (12 hex; IDE siz — ""): bir xil steklar — bitta töplam.
func IDEBundleVersion(c Config) string {
	if !c.IDE {
		return ""
	}
	return ideVersion(Stacks(c))
}
