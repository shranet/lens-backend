package devspec

import (
	"fmt"
	"sort"
	"strings"
)

// Build fayllari — tekşirilgan config dan (Validate dan ótmagan config bilan çaqirilmaydi). Hamma qiymat qolip
// bilan tekşirilgan, şuning uçun qoçirişsiz yoziladi.

// basePackages — har dev image da: git (push uçun ssh mijozi bilan), sertifikatlar, ps. SSH server yóq: konteynerga
// faqat brauzer IDE orqali kiriladi (owner qarori 2026-12-11).
var basePackages = []string{"ca-certificates", "git", "less", "openssh-client", "procps"}

// basePath — sessiyalardagi PATH (/etc/environment va profile.d ham). VenvDir/bin birinçi: pip dagi requirements image
// içidagi venv da, terminal ham, basedpyright ("python.pythonPath": "python3") ham uni topadi; venv yóq bólsa — tizim
// python3.
const basePath = VenvDir + "/bin:/usr/local/go/bin:/root/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// GoImage, NodeImage — toolchain manbalari (rasmiy, glibc).
func GoImage(v string) string   { return "golang:" + v + "-trixie" }
func NodeImage(v string) string { return "node:" + v + "-trixie-slim" }

// githubKnownHosts — github.com host kalitlari (2026-12-11 da ssh-keyscan bilan olingan, barmoq izlari GitHub ning
// rasmiy róyxati bilan bir xil: ED25519 SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU, ECDSA
// SHA256:p2QAMXNIC1TJYWeIOttrVc98/R1BUFWu3/LiyKgUfQM, RSA SHA256:uNiVztksCsDhcc0u9e8BujQXVUpKZIDTMczCvj3tD2s): git push
// birinçi ulanişda kalit sóramaydi va almaştirilgan kalitga ulanmaydi.
const githubKnownHosts = `github.com ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBEmKSENjQEezOmxkZMy7opKgwFB9nkt5YRrYMjNuG5N87uRgg6CLrbo5wAdT/y6v0mKV0U2w0WZ2YB/++Tpockg=
github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl
github.com ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQCj7ndNxQowgcQnjshcLrqPEiiphnt+VTTvDP6mHBL9j1aNUkY4Ue1gvwnGLVlOhGeYrnZaMgRK6+PKCUXaDbC7qtbW8gIkhL7aGCsOr/C56SJMy/BCZfxd1nWzAOxSDPgVsmerOBYfNqltV9/hWCqBywINIR+5dIg6JTJ72pcEpEjcYgXkE2YEFXV1JHnsKgbLWNlhScqb2UmyRkQyytRLtL+38TGxkxCflmO+5Z8CSSNY7GidjMIZ7Q4zMjA2n1nGrlTDkzwDCsw+wqFPGQA179cnfGWOWRVruj16z6XyvxvjJwbz0wQZ75XK5tKSb7FNyeIEs4TT4jk+S4dhPeAUC5y+bDYirYgM4GC7uEnztnZyaVWQ7B381AK4Qdrwt51ZqExKbQpTUNn+EjqoTwvqNj4kqx5QUCI0ThS/YkOxJCXmPUWZbhjpCg56i+2aB6CmK2JGhn57K5mj0MNdBXA4/WnwH6XoPWJzK5Nyu2zB3nAZp+S5hpQs+p1vN1/wsjk=
`

// FileKnownHosts — build kontekstidagi tizim known_hosts fayli.
const FileKnownHosts = "ssh_known_hosts"

// BuildFiles — dev image build konteksti: fayl nomi → mazmun. Brauzer IDE (code-server, kengaytmalar, til serverlari)
// image da yóq — dev-runner uni alohida versiyali tóplam sifatida quradi va konteynerga IDEMountDir ga ulaydi
// (bundle.go, lens-docs/38 24-qaror): IDE yangilansa image qayta qurilmaydi va konteyner qayta yaratilmaydi.
// reqs — c.Pip dagi requirements matnlari (óşa tartibda; agent proyekt papkasidan óqiydi).
func BuildFiles(c Config, reqs ...string) map[string]string {
	f := map[string]string{
		FileDockerfile:  Dockerfile(c),
		FileEntrypoint:  entrypoint(c.IDE),
		FileProfile:     profile(c.Env),
		FileEnvironment: environment(c.Env),
		FileKnownHosts:  githubKnownHosts,
	}
	for i, r := range reqs {
		f[requirementsFile(i)] = r
	}
	return f
}

// requirementsFile — build kontekstidagi i-requirements fayli.
func requirementsFile(i int) string { return fmt.Sprintf("lens-req-%d.txt", i) }

