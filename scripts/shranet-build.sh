#!/bin/bash
# slens image larini shranet ning ózi yiǵadi va işga tuşiradi: AI (claude) yiǵgan image ga işonilmaydi.
#
# Nega: agent ~/.ssh kalitlari bilan prod serverlarga root kiradi. Image ni AI yiǵsa, agent kodiga qóşilgan har narsa
# prod da işlaydi. Bu skript:
#   1. repolarni (~/projects/shranet-lens) toza papkaga klon qiladi va ANIQ commit ni oladi (commit qilinmagan
#      ózgarişlar, repo .git/config dagi hook/fsmonitor işlatilmaydi);
#   2. oxirgi yiǵilgan commit dan beri nima ózgarganini kórsatadi (log, stat, xohlasangiz tóliq diff) — tasdiqsiz
#      davom etmaydi;
#   3. image larni shranet docker ida yiǵadi (registry yóq: local/slens/...);
#   4. compose.yaml va .env ni AI tega olmaydigan ~/.config/slens/deploy ga qóyadi va stekni óşa yerdan işga tuşiradi.
#
# Órnatiş (bir marta, skriptni óqib çiqqandan keyin; proyektlar papkasidan işga tuşmaydi — u yer AI niki):
#   install -D -m 755 ~/projects/shranet-lens/lens-backend/scripts/shranet-build.sh ~/.local/bin/slens-build
# Işlatiş:
#   slens-build                  # lens-backend va lens-web ning main branchi
#   slens-build <backend-ref> <web-ref>
#   slens-build --build-only     # yiǵadi, .env va stekka tegmaydi
# Skript yangilansa — yangi versiyani ham óqib, qayta órnating (diff: diff ~/.local/bin/slens-build <repo dagi>).
set -euo pipefail

SRC=${SLENS_SRC:-$HOME/projects/shranet-lens}
DEPLOY=${SLENS_DEPLOY:-$HOME/.config/slens/deploy}
IMAGE_PREFIX=local/slens
# Eski image lar: joriy va oldingi (qaytiş uçun) qoladi.
KEEP_TAGS=2

die() { echo "XATO: $*" >&2; exit 1; }

