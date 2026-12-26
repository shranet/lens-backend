# Git özgarişlarini öqiş (slens panel «Diff»). Bir martalik konteynerda işlaydi: tarmoqsiz, faqat şu proyekt papkasi
# ulangan (öqiş uçun) — repo sozlamasi (.git/config, .gitattributes) boşqa proyektga yoki serverga yeta olmaydi.
# Kiriş: sh -c <şu matn> gitview <proyekt papkasi> <amal> <argumentlar...>
# Çiqiş: bölimlar — "<nom> <çiqiş kodi> <hajm> <qirqilgan: 0|1>\n" va hajm bayt mazmun.
set -u
root=$1
op=$2
shift 2
MAX_LIST=2097152
MAX_LOG=262144
MAX_BLOB=524288
MAX_COMMITS=30
EMPTY_TREE=4b825dc642cb6eb9a060e54bf8d69288fbee4904
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
export GIT_NO_LAZY_FETCH=1 GIT_ALLOW_PROTOCOL=none GIT_OPTIONAL_LOCKS=0 GIT_LITERAL_PATHSPECS=1 GIT_TERMINAL_PROMPT=0
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_ATTR_NOSYSTEM=1

g() {
	# checkStat, trustctime: papka boşqa fayl tizimi orqali körinadi — inode va ctime farqi uçun hamma fayl qayta öqilmasin.
	git --git-dir=.git --work-tree=. -c safe.directory='*' -c core.fsmonitor=false -c core.hooksPath=/dev/null \
		-c core.checkStat=minimal -c core.trustctime=false -c core.quotePath=false "$@"
}

# section <nom> <çegara> <buyruq...>
section() {
	s_name=$1
	s_max=$2
	shift 2
	{
		"$@" 2>/dev/null
		echo $? >"$tmp/rc"
	} | head -c $((s_max + 1)) >"$tmp/out"
	s_rc=$(cat "$tmp/rc" 2>/dev/null || echo 1)
	s_size=$(($(wc -c <"$tmp/out")))
	s_cut=0
	if [ "$s_size" -gt "$s_max" ]; then
		s_cut=1
		s_size=$s_max
		s_rc=0
	fi
	printf '%s %s %s %s\n' "$s_name" "$s_rc" "$s_size" "$s_cut"
	head -c "$s_size" "$tmp/out"
	rm -f "$tmp/rc" "$tmp/out"
}

diff_list() { g diff --raw --numstat -z --no-abbrev -M --no-ext-diff --no-textconv --no-color --no-relative --ignore-submodules=all "$@" --; }
untracked() { g ls-files -z --others --exclude-standard; }

# work_base — HEAD yoki (hali commit yöq) böş daraxt.
work_base() {
	if g rev-parse -q --verify 'HEAD^{commit}' >/dev/null 2>&1; then echo HEAD; else echo $EMPTY_TREE; fi
}
commit_base() {
	g rev-parse -q --verify "$1^1^{commit}" 2>/dev/null || echo $EMPTY_TREE
}

# worktree_file — işçi nusxadagi fayl: symlink (yöldagi papka ham) boyiça yurilmaydi, uning özi matn böladi.
worktree_file() {
	w_rest=$1
	w_path=.
	while [ "${w_rest#*/}" != "$w_rest" ]; do
		w_path=$w_path/${w_rest%%/*}
		w_rest=${w_rest#*/}
		if [ -L "$w_path" ] || [ ! -d "$w_path" ]; then return 1; fi
	done
	w_path=$w_path/$w_rest
	if [ -L "$w_path" ]; then
		readlink "$w_path" | tr -d '\n'
	elif [ -f "$w_path" ]; then
		cat "$w_path"
	else
		return 1
	fi
}

case $op in
changes)
	for repo in "$@"; do
		cd "$root/$repo" || exit 1
		section repo 1000 printf %s "$repo"
		section check 1000 g rev-parse --git-dir
		section head 1000 g rev-parse -q --verify 'HEAD^{commit}'
		section branch 1000 g symbolic-ref -q --short HEAD
		section remote 1000 g config --get remote.origin.url
		section objects 4096 g rev-parse --path-format=absolute --git-path objects
		section unpushed 1000 g rev-list --count HEAD --not --remotes=origin
		section diff $MAX_LIST diff_list "$(work_base)"
		section untracked $MAX_LIST untracked
		section log $MAX_LOG g log -z -n $MAX_COMMITS --no-show-signature --no-color --format='%H%x1f%an%x1f%ct%x1f%s'
	done
	;;
commit)
	cd "$root/$1" || exit 1
	section check 1000 g rev-parse -q --verify "$2^{commit}"
	section diff $MAX_LIST diff_list "$(commit_base "$2")" "$2"
	;;
file)
	# <repo> <commit yoki ''> <yöl> <eski yöl>
	cd "$root/$1" || exit 1
	if [ -n "$2" ]; then
		base=$(commit_base "$2")
		section diff $MAX_LIST diff_list "$base" "$2"
		section old $MAX_BLOB g cat-file blob "$base:$4"
		section new $MAX_BLOB g cat-file blob "$2:$3"
	else
		base=$(work_base)
		section diff $MAX_LIST diff_list "$base"
		section untracked $MAX_LIST untracked
		section old $MAX_BLOB g cat-file blob "$base:$4"
		section new $MAX_BLOB worktree_file "$3"
	fi
	;;
*) exit 2 ;;
esac
