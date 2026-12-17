// Package files — proyekt fayllari (admin yuklaydi, aʼzolar va ularning AI si öqiydi). Har proyekt — öz papkasi
// (<root>/<proyekt>), hamma amal os.Root içida: "../", absolyut yöl va symlink proyekt papkasidan çiqib bölmaydi.
// Fayllar gitga tuşmaydi va heç qaçon bajarilmaydi.
package files

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxChunk — bitta yuklaş bölagi (PVDS sörov çegarasi 100 MB dan kiçik).
	MaxChunk = 16 << 20
	// MaxWrite — AI yozadigan fayl (file_save, bitta sörovda).
	MaxWrite = 10 << 20
	maxName  = 200
	maxDepth = 10
	partPre  = ".part-"
	partTTL  = 24 * time.Hour
)

var projectPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Error — userga körsatiladigan xato (Status — HTTP).
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func bad(msg string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: msg}
}

var (
	errNotFound = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Fayl yoki papka topilmadi."}
	errExists   = &Error{Status: http.StatusConflict, Code: "exists", Message: "Bu nomda fayl yoki papka bor."}
)

// Entry — papkadagi bitta element.
type Entry struct {
	Name  string    `json:"name"`
	Dir   bool      `json:"dir"`
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime"`
}

// Usage — proyekt band qilgan joy.
type Usage struct {
	Bytes      int64 `json:"bytes"`
	Files      int   `json:"files"`
	MaxFile    int64 `json:"max_file"`
	MaxProject int64 `json:"max_project"`
}

// Store — fayllar ildizi.
type Store struct {
	root       *os.Root
	maxFile    int64
	maxProject int64
	// mu — yuklaş va özgartiriş ketma-ket (bitta admin; kvota hisobi poygasiz).
	mu sync.Mutex
}

// Open — ildiz papka (bor bölişi kerak).
func Open(dir string, maxFile, maxProject int64) (*Store, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Store{root: r, maxFile: maxFile, maxProject: maxProject}, nil
}

// Close — ildizni yopadi.
func (s *Store) Close() error { return s.root.Close() }