self=$(readlink -f "$0")
case "$self" in
"$(readlink -f "$SRC")"/* | /srv/data/claude/*)
	die "skript AI papkasidan işga tuşirilmaydi ($self). Óqib çiqing va órnating: install -D -m 755 $self ~/.local/bin/slens-build" ;;
esac

build_only=0
refs=()
for a in "$@"; do
	case "$a" in
	--build-only) build_only=1 ;;
	-*) die "nomaʼlum bayroq: $a" ;;
	*) refs+=("$a") ;;
	esac
done
backend_ref=${refs[0]:-main}
web_ref=${refs[1]:-main}

# AI repolari ustida git: hook, fsmonitor óçiq; egasi boşqa (bindfs) — safe.directory.
g() { git -c safe.directory='*' -c core.fsmonitor=false -c core.hooksPath=/dev/null "$@"; }

ask() {
	local ans
	read -r -p "$1 [y/N] " ans </dev/tty
	[ "$ans" = y ] || [ "$ans" = Y ]
}

env_get() {
	if [ -f "$DEPLOY/.env" ]; then sed -n "s/^$1=//p" "$DEPLOY/.env" | tail -n 1; fi
}

env_set() {
	if grep -q "^$1=" "$DEPLOY/.env"; then
		sed -i "s|^$1=.*|$1=$2|" "$DEPLOY/.env"
	else
		printf '%s=%s\n' "$1" "$2" >>"$DEPLOY/.env"
	fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# checkout REPO REF DIR — toza klon, aniq commit; çiqiş: tóliq sha.
checkout() {
	local repo=$SRC/$1 sha
	[ -d "$repo/.git" ] || die "$repo — git repo emas"
	sha=$(g -C "$repo" rev-parse --verify --quiet "$2^{commit}") || die "$1: $2 topilmadi"
	g clone -q --no-hardlinks --no-checkout "$repo" "$3"
	g -C "$3" checkout -q --detach "$sha"
	echo "$sha"
}

# review NAME DIR OLD NEW — oxirgi yiǵilgan commit dan beri ózgarişlar, tasdiq.
review() {
	local name=$1 dir=$2 old=$3 new=$4
	echo
	echo "=== $name: ${old:-(birinçi marta)} → ${new:0:12}"
	if [ -n "$old" ] && g -C "$dir" cat-file -e "$old^{commit}" 2>/dev/null; then
		if [ "$(g -C "$dir" rev-parse "$old^{commit}")" = "$new" ]; then
			echo "ózgariş yóq"
			return 0
		fi
		g -C "$dir" --no-pager log --oneline "$old..$new"
		g -C "$dir" --no-pager diff --stat "$old..$new"
		if ask "$name: tóliq diff kórilsinmi?"; then
			g -C "$dir" diff "$old..$new" | ${PAGER:-less -R}
		fi
	else
		echo "Oldingi yiǵilgan commit topilmadi — oxirgi 20 commit (birinçi marta butun kodni kóring: $dir):"
		g -C "$dir" --no-pager log --oneline -20 "$new"
	fi
	ask "$name ${new:0:12} yiǵilsinmi?" || die "bekor qilindi"
}

backend_sha=$(checkout lens-backend "$backend_ref" "$tmp/backend")
web_sha=$(checkout lens-web "$web_ref" "$tmp/web")
tag=${backend_sha:0:12}
wtag=${web_sha:0:12}

review lens-backend "$tmp/backend" "$(env_get SLENS_TAG)" "$backend_sha"
review lens-web "$tmp/web" "$(env_get SLENS_WEB_TAG)" "$web_sha"

echo
echo "=== yiǵiş (shranet docker): $IMAGE_PREFIX/{backend,agent}:$tag, $IMAGE_PREFIX/web:$wtag"
docker build -q --target backend -t "$IMAGE_PREFIX/backend:$tag" "$tmp/backend"
docker build -q --target agent -t "$IMAGE_PREFIX/agent:$tag" "$tmp/backend"
docker build -q -t "$IMAGE_PREFIX/web:$wtag" "$tmp/web"

if [ "$build_only" = 1 ]; then
	echo "Yiǵildi (--build-only): SLENS_TAG=$tag SLENS_WEB_TAG=$wtag"
	exit 0
fi

# Deploy papkasi: birinçi marta eski .env (proyekt papkasidagi) kóçiriladi — uning qiymatlarini tekşiring.
install -d -m 700 "$DEPLOY"
if [ ! -f "$DEPLOY/.env" ]; then
	old_env=$SRC/lens-backend/.env
	[ -f "$old_env" ] || die "$DEPLOY/.env yóq va $old_env ham yóq — env.example dan yarating"
	echo
	echo "Birinçi marta: $old_env → $DEPLOY/.env (qiymatlarini tekşiring, kalitlar):"
	sed -n 's/=.*//p' "$old_env" | tr '\n' ' '
	echo
	ask ".env kóçirilsinmi?" || die "bekor qilindi"
	install -m 600 "$old_env" "$DEPLOY/.env"
fi
if [ -f "$DEPLOY/compose.yaml" ] && ! cmp -s "$DEPLOY/compose.yaml" "$tmp/backend/compose.yaml"; then
	echo
	echo "=== compose.yaml ózgaradi:"
	diff -u "$DEPLOY/compose.yaml" "$tmp/backend/compose.yaml" || true
fi
install -m 600 "$tmp/backend/compose.yaml" "$DEPLOY/compose.yaml"
env_set SLENS_REGISTRY local
env_set SLENS_TAG "$tag"
env_set SLENS_WEB_TAG "$wtag"

echo
echo "=== işga tuşiriş ($DEPLOY)"
docker compose -f "$DEPLOY/compose.yaml" --project-directory "$DEPLOY" up -d

# Eski image lar: har birida joriy va oldingisi qoladi.
for img in backend agent web; do
	docker image ls "$IMAGE_PREFIX/$img" --format '{{.CreatedAt}}\t{{.Tag}}' | sort -r | tail -n +$((KEEP_TAGS + 1)) | cut -f2 |
		while read -r t; do docker image rm -f "$IMAGE_PREFIX/$img:$t" >/dev/null || true; done
done

echo
echo "Tayyor: SLENS_TAG=$tag SLENS_WEB_TAG=$wtag. Stek endi $DEPLOY dan işlaydi; $SRC/lens-backend/.env endi işlatilmaydi."
