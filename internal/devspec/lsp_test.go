package devspec

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Til serverlari konteyner steki böyiça (owner 2026-11-29, lens-docs/38 24-qaror): Python konteynerida gopls yöq,
// Go konteynerida pyright yöq; steki yöq yoki IDE siz config ga ta'sir yöq.
func TestStacks(t *testing.T) {
	cases := []struct {
		name string
		c    Config
		want []Stack
	}{
		{"debian", Config{Base: "debian:13.2"}, nil},
		{"golang base", Config{Base: "golang:1.27.4-trixie"}, []Stack{StackGo}},
		{"go toolchain", Config{Base: "debian:13.2", Go: "1.26.10"}, []Stack{StackGo}},
		{"python base", Config{Base: "python:3.13.9-trixie"}, []Stack{StackPython}},
		{"apt python3", Config{Base: "debian:13.2", Apt: []string{"python3-venv"}}, []Stack{StackPython}},
		{"temurin", Config{Base: "eclipse-temurin:21-jdk-noble@sha256:" + strings.Repeat("a", 64)}, []Stack{StackJVM}},
		{"apt jdk", Config{Base: "debian:13.2", Apt: []string{"openjdk-21-jdk-headless"}}, []Stack{StackJVM}},
		{"node faqat", Config{Base: "node:24.11.1-trixie", Node: "24.11.1"}, nil},
		{"aralaş", Config{Base: "debian:13.2", Go: "1.26.10", Apt: []string{"openjdk-21-jre", "python3"}},
			[]Stack{StackGo, StackPython, StackJVM}},
		// faqat NDK li Android konteyneri (JDK yöq) — JVM serverlari yöq.
		{"ndk", Config{Base: "debian:13.2", Apt: []string{"cmake", "ninja-build", "unzip"}}, nil},
	}
	for _, tc := range cases {
		if got := Stacks(tc.c); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, kerak %v", tc.name, got, tc.want)
		}
	}
}

func lspConfig(base string, apt ...string) Config {
	return Config{Base: base, Apt: apt, Env: map[string]string{}, IDE: true}
}

