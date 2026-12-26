# Commit va push (slens panel «Git diff»). Bir martalik konteyner, dev docker da (fayllar egasi claude).
# Repo sozlamasi AI niki: hook lar öçiq; filtrlar işlasa ham — commit konteyneri tarmoqsiz va kalitsiz. Push da kalit
# va tarmoq bor, şuning uçun repo sozlamasi umuman öqilmaydi: toza vaqtinçalik repo, obyektlar alternates orqali.
# Kiriş: sh -c <şu matn> gitwrite <proyekt papkasi> <amal> <argumentlar...>
set -eu
umask 007
root=$1
op=$2
shift 2
CHANGED=3
MERGING=4
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GIT_CONFIG_NOSYSTEM=1 GIT_LITERAL_PATHSPECS=1 GIT_TERMINAL_PROMPT=0 GIT_NO_LAZY_FETCH=1

g() {
	git --git-dir=.git --work-tree=. -c safe.directory='*' -c core.hooksPath=/dev/null -c core.fsmonitor=false \
		-c commit.gpgSign=false -c gc.auto=0 "$@"
}

case $op in
commit)
	# <repo> <kutilgan HEAD yoki ''> <xabar> <bor fayllar röyxati hajmi>; stdin: bor fayllar, keyin yöqlari (NUL bilan)
	cd "$root/$1"
	[ "$(g rev-parse -q --verify 'HEAD^{commit}' || true)" = "$2" ] || exit $CHANGED
	for f in MERGE_HEAD CHERRY_PICK_HEAD REVERT_HEAD rebase-merge rebase-apply; do
		[ ! -e "$(g rev-parse --git-path "$f")" ] || exit $MERGING
	done
	cat >"$tmp/all"
	head -c "$4" "$tmp/all" >"$tmp/present"
	# Yangi fayllar indeksda bölmasa commit --only ularni topmaydi.
	[ ! -s "$tmp/present" ] || g add --pathspec-from-file="$tmp/present" --pathspec-file-nul >&2
	g commit -q --only -m "$3" --pathspec-from-file="$tmp/all" --pathspec-file-nul >&2
	g rev-parse HEAD
	;;
push)
	# <obyektlar papkasi> <URL> <sha> <branch>
	export GIT_CONFIG_GLOBAL=/dev/null
	printf '%s\n' "$KNOWN_HOSTS" >"$tmp/known_hosts"
	export GIT_SSH_COMMAND="ssh -F /dev/null -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=yes -o UserKnownHostsFile=$tmp/known_hosts"
	git init -q --bare "$tmp/repo"
	printf '%s\n' "$1" >"$tmp/repo/objects/info/alternates"
	git --git-dir="$tmp/repo" push --porcelain "$2" "$3:refs/heads/$4" 2>&1
	;;
pushed)
	# <repo> <sha> <branch>: push dan keyin lokal origin/<branch>
	cd "$root/$1"
	g update-ref "refs/remotes/origin/$3" "$2"
	;;
*) exit 2 ;;
esac
