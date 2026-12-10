package devspec

import (
	"errors"
	"strings"
	"testing"
)

func TestBaseRelease(t *testing.T) {
	for base, want := range map[string]string{
		"debian:13.2": "trixie", "debian:13": "trixie", "debian:12.12-slim": "bookworm", "ubuntu:24.04": "noble", "ubuntu:22.04": "jammy",
		"golang:1.26.10-trixie": "trixie", "python:3.13.9-slim-bookworm": "bookworm", "eclipse-temurin:21-jdk-noble": "noble",
		"debian:13.2@sha256:" + strings.Repeat("a", 64): "trixie", "golang:1.26.10": "", "node:24.11.1": "", "debian:131": "",
	} {
		r, ok := BaseRelease(base)
		if (want == "") == ok || (ok && r.Name != want) {
			t.Errorf("%s: %+v %v (kutilgan %q)", base, r, ok, want)
		}
	}
}

// 2026-11-16 hodisasi: trixie da openjdk-17 yo'q — to'g'ri nom taklif qilinadi; relizda bor nom — o'tadi.
func TestAptSuggestion(t *testing.T) {
	cases := []struct {
		base, pkg, suggest string
		bad                bool
	}{
		{"debian:13.2", "openjdk-17-jdk-headless", "openjdk-21-jdk-headless", true},
		{"debian:13.2", "openjdk-11-jre", "openjdk-21-jre", true},
		{"debian:13.2", "openjdk-8-jdk", "openjdk-21-jdk", true},
		{"debian:13.2", "openjdk-21-jdk-headless", "", false},
		{"debian:13.2", "openjdk-25-jdk-headless", "", false},
		{"debian:12.12", "openjdk-17-jdk-headless", "", false},
		{"debian:12.12", "openjdk-21-jdk-headless", "openjdk-17-jdk-headless", true},
		{"ubuntu:22.04", "openjdk-11-jdk-headless", "", false},
		{"golang:1.26.10-trixie", "openjdk-17-jdk-headless", "openjdk-21-jdk-headless", true},
		{"golang:1.26.10", "openjdk-17-jdk-headless", "", false}, // reliz noma'lum — JDK tekshirilmaydi
		{"golang:1.26.10", "python", "python3", true},
		{"debian:13.2", "pip", "python3-pip", true},
		{"debian:13.2", "mysql-client", "default-mysql-client", true},
		{"debian:13.2", "java", "openjdk-21-jdk-headless", true},
		{"debian:12.12", "java", "openjdk-17-jdk-headless", true},
		{"debian:13.2", "python3", "", false},
		{"debian:13.2", "build-essential", "", false},
	}
	for _, tc := range cases {
		s, bad := AptSuggestion(tc.base, tc.pkg)
		if bad != tc.bad || s != tc.suggest {
			t.Errorf("%s %s: %q %v", tc.base, tc.pkg, s, bad)
		}
	}
}

func TestValidateAptUnknown(t *testing.T) {
	c := Config{Base: "debian:13.2", Apt: []string{"make", "openjdk-17-jdk-headless"}}
	Normalize(&c)
	var fe Errors
	if err := Validate(c); !errors.As(err, &fe) || fe["config.apt"].Code != CodeAptUnknown ||
		fe["config.apt"].Params["package"] != "openjdk-17-jdk-headless" || fe["config.apt"].Params["suggest"] != "openjdk-21-jdk-headless" {
		t.Fatalf("%v", err)
	}
	c.Apt = []string{"make", "openjdk-21-jdk-headless"}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
}

func TestFactsText(t *testing.T) {
	f := FactsText()
	for _, want := range []string{"trixie (Debian 13): JDK openjdk-21-jdk-headless | openjdk-25-jdk-headless", "bookworm", "noble", "python3-venv"} {
		if !strings.Contains(f, want) {
			t.Errorf("%q yo'q:\n%s", want, f)
		}
	}
}