// Dockerfile — syntax direktivasi yóq (BuildKit ning içki frontendi; taşqi frontend image i tortilmasin).
func Dockerfile(c Config) string {
	var b strings.Builder
	b.WriteString("# lens dev konteyner (lens-docs/38-devcontainer.md) — lens-dev-agent config dan yaratgan.\n")
	if c.Go != "" {
		fmt.Fprintf(&b, "FROM %s AS lens-go\n", GoImage(c.Go))
	}
	if c.Node != "" {
		fmt.Fprintf(&b, "FROM %s AS lens-node\n", NodeImage(c.Node))
	}
	fmt.Fprintf(&b, "FROM %s\n", c.Base)
	b.WriteString("ENV DEBIAN_FRONTEND=noninteractive\n")
	b.WriteString("RUN rm -f /etc/apt/apt.conf.d/docker-clean\n")
	pkgs := append(append([]string{}, basePackages...), c.Apt...)
	b.WriteString("RUN --mount=type=cache,id=lens-dev-apt-cache,target=/var/cache/apt,sharing=locked \\\n")
	b.WriteString("    --mount=type=cache,id=lens-dev-apt-lists,target=/var/lib/apt/lists,sharing=locked \\\n")
	fmt.Fprintf(&b, "    apt-get update && apt-get install -y --no-install-recommends %s\n", strings.Join(pkgs, " "))
	if c.Go != "" {
		b.WriteString("COPY --from=lens-go /usr/local/go /usr/local/go\n")
	}
	if c.Node != "" {
		b.WriteString("COPY --from=lens-node /usr/local/bin/node /usr/local/bin/node\n")
		b.WriteString("COPY --from=lens-node /usr/local/lib/node_modules /usr/local/lib/node_modules\n")
		b.WriteString("RUN ln -sf ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm && " +
			"ln -sf ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx\n")
	}
	if len(c.Pip) > 0 {
		// venv image içida: kontekst faqat build vaqtida ulanadi (qatlamda requirements nusxasi qolmaydi), pip keşi —
		// BuildKit keşi.
		b.WriteString("RUN --mount=type=bind,target=/tmp/lens-ctx --mount=type=cache,id=pip,target=/root/.cache/pip \\\n")
		fmt.Fprintf(&b, "    python3 -m venv %s && %s/bin/pip install", VenvDir, VenvDir)
		for i := range c.Pip {
			fmt.Fprintf(&b, " -r /tmp/lens-ctx/%s", requirementsFile(i))
		}
		b.WriteString("\n")
	}
	if c.IDE {
		// code-server — IDE tóplamida (start da ulanadi); terminaldagi `code-server` buyruǵi uçun havola.
		fmt.Fprintf(&b, "RUN ln -sf %s/code-server/bin/code-server /usr/local/bin/code-server\n", IDEMountDir)
	}
	fmt.Fprintf(&b, "COPY --chmod=755 %s /usr/local/sbin/lens-entrypoint\n", FileEntrypoint)
	fmt.Fprintf(&b, "COPY --chmod=644 %s /etc/profile.d/lens-dev.sh\n", FileProfile)
	fmt.Fprintf(&b, "COPY --chmod=644 %s /etc/environment\n", FileEnvironment)
	fmt.Fprintf(&b, "COPY --chmod=644 %s /etc/ssh/ssh_known_hosts\n", FileKnownHosts)
	// /workspace — proyekt papkasining ózi (bind): egasi konteynerda boşqa uid kórinişida bólişi mumkin.
	b.WriteString("RUN git config --system safe.directory '*'\n")
	fmt.Fprintf(&b, "RUN mkdir -p %s\n", WorkspaceDir)
	fmt.Fprintf(&b, "ENV PATH=%s\n", basePath)
	for _, k := range sortedKeys(c.Env) {
		fmt.Fprintf(&b, "ENV %s=\"%s\"\n", k, c.Env[k])
	}
	fmt.Fprintf(&b, "WORKDIR %s\n", WorkspaceDir)
	if c.IDE {
		fmt.Fprintf(&b, "EXPOSE %d\n", IDEContainerPort)
	}
	b.WriteString("ENTRYPOINT [\"/usr/local/sbin/lens-entrypoint\"]\n")
	return b.String()
}

// entrypoint — git push kaliti (/root volume da bir marta) va brauzer IDE oldingi planda (PID 1 — --init dagi tini):
// tóplamdagi start (IDEMountDir/start: code-server, parolsiz — port faqat Tailscale IP da, owner qarori 2026-11-22)
// yiqilsa qayta kótariladi. IDE siz config da konteyner faqat uxlaydi (slens agenti IDE ni doim yoqadi).
func entrypoint(ide bool) string {
	var b strings.Builder
	b.WriteString(`#!/bin/sh
# lens dev konteyner (lens-docs/38-devcontainer.md): brauzer IDE oldingi planda.
set -eu
# git push uçun konteynerning óz kaliti (/root volume da qoladi): owner ning ssh-agent i konteynerga berilmaydi — public
# kalitni foydalanuvçi GitHub ga ózi qóşadi (panel «Dev konteyner» da kórinadi).
if [ ! -s /root/.ssh/id_ed25519 ]; then
	mkdir -p /root/.ssh && chmod 700 /root/.ssh
	ssh-keygen -q -t ed25519 -N '' -C "slens-dev@$(hostname)" -f /root/.ssh/id_ed25519
fi
`)
	if ide {
		fmt.Fprintf(&b, `while :; do
	%s/start || true
	sleep 5
done
`, IDEMountDir)
	} else {
		b.WriteString("exec sleep infinity\n")
	}
	return b.String()
}

// profile — login shell lar uçun (qiymatlarda apostrof yóq — Validate).
func profile(env map[string]string) string {
	var b strings.Builder
	b.WriteString("# lens dev konteyner (lens-docs/38-devcontainer.md)\n")
	fmt.Fprintf(&b, "export PATH='%s'\n", basePath)
	for _, k := range sortedKeys(env) {
		fmt.Fprintf(&b, "export %s='%s'\n", k, env[k])
	}
	return b.String()
}

// environment — pam_env (har SSH sessiyasi, JetBrains buyruqlari ham).
func environment(env map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "PATH=\"%s\"\n", basePath)
	for _, k := range sortedKeys(env) {
		fmt.Fprintf(&b, "%s=\"%s\"\n", k, env[k])
	}
	return b.String()
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