func TestIDELanguageServers(t *testing.T) {
	hexSum := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, l := range IDELanguages {
		if len(l.Extensions) == 0 || len(l.Settings) == 0 {
			t.Errorf("%s: kengaytma yoki sozlama yöq", l.Stack)
		}
		for _, e := range l.Extensions {
			if !hexSum.MatchString(e.SHA256) || !strings.Contains(e.ID, ".") || e.Version == "" || strings.Contains(e.Version, "-") {
				t.Errorf("%s: %+v", l.Stack, e)
			}
		}
	}
	if !hexSum.MatchString(KotlinLS.SHA256) || !strings.HasPrefix(KotlinLS.URL, "https://github.com/fwcd/kotlin-language-server/releases/download/"+KotlinLS.Version+"/") {
		t.Errorf("KotlinLS: %+v", KotlinLS)
	}
	if u := (IDEExtension{"redhat.java", "1.58.0", "x", "linux-x64"}).URL(); u != "https://open-vsx.org/api/redhat/java/linux-x64/1.58.0/file/redhat.java-1.58.0@linux-x64.vsix" {
		t.Errorf("platforma URL: %s", u)
	}

	py := IDEBundleFiles(lspConfig("python:3.13.9-trixie"))
	goc := IDEBundleFiles(lspConfig("golang:1.27.4-trixie"))
	jvm := IDEBundleFiles(lspConfig("debian:13.2", "openjdk-21-jdk-headless"))
	plain := IDEBundleFiles(lspConfig("debian:13.2"))
	for name, f := range map[string]map[string]string{"python": py, "go": goc, "jvm": jvm} {
		d := f[FileDockerfile]
		if f[FileIDELSPPackage] == "" || f[FileIDELSPStrip] == "" ||
			!strings.Contains(d, "COPY --chmod=644 "+FileIDELSPPackage+" /opt/lens-ide-own/lens.lens-lsp/package.json\n") ||
			!strings.Contains(d, "/usr/lib/code-server/lib/node /opt/lens-lsp-strip.js /opt/lens-ide-ext ") {
			t.Errorf("%s: til serveri fayllari yoki lsp-strip yöq", name)
		}
	}
	// Stek böyiça: boşqa stekning serveri image ga tuşmaydi.
	for _, c := range []struct {
		name    string
		d       string
		has, no []string
	}{
		{"python", py[FileDockerfile], []string{"detachhead.basedpyright-1.40.2.vsix"}, []string{"golang.Go", "gopls", "redhat.java", "fwcd.kotlin", "kotlin-language-server"}},
		{"go", goc[FileDockerfile], []string{"golang.Go-0.58.0.vsix", "go install golang.org/x/tools/gopls@" + GoplsVersion, "COPY --from=lens-gopls /go/bin/gopls /bin/gopls\n", "--mount=type=cache,id=gomod,target=/go/pkg/mod"}, []string{"basedpyright", "redhat.java", "fwcd.kotlin"}},
		{"jvm", jvm[FileDockerfile], []string{"redhat.java-1.58.0@linux-x64.vsix", "fwcd.kotlin-0.2.36.vsix", "echo '" + KotlinLS.SHA256 + "  /cache/kotlin-language-server-" + KotlinLS.Version + ".zip' | sha256sum -c -;", "COPY --from=lens-ide /opt/lens-kls /kls\n", " redhat.java-1.58.0"}, []string{"golang.Go", "gopls", "basedpyright"}},
		{"plain", plain[FileDockerfile], []string{"AS lens-ide"}, []string{"lens-lsp", "golang.Go", "gopls", "basedpyright", "redhat.java", "fwcd.kotlin"}},
	} {
		for _, s := range c.has {
			if !strings.Contains(c.d, s) {
				t.Errorf("%s: Dockerfile da %q yöq", c.name, s)
			}
		}
		for _, s := range c.no {
			if strings.Contains(c.d, s) {
				t.Errorf("%s: Dockerfile da %q bölmasin", c.name, s)
			}
		}
	}
	// fwcd.kotlin ning birinçi oçilişdagi sörovi (javobsiz — server işga tuşmaydi) — holat fayli oldindan.
	ep := jvm[FileIDEStart]
	if i := strings.Index(ep, `echo '{"initialized":true}' > `+fwcdKotlinState+"/config.json"); i < 0 || i > strings.Index(ep, "code-server --bind-addr") {
		t.Errorf("JVM start: %s", ep)
	}
	if strings.Contains(py[FileIDEStart], "fwcd") {
		t.Error("Python entrypoint da Kotlin holati bölmasin")
	}
	if _, ok := plain[FileIDELSPPackage]; ok {
		t.Error("steki yöq config da lens-lsp bölmasin")
	}
	// gopls bosqiçi lens-ide bosqiçidan keyin: kotlin-language-server buyruqlari lens-ide da qolsin.
	mixed := IDEBundleFiles(lspConfig("golang:1.27.4-trixie", "openjdk-21-jdk-headless"))[FileDockerfile]
	if strings.Index(mixed, "unzip -q") > strings.Index(mixed, "FROM "+GoplsBuilder+" AS lens-gopls") {
		t.Error("kotlin-language-server lens-gopls bosqiçiga tuşib qoldi")
	}

	// Sozlamalar: semantik tokenlar öçiq, işlatilmagan nom xiralaşmaydi, code lens va inlay hint yöq.
	var pkg struct {
		Contributes struct {
			ConfigurationDefaults map[string]any `json:"configurationDefaults"`
		} `json:"contributes"`
	}
	if err := json.Unmarshal([]byte(goc[FileIDELSPPackage]), &pkg); err != nil {
		t.Fatal(err)
	}
	def := pkg.Contributes.ConfigurationDefaults
	if g, _ := def["gopls"].(map[string]any); g["ui.semanticTokens"] != false {
		t.Errorf("gopls semantik tokenlari: %v", def["gopls"])
	}
	if alt, _ := def["go.alternateTools"].(map[string]any); alt["gopls"] != goplsPath {
		t.Errorf("go.alternateTools: %v", def["go.alternateTools"])
	}
	if ed, _ := def["[go]"].(map[string]any); ed["editor.showUnused"] != false || ed["editor.codeLens"] != false || ed["editor.inlayHints.enabled"] != "off" {
		t.Errorf("[go]: %v", def["[go]"])
	}
	for _, l := range IDELanguages {
		for k := range l.Settings {
			if strings.HasPrefix(k, "[") && strings.Contains(k, ".") {
				t.Errorf("%s: %q — nuqtali til kaliti hamma standart sozlamalarni buzadi", l.Stack, k)
			}
		}
	}
	if _, ok := def["[python]"]; ok {
		t.Error("Go konteyneri sozlamalarida Python bölmasin")
	}
	pkg.Contributes.ConfigurationDefaults = nil
	if err := json.Unmarshal([]byte(jvm[FileIDELSPPackage]), &pkg); err != nil {
		t.Fatal(err)
	}
	def = pkg.Contributes.ConfigurationDefaults
	if def["kotlin.languageServer.path"] != kotlinLSPath || def["kotlin.debugAdapter.enabled"] != false ||
		def["redhat.telemetry.enabled"] != false || def["[java]"] == nil || def["[kotlin]"] == nil {
		t.Errorf("JVM sozlamalari: %v", def)
	}

	// Töplam versiyasi: faqat şu stek özgarsa özgaradi; dev image hash iga ta'sir qilmaydi.
	goCfg, jvmCfg := lspConfig("golang:1.27.4-trixie"), lspConfig("debian:13.2", "openjdk-21-jdk-headless")
	goBefore, jvmBefore, jvmImage := IDEBundleVersion(goCfg), IDEBundleVersion(jvmCfg), Hash(jvmCfg)
	jl := &IDELanguages[slices.IndexFunc(IDELanguages, func(l IDELanguage) bool { return l.Stack == StackJVM })]
	old := jl.Extensions[0].SHA256
	jl.Extensions[0].SHA256 = strings.Repeat("0", 64)
	goAfter, jvmAfter, jvmImageAfter := IDEBundleVersion(goCfg), IDEBundleVersion(jvmCfg), Hash(jvmCfg)
	jl.Extensions[0].SHA256 = old
	if goAfter != goBefore || jvmAfter == jvmBefore || jvmImageAfter != jvmImage {
		t.Errorf("hash: Java kengaytmasi özgarsa faqat JVM konteyneri qayta qurilsin (go %v, jvm %v)", goAfter != goBefore, jvmAfter != jvmBefore)
	}
	plainCfg := lspConfig("debian:13.2")
	plainBefore := IDEBundleVersion(plainCfg)
	ideLSPStrip += " "
	if IDEBundleVersion(goCfg) == goBefore || IDEBundleVersion(plainCfg) != plainBefore {
		t.Error("lsp-strip.js özgarsa faqat steki bor config hash i özgarsin")
	}
	ideLSPStrip = strings.TrimSuffix(ideLSPStrip, " ")
}

