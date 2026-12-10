package devspec

// Asosiy image relizlari va ulardagi paket nomlari (lens-docs/38 "AI taklifi"): AI taklifi uchun aniq faktlar va
// deterministik tekshiruv — ma'lum xato nomlar (masalan trixie da openjdk-17, "python" o'rniga "python3") maydon xatosi
// bilan rad etiladi va to'g'ri nom taklif qilinadi (2026-11-16 hodisasi: adbus-client2 — openjdk-17-jdk-headless
// debian:13.2 da yo'q, build_failed). Jadvalni BaseRepos bilan birga yangilang (yangi Debian/Ubuntu relizi chiqqanda).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Release — Debian/Ubuntu relizi va unda borligi tekshirilgan paket nomlari.
type Release struct {
	// Name — kod nomi (trixie); Distro — o'qiladigan nom (Debian 13).
	Name   string
	Distro string
	// JDK — openjdk-<N>-jdk-headless (birinchisi — tavsiya).
	JDK []string
	// Python, Build — tez-tez kerak bo'ladigan paketlar (bor nomlar).
	Python []string
	Build  []string
}

// releases — qo'llab-quvvatlanadigan relizlar (BaseRepos image lari shulardan biriga asoslangan).
var releases = []Release{
	{Name: "trixie", Distro: "Debian 13", JDK: []string{"openjdk-21-jdk-headless", "openjdk-25-jdk-headless"},
		Python: []string{"python3", "python3-venv", "python3-pip", "python3-dev"}, Build: []string{"build-essential", "pkg-config", "libssl-dev"}},
	{Name: "bookworm", Distro: "Debian 12", JDK: []string{"openjdk-17-jdk-headless"},
		Python: []string{"python3", "python3-venv", "python3-pip", "python3-dev"}, Build: []string{"build-essential", "pkg-config", "libssl-dev"}},
	{Name: "noble", Distro: "Ubuntu 24.04", JDK: []string{"openjdk-21-jdk-headless", "openjdk-17-jdk-headless", "openjdk-25-jdk-headless"},
		Python: []string{"python3", "python3-venv", "python3-pip", "python3-dev"}, Build: []string{"build-essential", "pkg-config", "libssl-dev"}},
	{Name: "jammy", Distro: "Ubuntu 22.04", JDK: []string{"openjdk-17-jdk-headless", "openjdk-11-jdk-headless", "openjdk-21-jdk-headless"},
		Python: []string{"python3", "python3-venv", "python3-pip", "python3-dev"}, Build: []string{"build-essential", "pkg-config", "libssl-dev"}},
}

// versionReleases — teg versiyasi bo'yicha (debian:13.2 → trixie, ubuntu:24.04 → noble).
var versionReleases = map[string]map[string]string{
	"debian": {"13": "trixie", "12": "bookworm"},
	"ubuntu": {"24.04": "noble", "22.04": "jammy"},
}

// BaseRelease — asosiy image relizi: teg ichidagi kod nomi (golang:1.26.10-trixie, eclipse-temurin:21-jdk-noble) yoki
// debian/ubuntu versiyasi. Aniqlanmasa — false (masalan golang:1.26.10 — variantsiz teg).
func BaseRelease(base string) (Release, bool) {
	ref, _, _ := strings.Cut(base, "@")
	repo, tag, ok := strings.Cut(ref, ":")
	if !ok {
		return Release{}, false
	}
	for _, r := range releases {
		if slices.Contains(strings.FieldsFunc(tag, func(c rune) bool { return c == '-' || c == '.' || c == '_' }), r.Name) {
			return r, true
		}
	}
	if byVersion, ok := versionReleases[repo]; ok {
		for v, name := range byVersion {
			if tag == v || strings.HasPrefix(tag, v+".") || strings.HasPrefix(tag, v+"-") {
				return releaseByName(name), true
			}
		}
	}
	return Release{}, false
}

func releaseByName(name string) Release {
	i := slices.IndexFunc(releases, func(r Release) bool { return r.Name == name })
	return releases[i]
}

// globalRenames — hamma relizlarda yo'q (eski yoki boshqa distributiv) nomlar → to'g'risi.
var globalRenames = map[string]string{
	"python":             "python3",
	"python-pip":         "python3-pip",
	"python-dev":         "python3-dev",
	"python-venv":        "python3-venv",
	"pip":                "python3-pip",
	"pip3":               "python3-pip",
	"mysql-client":       "default-mysql-client",
	"libmysqlclient-dev": "default-libmysqlclient-dev",
	"nodejs-legacy":      "nodejs",
	"openjdk":            "openjdk-21-jdk-headless",
	"java":               "openjdk-21-jdk-headless",
	"jdk":                "openjdk-21-jdk-headless",
}

// jdkPattern — openjdk-<N>-(jdk|jre)[-headless].
var jdkPattern = regexp.MustCompile(`^openjdk-([0-9]+)-(jdk|jre)(-headless)?$`)

// AptSuggestion — paket nomi asosiy image relizida ma'lum xato bo'lsa — to'g'ri nom. Reliz aniqlanmasa — faqat
// hamma relizlarda xato nomlar tekshiriladi.
func AptSuggestion(base, pkg string) (string, bool) {
	rel, known := BaseRelease(base)
	if s, ok := globalRenames[pkg]; ok {
		if known && strings.HasPrefix(s, "openjdk-") {
			s = rel.JDK[0]
		}
		return s, true
	}
	m := jdkPattern.FindStringSubmatch(pkg)
	if m == nil || !known {
		return "", false
	}
	for _, j := range rel.JDK {
		if strings.HasPrefix(j, "openjdk-"+m[1]+"-") {
			return "", false // bu reliz da shu JDK bor
		}
	}
	// Shu turdagi (jdk/jre, headless) eng mos nom.
	suggest := strings.Replace(rel.JDK[0], "-jdk-headless", "-"+m[2]+m[3], 1)
	return suggest, true
}

// FactsText — AI taklifi uchun relizlar va paket nomlari (prompt ichida; kod bilan bir manba).
func FactsText() string {
	var b strings.Builder
	b.WriteString("Base image releases and apt package names that EXIST there (use only these JDK/Python names):\n")
	for _, r := range releases {
		fmt.Fprintf(&b, "- %s (%s): JDK %s; Python %s; build %s.\n", r.Name, r.Distro, strings.Join(r.JDK, " | "),
			strings.Join(r.Python, ", "), strings.Join(r.Build, ", "))
	}
	b.WriteString("- debian:13.x = trixie, debian:12.x = bookworm, ubuntu:24.04 = noble, ubuntu:22.04 = jammy. For golang, node,\n" +
		"  python, php, ruby, rust use an explicit variant tag with the release name (e.g. golang:1.26.10-trixie,\n" +
		"  python:3.13.9-trixie, node:24.11.1-trixie); eclipse-temurin tags name the Ubuntu release (21-jdk-noble).\n")
	b.WriteString("- Never use python (use python3), pip (python3-pip), mysql-client (default-mysql-client), openjdk-8/11/17 on trixie.\n")
	return b.String()
}
