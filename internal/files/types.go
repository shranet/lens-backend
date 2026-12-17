package files

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

// Fayl turi (Kind): matn ajratiş va brauzerda körsatiş şunga qarab.
const (
	KindText   = "text"
	KindPDF    = "pdf"
	KindDOCX   = "docx"
	KindXLSX   = "xlsx"
	KindPPTX   = "pptx"
	KindImage  = "image"
	KindBinary = "binary"
)

const sniffLen = 8192

var (
	// blockedExt — bajariladigan, makrosli va eski ikkilik Office formatlari qabul qilinmaydi.
	blockedExt = map[string]string{
		".exe": "bajariladigan fayl", ".dll": "bajariladigan fayl", ".msi": "örnatuvçi", ".scr": "bajariladigan fayl",
		".com": "bajariladigan fayl", ".bat": "skript", ".cmd": "skript", ".vbs": "skript", ".ps1": "skript",
		".lnk": "yorliq", ".hta": "skript", ".jse": "skript", ".wsf": "skript",
		".docm": "makrosli Office", ".xlsm": "makrosli Office", ".pptm": "makrosli Office", ".dotm": "makrosli Office",
		".xltm": "makrosli Office", ".xlam": "makrosli Office", ".ppam": "makrosli Office",
		".doc": "eski Office formati", ".xls": "eski Office formati", ".ppt": "eski Office formati",
	}
	oleMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	zipMagic = []byte("PK\x03\x04")
	// imageTypes — brauzerda va MCP da rasm sifatida beriladigan turlar (SVG emas: içida skript bölişi mumkin).
	imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}
)

func ext(name string) string { return strings.ToLower(path.Ext(name)) }

// checkExt — nom böyiça rad etiş (yuklaş boşlanmasdan).
func checkExt(name string) error {
	if why, ok := blockedExt[ext(name)]; ok {
		msg := "Bu tur qabul qilinmaydi: " + why + "."
		if why == "eski Office formati" {
			msg += " docx/xlsx/pptx qilib saqlab yuklang."
		}
		return &Error{Status: http.StatusUnsupportedMediaType, Code: "type_blocked", Message: msg}
	}
	return nil
}

func typeErr(msg string) error {
	return &Error{Status: http.StatusUnsupportedMediaType, Code: "type_blocked", Message: msg}
}

// checkContent — fayl imzosi: bajariladigan va OLE (doc/xls/msi) rad etiladi, kengaytma mazmunga mos bölişi kerak
// (.pdf — PDF, .png — PNG...), zip ičida VBA makros bölmasin.
func checkContent(f *os.File, name string) error {
	if err := checkExt(name); err != nil {
		return err
	}
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF {
		return err
	}
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, oleMagic):
		return typeErr("Eski Office (doc/xls/ppt) yoki örnatuvçi fayl qabul qilinmaydi — docx/xlsx/pptx qilib saqlab yuklang.")
	case bytes.HasPrefix(head, []byte("MZ")), bytes.HasPrefix(head, []byte("\x7fELF")),
		bytes.HasPrefix(head, []byte{0xCF, 0xFA, 0xED, 0xFE}), bytes.HasPrefix(head, []byte{0xCA, 0xFE, 0xBA, 0xBE}):
		return typeErr("Bajariladigan fayl qabul qilinmaydi.")
	}
	mime := http.DetectContentType(head)
	switch e := ext(name); e {
	case ".pdf":
		if !bytes.HasPrefix(head, []byte("%PDF-")) {
			return typeErr("Fayl .pdf deb nomlangan, lekin PDF emas.")
		}
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		want := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}[e]
		if mime != want {
			return typeErr("Fayl " + e + " deb nomlangan, lekin mazmuni boşqa.")
		}
	case ".docx", ".xlsx", ".pptx", ".zip":
		if !bytes.HasPrefix(head, zipMagic) {
			return typeErr("Fayl " + e + " deb nomlangan, lekin zip emas.")
		}
	}
	if bytes.HasPrefix(head, zipMagic) {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		zr, err := zip.NewReader(f, info.Size())
		if err != nil {
			return typeErr("Zip fayl buzilgan.")
		}
		for _, zf := range zr.File {
			if strings.HasSuffix(strings.ToLower(zf.Name), "vbaproject.bin") {
				return typeErr("Makrosli Office fayli qabul qilinmaydi.")
			}
		}
	}
	return nil
}

// Detect — turi va brauzer uçun MIME (head — faylning boşi).
func Detect(name string, head []byte) (kind, mime string) {
	m := http.DetectContentType(head)
	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return KindPDF, "application/pdf"
	case imageTypes[m]:
		return KindImage, m
	case bytes.HasPrefix(head, zipMagic):
		switch ext(name) {
		case ".docx":
			return KindDOCX, "application/octet-stream"
		case ".xlsx":
			return KindXLSX, "application/octet-stream"
		case ".pptx":
			return KindPPTX, "application/octet-stream"
		}
	case isText(head):
		return KindText, "text/plain; charset=utf-8"
	}
	return KindBinary, "application/octet-stream"
}

// isText — NUL siz, UTF-8 (oxirida kesilgan belgi bölişi mumkin).
func isText(b []byte) bool {
	if bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	for i := 0; i < 4 && len(b) > 0 && !utf8.Valid(b); i++ {
		b = b[:len(b)-1]
	}
	return utf8.Valid(b)
}