// project — proyekt papkasi (create — yöq bölsa yaratiladi; aks holda yöqligi — böş proyekt).
func (s *Store) project(name string, create bool) (*os.Root, error) {
	if !projectPattern.MatchString(name) {
		return nil, bad("Proyekt nomi yaroqsiz.")
	}
	if create {
		if err := s.root.Mkdir(name, 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	r, err := s.root.OpenRoot(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNotFound
	}
	return r, err
}

// CleanPath — "a/b/c" (böş yoki "/" — proyekt ildizi "."). Har qism: nuqta bilan boşlanmaydi, boşqaruv, bidi va
// körinmas belgilar, "\" yöq, 200 baytgaça; çuqurlik 10 gaça.
func CleanPath(p string) (string, error) {
	p = strings.Trim(p, "/")
	if p == "" {
		return ".", nil
	}
	parts := strings.Split(p, "/")
	if len(parts) > maxDepth {
		return "", bad("Papkalar juda çuqur.")
	}
	for _, s := range parts {
		if err := checkName(s); err != nil {
			return "", err
		}
	}
	return strings.Join(parts, "/"), nil
}

func checkName(s string) error {
	switch {
	case s == "":
		return bad("Yöl yaroqsiz (böş qism).")
	case len(s) > maxName:
		return bad("Nom juda uzun.")
	case !utf8.ValidString(s):
		return bad("Nom UTF-8 emas.")
	case strings.HasPrefix(s, "."):
		return bad("Nom nuqta bilan boşlanmasin.")
	case strings.TrimSpace(s) != s:
		return bad("Nom böşliq bilan boşlanmasin va tugamasin.")
	case strings.ContainsFunc(s, badRune):
		return bad("Nomda ruxsat etilmagan belgi bor.")
	}
	return nil
}

func badRune(r rune) bool {
	return r == '\\' || r == '/' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError
}

func notFound(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errNotFound
	}
	return err
}

// List — papka içidagi papkalar va fayllar (yaşirin va symlink lar körsatilmaydi).
func (s *Store) List(project, dir string) ([]Entry, error) {
	dir, err := CleanPath(dir)
	if err != nil {
		return nil, err
	}
	r, err := s.project(project, false)
	if errors.Is(err, errNotFound) && dir == "." {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	f, err := r.Open(dir)
	if err != nil {
		return nil, notFound(err)
	}
	defer f.Close()
	des, err := f.ReadDir(-1)
	if err != nil {
		return nil, notFound(err)
	}
	out := []Entry{}
	for _, d := range des {
		if strings.HasPrefix(d.Name(), ".") || !(d.Type().IsRegular() || d.IsDir()) {
			continue
		}
		info, err := d.Info()
		if err != nil {
			continue
		}
		e := Entry{Name: d.Name(), Dir: d.IsDir(), MTime: info.ModTime().UTC()}
		if !e.Dir {
			e.Size = info.Size()
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// OpenFile — öqiş uçun oddiy fayl (papka va symlink emas).
func (s *Store) OpenFile(project, p string) (*os.File, Entry, error) {
	p, err := CleanPath(p)
	if err != nil || p == "." {
		return nil, Entry{}, cmpErr(err, errNotFound)
	}
	r, err := s.project(project, false)
	if err != nil {
		return nil, Entry{}, err
	}
	defer r.Close()
	info, err := r.Lstat(p)
	if err != nil {
		return nil, Entry{}, notFound(err)
	}
	if !info.Mode().IsRegular() {
		return nil, Entry{}, errNotFound
	}
	f, err := r.Open(p)
	if err != nil {
		return nil, Entry{}, notFound(err)
	}
	return f, Entry{Name: path.Base(p), Size: info.Size(), MTime: info.ModTime().UTC()}, nil
}

func cmpErr(err error, def *Error) error {
	if err != nil {
		return err
	}
	return def
}

// Usage — proyektdagi fayllar hajmi (tugallanmagan yuklaşlar ham hisoblanadi).
func (s *Store) Usage(project string) (Usage, error) {
	u := Usage{MaxFile: s.maxFile, MaxProject: s.maxProject}
	r, err := s.project(project, false)
	if errors.Is(err, errNotFound) {
		return u, nil
	}
	if err != nil {
		return u, err
	}
	defer r.Close()
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		u.Bytes += info.Size()
		if !strings.HasPrefix(d.Name(), ".") {
			u.Files++
		}
		return nil
	})
	return u, err
}

// Mkdir — yangi papka (ota papkalar ham).
func (s *Store) Mkdir(project, p string) error {
	p, err := CleanPath(p)
	if err != nil || p == "." {
		return cmpErr(err, bad("Papka nomi kerak."))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.project(project, true)
	if err != nil {
		return err
	}
	defer r.Close()
	if _, err := r.Lstat(p); err == nil {
		return errExists
	}
	return r.MkdirAll(p, 0o750)
}

// Rename — nomini özgartiriş yoki boşqa papkaga köçiriş (proyekt içida; mavjud nom ustidan yozilmaydi).
func (s *Store) Rename(project, from, to string) error {
	from, err := CleanPath(from)
	if err != nil || from == "." {
		return cmpErr(err, errNotFound)
	}
	if to, err = CleanPath(to); err != nil || to == "." {
		return cmpErr(err, bad("Yangi nom kerak."))
	}
	if to == from || strings.HasPrefix(to, from+"/") {
		return bad("Papkani özining içiga köçirib bölmaydi.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.project(project, false)
	if err != nil {
		return err
	}
	defer r.Close()
	if _, err := r.Lstat(from); err != nil {
		return notFound(err)
	}
	if _, err := r.Lstat(to); err == nil {
		return errExists
	}
	if dir := path.Dir(to); dir != "." {
		if info, err := r.Stat(dir); err != nil || !info.IsDir() {
			return &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Yangi joydagi papka topilmadi."}
		}
	}
	return r.Rename(from, to)
}

// Delete — fayl yoki papka (içidagisi bilan).
func (s *Store) Delete(project, p string) error {
	p, err := CleanPath(p)
	if err != nil || p == "." {
		return cmpErr(err, bad("Proyekt papkasining özini öçirib bölmaydi."))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.project(project, false)
	if err != nil {
		return err
	}
	defer r.Close()
	if _, err := r.Lstat(p); err != nil {
		return notFound(err)
	}
	return r.RemoveAll(p)
}

// UploadResult — bölak qabul qilindi; Done bölsa fayl saqlandi (Path — band nom bölsa "(1)" qöşilgan).
type UploadResult struct {
	Done     bool   `json:"done"`
	Received int64  `json:"received"`
	Path     string `json:"path,omitempty"`
}

// Upload — bölaklab yuklaş: offset 0 — yangi yuklaş; keyingi bölak offset = qabul qilingan hajm. Oxirgi bölakdan
// keyin fayl turi tekşiriladi va nomi band bölsa "nom (1).ext" bilan saqlanadi.
func (s *Store) Upload(project, p string, offset, total int64, body io.Reader) (UploadResult, error) {
	p, err := CleanPath(p)
	if err != nil || p == "." {
		return UploadResult{}, cmpErr(err, bad("Fayl nomi kerak."))
	}
	switch {
	case total <= 0:
		return UploadResult{}, bad("Böş fayl yuklanmaydi.")
	case total > s.maxFile:
		return UploadResult{}, &Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large",
			Message: fmt.Sprintf("Fayl %s dan katta.", humanSize(s.maxFile))}
	case offset < 0 || offset >= total:
		return UploadResult{}, bad("offset yaroqsiz.")
	}
	if err := checkExt(path.Base(p)); err != nil {
		return UploadResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.project(project, true)
	if err != nil {
		return UploadResult{}, err
	}
	defer r.Close()
	dir := path.Dir(p)
	if info, err := r.Stat(dir); err != nil || !info.IsDir() {
		return UploadResult{}, &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Papka topilmadi."}
	}
	part := path.Join(dir, partName(p, total))
	var f *os.File
	if offset == 0 {
		s.cleanParts(r)
		u, err := s.usageOf(r)
		if err != nil {
			return UploadResult{}, err
		}
		if u+total > s.maxProject {
			return UploadResult{}, &Error{Status: http.StatusRequestEntityTooLarge, Code: "quota",
				Message: fmt.Sprintf("Proyekt joyi tugadi: %s dan %s band.", humanSize(s.maxProject), humanSize(u))}
		}
		f, err = r.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
		if err != nil {
			return UploadResult{}, err
		}
	} else {
		info, err := r.Lstat(part)
		if err != nil || !info.Mode().IsRegular() {
			return UploadResult{}, &Error{Status: http.StatusConflict, Code: "upload_lost", Message: "Yuklaş topilmadi — boşidan boşlang."}
		}
		if info.Size() != offset {
			return UploadResult{Received: info.Size()}, &Error{Status: http.StatusConflict, Code: "offset",
				Message: fmt.Sprintf("Kutilgan offset %d.", info.Size())}
		}
		if f, err = r.OpenFile(part, os.O_WRONLY|os.O_APPEND, 0); err != nil {
			return UploadResult{}, err
		}
	}
	n, err := io.Copy(f, io.LimitReader(body, min(total-offset, MaxChunk)+1))
	cerr := f.Close()
	if err = errors.Join(err, cerr); err != nil {
		_ = r.Remove(part)
		return UploadResult{}, err
	}
	got := offset + n
	switch {
	case n > MaxChunk || got > total:
		_ = r.Remove(part)
		return UploadResult{}, bad("Bölak katta yoki fayl hajmidan oşib ketdi.")
	case got < total:
		return UploadResult{Received: got}, nil
	}
	final, err := s.commit(r, part, p)
	if err != nil {
		_ = r.Remove(part)
		return UploadResult{}, err
	}
	return UploadResult{Done: true, Received: got, Path: final}, nil
}

// Write — AI tayyorlagan fayl (bitta sörovda, MaxWrite gaça; nom band bölsa "(1)").
func (s *Store) Write(project, p string, data []byte) (string, error) {
	p, err := CleanPath(p)
	if err != nil || p == "." {
		return "", cmpErr(err, bad("Fayl nomi kerak."))
	}
	switch {
	case len(data) == 0:
		return "", bad("Böş fayl saqlanmaydi.")
	case len(data) > MaxWrite:
		return "", bad(fmt.Sprintf("Fayl %s dan katta.", humanSize(MaxWrite)))
	}
	if err := checkExt(path.Base(p)); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.project(project, true)
	if err != nil {
		return "", err
	}
	defer r.Close()
	dir := path.Dir(p)
	if err := r.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	u, err := s.usageOf(r)
	if err != nil {
		return "", err
	}
	if u+int64(len(data)) > s.maxProject {
		return "", &Error{Status: http.StatusRequestEntityTooLarge, Code: "quota", Message: "Proyekt joyi tugadi."}
	}
	part := path.Join(dir, partName(p, int64(len(data))))
	if err := r.WriteFile(part, data, 0o640); err != nil {
		return "", err
	}
	final, err := s.commit(r, part, p)
	if err != nil {
		_ = r.Remove(part)
	}
	return final, err
}

// commit — turini tekşirib, band bölmagan nom bilan joyiga qöyadi.
func (s *Store) commit(r *os.Root, part, p string) (string, error) {
	f, err := r.Open(part)
	if err != nil {
		return "", err
	}
	err = checkContent(f, path.Base(p))
	_ = f.Close()
	if err != nil {
		return "", err
	}
	final, err := freeName(r, p)
	if err != nil {
		return "", err
	}
	return final, r.Rename(part, final)
}

// freeName — "nom.ext", band bölsa "nom (1).ext", "nom (2).ext"...
func freeName(r *os.Root, p string) (string, error) {
	dir, base := path.Split(p)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := range 1000 {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		if _, err := r.Lstat(dir + name); errors.Is(err, fs.ErrNotExist) {
			return dir + name, nil
		}
	}
	return "", errExists
}

func partName(p string, total int64) string {
	h := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d", p, total))
	return partPre + hex.EncodeToString(h[:8])
}

// cleanParts — bir kundan eski tugallanmagan yuklaşlar.
func (s *Store) cleanParts(r *os.Root) {
	_ = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.HasPrefix(d.Name(), partPre) {
			return nil
		}
		if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > partTTL {
			_ = r.Remove(p)
		}
		return nil
	})
}

func (s *Store) usageOf(r *os.Root) (int64, error) {
	var n int64
	err := fs.WalkDir(r.FS(), ".", func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			n += info.Size()
		}
		return err
	})
	return n, err
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", n>>10)
}