// lens semantik tokenlari til serverlaridan ustun (exclusive selektor, proposed API) — ranglar özgarmasin.
func TestIDESemanticExclusive(t *testing.T) {
	var pkg struct {
		EnabledAPIProposals []string `json:"enabledApiProposals"`
	}
	if err := json.Unmarshal([]byte(idePackage), &pkg); err != nil || !slices.Contains(pkg.EnabledAPIProposals, "documentFiltersExclusive") {
		t.Fatalf("enabledApiProposals: %v %v", pkg.EnabledAPIProposals, err)
	}
	for name, src := range map[string]string{"go-packages.js": ideGoPackages, "python-semantic.js": idePythonSemantic, "android-semantic.js": ideAndroidSemantic} {
		if !strings.Contains(src, "registerExclusive(") || strings.Contains(src, "registerDocumentSemanticTokensProvider(") {
			t.Errorf("%s: semantik provayder exclusive emas", name)
		}
	}
	if !strings.Contains(ideSemanticExclusive, "exclusive: true") {
		t.Error("semantic-exclusive.js")
	}
}

// Explorer: tanlangan özgargan fayl ham git rangida (owner 2026-11-29), staged fayl — özgargan bilan bir xil rang.
func TestIDEExplorerGitColors(t *testing.T) {
	if !slices.Contains(idePatches, idePatch{ideWorkbenchCSS, ideSelectedRuleOld, ideSelectedRuleNew}) {
		t.Fatal("workbench.css tuzatişi yöq")
	}
	var theme struct {
		Colors map[string]string `json:"colors"`
	}
	if err := json.Unmarshal([]byte(ideThemeDark), &theme); err != nil {
		t.Fatal(err)
	}
	if theme.Colors["gitDecoration.stageModifiedResourceForeground"] != theme.Colors["gitDecoration.modifiedResourceForeground"] ||
		theme.Colors["gitDecoration.stageDeletedResourceForeground"] != theme.Colors["gitDecoration.deletedResourceForeground"] {
		t.Errorf("staged ranglari: %v", theme.Colors)
	}
}

