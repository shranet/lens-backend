package files

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStore(t *testing.T, maxFile, maxProject int64) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir, maxFile, maxProject)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

func code(err error) string {
	var fe *Error
	if errors.As(err, &fe) {
		return fe.Code
	}
	if err != nil {
		return "other: " + err.Error()
	}
	return ""
}

func upload(t *testing.T, s *Store, project, p string, data []byte) (UploadResult, error) {
	t.Helper()
	return s.Upload(project, p, 0, int64(len(data)), bytes.NewReader(data))
}

func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{"": ".", "/": ".", "a/b": "a/b", "/docs/tz.pdf/": "docs/tz.pdf", "Hujjat (1).docx": "Hujjat (1).docx"} {
		if got, err := CleanPath(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"..", "a/../b", "./a", ".git", "a//b", "a\\b", "a\x00b", "a\nb", "x‮exe", " a", strings.Repeat("a", 201),
		strings.Repeat("a/", 11) + "b", "\xff"} {
		if _, err := CleanPath(in); code(err) != "bad_request" {
			t.Errorf("%q qabul qilindi", in)
		}
	}
}

func TestProjectIsolation(t *testing.T) {
	s, dir := newStore(t, 1<<20, 10<<20)
	if _, err := upload(t, s, "shop", "a.txt", []byte("shop")); err != nil {
		t.Fatal(err)
	}
	if _, err := upload(t, s, "blog", "sir.txt", []byte("blog siri")); err != nil {
		t.Fatal(err)
	}
	// Proyekt nomi va yöl orqali boşqa proyektga çiqib bölmaydi.
	for _, p := range []string{"../blog/sir.txt", "/../blog/sir.txt", "..%2fblog/sir.txt"} {
		if _, _, err := s.OpenFile("shop", p); err == nil {
			t.Errorf("%q: boşqa proyekt fayli oçildi", p)
		}
	}
	for _, pr := range []string{"../blog", "shop/../blog", "", ".", "Shop", "a b"} {
		if _, err := s.List(pr, ""); code(err) != "bad_request" {
			t.Errorf("proyekt %q: %v", pr, err)
		}
	}
	// Symlink (masalan, qölda qöyilgan) — körsatilmaydi va oçilmaydi, os.Root taşqariga çiqarmaydi.
	if err := os.Symlink(filepath.Join(dir, "blog", "sir.txt"), filepath.Join(dir, "shop", "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "blog"), filepath.Join(dir, "shop", "linkdir")); err != nil {
		t.Fatal(err)
	}
	es, err := s.List("shop", "")
	if err != nil || len(es) != 1 || es[0].Name != "a.txt" {
		t.Fatalf("list: %+v %v", es, err)
	}
	for _, p := range []string{"link.txt", "linkdir/sir.txt"} {
		if _, _, err := s.OpenFile("shop", p); err == nil {
			t.Errorf("%s oçildi", p)
		}
		if _, err := s.Text(context.Background(), "shop", p, 0, 0); err == nil {
			t.Errorf("%s matni öqildi", p)
		}
	}
	if _, err := s.List("shop", "linkdir"); err == nil {
		t.Error("symlink papka röyxati")
	}
	if _, err := upload(t, s, "shop", "linkdir/yangi.txt", []byte("x")); err == nil {
		t.Error("symlink papkaga yozildi")
	}
	if err := s.Rename("shop", "a.txt", "linkdir/a.txt"); err == nil {
		t.Error("symlink papkaga köçirildi")
	}
	if _, err := os.Stat(filepath.Join(dir, "blog", "a.txt")); err == nil {
		t.Fatal("blog ga fayl tuşdi")
	}
	// Yöq proyekt — böş röyxat, papka yaratilmaydi.
	if es, err := s.List("yangi", ""); err != nil || len(es) != 0 {
		t.Fatalf("yangi: %v %v", es, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "yangi")); err == nil {
		t.Fatal("öqişda papka yaratildi")
	}
}

func TestUploadChunks(t *testing.T) {
	s, _ := newStore(t, 100, 150)
	data := []byte(strings.Repeat("a", 60) + strings.Repeat("b", 40))
	r, err := s.Upload("shop", "docs/x.txt", 0, 100, bytes.NewReader(data[:60]))
	if code(err) != "not_found" {
		t.Fatalf("papkasiz: %+v %v", r, err)
	}
	if err := s.Mkdir("shop", "docs"); err != nil {
		t.Fatal(err)
	}
	if err := s.Mkdir("shop", "docs"); code(err) != "exists" {
		t.Fatalf("ikkinçi mkdir: %v", err)
	}
	if r, err = s.Upload("shop", "docs/x.txt", 0, 100, bytes.NewReader(data[:60])); err != nil || r.Done || r.Received != 60 {
		t.Fatalf("1-bölak: %+v %v", r, err)
	}
	if _, err := s.Upload("shop", "docs/x.txt", 50, 100, bytes.NewReader(data[50:])); code(err) != "offset" {
		t.Fatalf("notöğri offset: %v", err)
	}
	// Tugallanmagan yuklaş röyxatda yöq.
	if es, _ := s.List("shop", "docs"); len(es) != 0 {
		t.Fatalf("part körindi: %+v", es)
	}
	if r, err = s.Upload("shop", "docs/x.txt", 60, 100, bytes.NewReader(data[60:])); err != nil || !r.Done || r.Path != "docs/x.txt" {
		t.Fatalf("2-bölak: %+v %v", r, err)
	}
	f, e, err := s.OpenFile("shop", "docs/x.txt")
	if err != nil || e.Size != 100 {
		t.Fatal(err)
	}
	_ = f.Close()
	// Hajm va kvota.
	if _, err := s.Upload("shop", "y.txt", 0, 101, bytes.NewReader(nil)); code(err) != "too_large" {
		t.Fatalf("katta: %v", err)
	}
	if _, err := upload(t, s, "shop", "z.txt", bytes.Repeat([]byte("z"), 60)); code(err) != "quota" {
		t.Fatalf("kvota: %v", err)
	}
	if _, err := s.Upload("shop", "w.txt", 0, 10, bytes.NewReader(bytes.Repeat([]byte("w"), 20))); code(err) != "bad_request" {
		t.Fatalf("ortiqça bayt: %v", err)
	}
	// Band nom — "(1)".
	if r, err := upload(t, s, "shop", "docs/x.txt", []byte("ikkinçi")); err != nil || r.Path != "docs/x (1).txt" {
		t.Fatalf("band nom: %+v %v", r, err)
	}
	u, _ := s.Usage("shop")
	if u.Files != 2 || u.Bytes != 108 {
		t.Fatalf("usage: %+v", u)
	}
}

func TestRenameDelete(t *testing.T) {
	s, dir := newStore(t, 1<<20, 10<<20)
	_ = s.Mkdir("shop", "a/b")
	if _, err := upload(t, s, "shop", "a/b/f.txt", []byte("f")); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("shop", "a", "a/b/c"); code(err) != "bad_request" {
		t.Fatalf("özining içiga: %v", err)
	}
	if err := s.Rename("shop", "a/b/f.txt", "yöq/f.txt"); code(err) != "not_found" {
		t.Fatalf("yöq papkaga: %v", err)
	}
	if err := s.Rename("shop", "a/b/f.txt", "f.txt"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("shop", ""); code(err) != "bad_request" {
		t.Fatalf("ildiz öçdi: %v", err)
	}
	if err := s.Delete("shop", "../blog"); code(err) != "bad_request" {
		t.Fatalf("../: %v", err)
	}
	if err := s.Delete("shop", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "a")); err == nil {
		t.Fatal("a qoldi")
	}
}

func zipBytes(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, body := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTypeChecks(t *testing.T) {
	s, _ := newStore(t, 1<<20, 10<<20)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	cases := []struct {
		name string
		data []byte
		ok   bool
	}{
		{"a.txt", []byte("salom"), true},
		{"rasm.png", png, true},
		{"rasm.jpg", png, false},
		{"tz.pdf", []byte("%PDF-1.7\n"), true},
		{"tz.pdf", []byte("<html>"), false},
		{"eski.doc", []byte("x"), false},
		{"nomsiz.bin", append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, 0), false},
		{"setup.dat", []byte("MZ\x90\x00"), false},
		{"tool", []byte("\x7fELF\x02"), false},
		{"run.ps1", []byte("Write-Host"), false},
		{"macro.docx", zipBytes(t, map[string]string{"word/document.xml": "<w/>", "word/vbaProject.bin": "x"}), false},
		{"oddiy.zip", zipBytes(t, map[string]string{"a.txt": "a"}), true},
		{"soxta.xlsx", []byte("salom"), false},
	}
	for _, c := range cases {
		_, err := upload(t, s, "shop", c.name, c.data)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// Rad etilgan fayldan iz qolmaydi.
	u, _ := s.Usage("shop")
	if u.Files != 4 {
		t.Fatalf("fayllar: %+v", u)
	}
	if _, err := s.Write("shop", "r/hisobot.md", []byte("# Hisobot")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write("shop", "r/x.exe", []byte("a")); code(err) != "type_blocked" {
		t.Fatalf("exe: %v", err)
	}
}

func TestText(t *testing.T) {
	s, _ := newStore(t, 1<<20, 10<<20)
	ctx := context.Background()
	text := strings.Repeat("öğ", 10) // 40 bayt
	if _, err := upload(t, s, "shop", "a.txt", []byte(text)); err != nil {
		t.Fatal(err)
	}
	r, err := s.Text(ctx, "shop", "a.txt", 0, 5)
	if err != nil || r.Text != "öğ" || r.Next != 4 || r.Total != 40 || r.Kind != KindText {
		t.Fatalf("1: %+v %v", r, err)
	}
	// Belgi örtasidan boşlansa — keyingi belgidan.
	if r, err = s.Text(ctx, "shop", "a.txt", 5, 100); err != nil || r.Offset != 6 || r.Next != -1 || len(r.Text) != 34 {
		t.Fatalf("2: %+v %v", r, err)
	}
	docx := zipBytes(t, map[string]string{"word/document.xml": `<w:document xmlns:w="w"><w:body>` +
		`<w:p><w:r><w:t>Buyurtma</w:t></w:r><w:r><w:tab/><w:t>qoidasi</w:t></w:r></w:p><w:p><w:r><w:t>Ikkinçi</w:t></w:r></w:p>` +
		`</w:body></w:document>`})
	if _, err := upload(t, s, "shop", "tz.docx", docx); err != nil {
		t.Fatal(err)
	}
	if r, err = s.Text(ctx, "shop", "tz.docx", 0, 0); err != nil || r.Text != "Buyurtma\tqoidasi\nIkkinçi\n" {
		t.Fatalf("docx: %+v %v", r, err)
	}
	xlsx := zipBytes(t, map[string]string{
		"xl/workbook.xml": `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets><sheet name="Narxlar" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>Mahsulot</t></si><si><r><t>Ol</t></r><r><t>ma</t></r></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1"><v>12.5</v></c></row>` +
			`<row r="2"><c r="A2" t="s"><v>1</v></c><c r="B2" t="inlineStr"><is><t>a	b</t></is></c></row></sheetData></worksheet>`,
	})
	if _, err := upload(t, s, "shop", "narx.xlsx", xlsx); err != nil {
		t.Fatal(err)
	}
	if r, err = s.Text(ctx, "shop", "narx.xlsx", 0, 0); err != nil || r.Text != "### Narxlar\nMahsulot\t\t12.5\nOlma\ta b\n" {
		t.Fatalf("xlsx: %q %v", r.Text, err)
	}
	pptx := zipBytes(t, map[string]string{
		"ppt/slides/slide2.xml":  `<p:sld xmlns:a="a" xmlns:p="p"><a:p><a:r><a:t>Ikki</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide10.xml": `<p:sld xmlns:a="a" xmlns:p="p"><a:p><a:r><a:t>Ön</a:t></a:r></a:p></p:sld>`,
	})
	if _, err := upload(t, s, "shop", "t.pptx", pptx); err != nil {
		t.Fatal(err)
	}
	if r, err = s.Text(ctx, "shop", "t.pptx", 0, 0); err != nil || r.Text != "--- slayd 2 ---\nIkki\n--- slayd 10 ---\nÖn\n" {
		t.Fatalf("pptx: %q %v", r.Text, err)
	}
	if _, err := upload(t, s, "shop", "r.png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Text(ctx, "shop", "r.png", 0, 0); code(err) != "image" {
		t.Fatalf("rasm matni: %v", err)
	}
	if mime, data, err := s.Image("shop", "r.png"); err != nil || mime != "image/png" || len(data) != 16 {
		t.Fatalf("rasm: %s %d %v", mime, len(data), err)
	}
	if _, _, err := s.Image("shop", "a.txt"); code(err) != "bad_request" {
		t.Fatalf("matn rasm emas: %v", err)
	}
}
