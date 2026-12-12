package analyst

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Nusxa çegaralari: katta fayl (rasm, arxiv, build) tahlilga kerak emas; jami — PC diski va sinxron vaqti.
const (
	MaxFileSize  = 2 << 20
	MaxTotalSize = 1 << 30
	maxListed    = 50
)

// suspiciousName — yashirilmagan, lekin sirga öxşaydigan fayl nomlari (tekşiruvda ogohlantiriş).
var suspiciousName = regexp.MustCompile(`(?i)(secret|credential|passw|token|private|apikey|api_key|\.env|\.pem$|\.key$|dump|backup)`)

// Stats — nusxa natijasi.
type Stats struct {
	Files      int      `json:"files"`
	Bytes      int64    `json:"bytes"`
	Ignored    int      `json:"ignored"`
	Skipped    int      `json:"skipped"`
	Suspicious []string `json:"suspicious"`
	TooBig     []string `json:"too_big"`
}

// Scan — nusxaga nima kiradi (yozmasdan): ask_ignore_check uçun.
func Scan(src string, m *Matcher) (Stats, error) {
	return walk(src, m, nil)
}

// Sync — src (proyekt papkasi) dan dst ga faqat kiradigan fayllar: özgarganlari köçiriladi, yöqolganlari öçiriladi.
// Symlink lar olinmaydi; fayllar os.Root orqali öqiladi — papkadan taşqariga (masalan agentdagi ~/.ssh ga) çiqib
// bölmaydi, orada symlink ga almaştirilsa ham. Röyxat (.slensignore) — tasodifiy oçilişdan himoya: papka içidagi
// fayllarni claude (AI) baribir öqiy oladi, şuning uçun asosiy çegara — papkadan taşqari.
func Sync(src, dst string, m *Matcher) (Stats, error) {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return Stats{}, err
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = root.Close() }()
	keep := map[string]bool{}
	st, err := walk(src, m, func(rel string, info fs.FileInfo) error {
		keep[rel] = true
		return copyFile(root, rel, filepath.Join(dst, filepath.FromSlash(rel)), info)
	})
	if err != nil {
		return st, err
	}
	return st, prune(dst, keep)
}

// walk — kiradigan oddiy fayllar (rel, "/" bilan); visit nil bölsa — faqat sanaydi.
func walk(src string, m *Matcher, visit func(rel string, info fs.FileInfo) error) (Stats, error) {
	st := Stats{Suspicious: []string{}, TooBig: []string{}}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == src {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, src+string(filepath.Separator)))
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			st.Skipped++
			return nil
		}
		if m.Ignored(rel, d.IsDir()) {
			st.Ignored++
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > MaxFileSize {
			st.Skipped++
			if len(st.TooBig) < maxListed {
				st.TooBig = append(st.TooBig, rel)
			}
			return nil
		}
		st.Files++
		st.Bytes += info.Size()
		if st.Bytes > MaxTotalSize {
			return fmt.Errorf("nusxa %d MiB dan katta — keraksiz papkalarni %s ga qöşing", MaxTotalSize>>20, IgnoreFile)
		}
		if suspiciousName.MatchString(path.Base(rel)) && len(st.Suspicious) < maxListed {
			st.Suspicious = append(st.Suspicious, rel)
		}
		if visit != nil {
			return visit(rel, info)
		}
		return nil
	})
	return st, err
}

// copyFile — hajmi yoki vaqti özgargan bölsa köçiradi (root içidan, symlink siz).
func copyFile(root *os.Root, rel, dst string, info fs.FileInfo) error {
	if old, err := os.Lstat(dst); err == nil && old.Mode().IsRegular() && old.Size() == info.Size() && old.ModTime().Equal(info.ModTime()) {
		return nil
	}
	// Oxirgi qism orada symlink ga almaştirilsa — Lstat va oçilgan fayl boşqa-boşqa (SameFile emas) — rad.
	name := filepath.FromSlash(rel)
	li, err := root.Lstat(name)
	if err != nil {
		return err
	}
	in, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if fi, err := in.Stat(); err != nil || !li.Mode().IsRegular() || !os.SameFile(li, fi) {
		return fmt.Errorf("%s: oddiy fayl emas yoki orada özgardi", rel)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".slens-tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(in, MaxFileSize+1)); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, info.ModTime(), info.ModTime()); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// prune — dst dagi endi kirmaydigan fayllar va böş papkalar öçiriladi.
func prune(dst string, keep map[string]bool) error {
	var dirs []string
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dst {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, dst+string(filepath.Separator)))
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if !keep[rel] {
			return os.Remove(p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(dirs[i]); err != nil && !errors.Is(err, syscall.ENOTEMPTY) && !errors.Is(err, syscall.EEXIST) {
			return err
		}
	}
	return nil
}