// code-server fayllari tuzatişlari: har biri sed + tekşiruv bilan, sed ajratuvçisi va qöştirnoq matn içida yöq.
func TestIDEPatches(t *testing.T) {
	d := IDEBundleFiles(lspConfig("debian:13.2"))[FileDockerfile]
	for _, p := range idePatches {
		if !strings.Contains(d, "sed -i 's#"+sedPattern(p.old)+"#"+p.new+"#g' "+p.file+"; \\\n") ||
			!strings.Contains(d, "grep -qF '"+p.new+"' "+p.file) {
			t.Errorf("%s: tuzatiş yöq", p.new)
		}
		if strings.ContainsAny(p.old, "#'\\") || strings.ContainsAny(p.new, "#'&\\") {
			t.Errorf("%q: sed ajratuvçisi, qöştirnoq yoki almaştiruvda & bor", p.new)
		}
	}
	// Telefon: desktop kengligi, zoom ruxsat (owner 2026-12-23).
	if !strings.Contains(ideViewportNew, "width=1280") || strings.Contains(ideViewportNew, "user-scalable=no") ||
		ideTouchOld != "touch-action:none" || ideTouchNew != "touch-action:pinch-zoom" {
		t.Error("viewport yoki touch-action")
	}
	// Pinch: touchstart bekor qilinmaydi, ikki barmoqli touch VS Code ga berilmaydi (owner 2026-12-24, telefonda tekşirildi).
	if strings.Contains(ideGestureStartNoPD, "preventDefault") || !strings.Contains(ideGestureStartPD, "preventDefault") ||
		!strings.Contains(ideGestureStartNew, "e.touches.length>1") || !strings.Contains(ideGestureMoveNew, "e.touches.length>1") {
		t.Error("Gesture tuzatişi")
	}
}

// Xotira: IDE li JVM stekida 6 GB, qolganlarida 4 GB (owner 2026-11-29).
func TestDevMemory(t *testing.T) {
	for _, tc := range []struct {
		c    Config
		want int
	}{
		{lspConfig("debian:13.2", "openjdk-21-jdk-headless"), DevMemoryJVMMB},
		{lspConfig("eclipse-temurin:21-jdk-noble"), DevMemoryJVMMB},
		{lspConfig("golang:1.27.4-trixie"), DevMemoryMB},
		{lspConfig("python:3.13.9-trixie"), DevMemoryMB},
		{Config{Base: "debian:13.2", Apt: []string{"openjdk-21-jdk-headless"}}, DevMemoryMB}, // IDE siz — til serverlari yöq
	} {
		if got := DevMemory(tc.c); got != tc.want {
			t.Errorf("%+v: %d, kerak %d", tc.c, got, tc.want)
		}
	}
}
