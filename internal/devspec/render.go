package devspec

import (
	"fmt"
	"sort"
	"strings"
)

// Build fayllari — tekshirilgan config dan (Validate dan o'tmagan config bilan chaqirilmaydi). Hamma qiymat qolip
// bilan tekshirilgan, shuning uchun qochirishsiz yoziladi.

// basePackages — har dev image da: SSH, git, sertifikatlar, ps (JetBrains va idle tekshiruvi uchun ham).
var basePackages = []string{"ca-certificates", "git", "less", "openssh-server", "procps"}

// basePath — sessiyalardagi PATH (SSH sessiyasi konteyner ENV ini meros qilmaydi — /etc/environment va profile.d).
const basePath = "/usr/local/go/bin:/root/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// GoImage, NodeImage — toolchain manbalari (rasmiy, glibc).
func GoImage(v string) string   { return "golang:" + v + "-trixie" }
func NodeImage(v string) string { return "node:" + v + "-trixie-slim" }

// BuildFiles — dev image build konteksti: fayl nomi → mazmun. Brauzer IDE (code-server, kengaytmalar, til serverlari)
// image da yo'q — dev-runner uni alohida versiyali to'plam sifatida quradi va konteynerga IDEMountDir ga ulaydi
// (bundle.go, lens-docs/38 24-qaror): IDE yangilansa image qayta qurilmaydi va konteyner qayta yaratilmaydi.
func BuildFiles(c Config) map[string]string {
	return map[string]string{
		FileDockerfile:  Dockerfile(c),
		FileSSHD:        sshdConfig,
		FileEntrypoint:  entrypoint(c.IDE),
		FileProfile:     profile(c.Env),
		FileEnvironment: environment(c.Env),
	}
}

// Dockerfile — syntax direktivasi yo'q (BuildKit ning ichki frontendi; tashqi frontend image i tortilmasin).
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
	if c.IDE {
		// code-server — IDE to'plamida (start da ulanadi); terminaldagi `code-server` buyrug'i uchun havola.
		fmt.Fprintf(&b, "RUN ln -sf %s/code-server/bin/code-server /usr/local/bin/code-server\n", IDEMountDir)
	}
	fmt.Fprintf(&b, "COPY --chmod=644 %s /etc/ssh/sshd_config.d/00-lens.conf\n", FileSSHD)
	fmt.Fprintf(&b, "COPY --chmod=755 %s /usr/local/sbin/lens-entrypoint\n", FileEntrypoint)
	fmt.Fprintf(&b, "COPY --chmod=644 %s /etc/profile.d/lens-dev.sh\n", FileProfile)
	fmt.Fprintf(&b, "COPY --chmod=644 %s /etc/environment\n", FileEnvironment)
	fmt.Fprintf(&b, "RUN mkdir -p %s /run/sshd %s && chmod 700 %s\n", HostKeysDir, WorkspaceDir, HostKeysDir)
	fmt.Fprintf(&b, "ENV PATH=%s\n", basePath)
	for _, k := range sortedKeys(c.Env) {
		fmt.Fprintf(&b, "ENV %s=\"%s\"\n", k, c.Env[k])
	}
	fmt.Fprintf(&b, "WORKDIR %s\n", WorkspaceDir)
	b.WriteString("EXPOSE 22\n")
	if c.IDE {
		fmt.Fprintf(&b, "EXPOSE %d\n", IDEContainerPort)
	}
	b.WriteString("ENTRYPOINT [\"/usr/local/sbin/lens-entrypoint\"]\n")
	return b.String()
}

// sshdConfig — Debian sshd_config "Include sshd_config.d/*.conf" ni boshida o'qiydi, birinchi qiymat ustun: 00-lens.conf
// asosiy fayldagi qiymatlarni yopadi. DIQQAT: bu sozlamalar owner ni HIMOYA QILMAYDI — konteyner (image, sshd, JetBrains
// backend, /workspace) claude nazoratida, uni o'zgartirish mumkin. Ular faqat tasodifiy ochiqlikni yopadi; owner ning
// himoyasi — mijoz tomonida (panel ~/.ssh/config bloki: ForwardAgent no, ForwardX11 no, alohida kalit IdentitiesOnly,
// RemoteForward yo'q; lens-docs/38 "Xavfsizlik", 0). Parol yo'q, root faqat kalit bilan, kalitlar — agent papkasi (faqat o'qish; agent
// har tekshiruvda yangilaydi — o'chirilgan kalit 5 daqiqada ishlamay qoladi). Agent yo'naltirish YO'Q: konteynerdagi
// har kod (claude/AI yozgan /workspace ham) owner ning ssh-agent i orqali uning hamma serverlariga kira olardi. Port
// yo'naltirish faqat lokal va faqat konteynerning o'z loopback iga — JetBrains Remote Development backend i shu orqali
// ulanadi (servislar va tarmoqqa tunnel emas).
const sshdConfig = `# lens dev konteyner (lens-docs/38-devcontainer.md)
Port 22
HostKey ` + HostKeysDir + `/ssh_host_ed25519_key
AuthorizedKeysFile ` + AuthorizedKeysPath + `
PermitRootLogin prohibit-password
PubkeyAuthentication yes
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitEmptyPasswords no
PermitUserEnvironment no
PermitUserRC no
X11Forwarding no
AllowAgentForwarding no
AllowTcpForwarding local
PermitOpen 127.0.0.1:* localhost:* [::1]:*
PermitListen none
AllowStreamLocalForwarding no
GatewayPorts no
PermitTunnel no
ClientAliveInterval 60
ClientAliveCountMax 3
`

// entrypoint — host kaliti volume da bir marta yaratiladi; sshd oldingi planda (PID 1 — init: true dagi tini). IDE
// bo'lsa — to'plamdagi ishga tushirish skripti (IDEMountDir/start: code-server, parolsiz — port faqat Tailscale IP da,
// owner qarori 2026-11-22) fonda, yiqilsa qayta ko'tariladi (sozlama va kengaytmalar /root volume ida qoladi). Skript
// to'plamda — code-server bayroqlari ham konteyner qayta yaratilmasdan yangilanadi.
func entrypoint(ide bool) string {
	var b strings.Builder
	b.WriteString(`#!/bin/sh
# lens dev konteyner (lens-docs/38-devcontainer.md): sshd host kaliti volume da, sshd oldingi planda.
set -eu
k=` + HostKeysDir + `/ssh_host_ed25519_key
if [ ! -s "$k" ]; then
	ssh-keygen -q -t ed25519 -N '' -f "$k"
fi
mkdir -p /run/sshd
`)
	if ide {
		fmt.Fprintf(&b, `(while :; do
	%s/start || true
	sleep 5
done) &
`, IDEMountDir)
	}
	b.WriteString("exec /usr/sbin/sshd -D -e\n")
	return b.String()
}

// profile — login shell lar uchun (qiymatlarda apostrof yo'q — Validate).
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
