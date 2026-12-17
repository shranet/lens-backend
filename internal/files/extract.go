package files

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DefaultLimit / MaxLimit — file_read bir martada qaytaradigan matn (bayt).
	DefaultLimit = 50_000
	MaxLimit     = 200_000
	// MaxImage — MCP ga rasm (base64 bilan ~1.4 baravar).
	MaxImage    = 4 << 20
	maxExtract  = 8 << 20
	maxXMLPart  = 64 << 20
	maxRows     = 5000
	pdfTimeout  = 30 * time.Second
	pdfMaxPages = 500
)

// TextResult — matn bölagi; Next — keyingi bölak offseti (-1 — oxiri).
type TextResult struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Size   int64  `json:"size"`
	Total  int    `json:"total"`
	Offset int    `json:"offset"`
	Next   int    `json:"next"`
	Text   string `json:"text"`
}

// Text — faylning matni: oddiy matn öz holiça, PDF (pdftotext), DOCX, PPTX, XLSX (varaqlar TSV) ajratiladi.
func (s *Store) Text(ctx context.Context, project, p string, offset, limit int) (TextResult, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	if offset < 0 {
		return TextResult{}, bad("offset yaroqsiz.")
	}
	f, e, err := s.OpenFile(project, p)
	if err != nil {
		return TextResult{}, err
	}
	defer f.Close()
	head := make([]byte, sniffLen)
	n, _ := io.ReadFull(f, head)
	kind, _ := Detect(e.Name, head[:n])
	res := TextResult{Name: e.Name, Kind: kind, Size: e.Size}
	var text []byte
	switch kind {
	case KindText:
		if int64(offset) >= e.Size && e.Size > 0 {
			return TextResult{}, bad("offset fayl hajmidan katta.")
		}
		buf := make([]byte, limit+utf8.UTFMax)
		m, err := f.ReadAt(buf, int64(offset))
		if err != nil && !errors.Is(err, io.EOF) {
			return TextResult{}, err
		}
		res.Total = int(e.Size)
		return window(res, buf[:m], offset, limit, int(e.Size)), nil
	case KindPDF:
		text, err = pdfText(ctx, f)
	case KindDOCX, KindPPTX, KindXLSX:
		text, err = officeText(f, e.Size, kind)
	case KindImage:
		return TextResult{}, &Error{Status: http.StatusUnprocessableEntity, Code: "image", Message: "Bu rasm: file_read uni rasm sifatida qaytaradi."}
	default:
		return TextResult{}, &Error{Status: http.StatusUnprocessableEntity, Code: "binary",
			Message: "Bu fayldan matn ajratib bölmaydi (ikkilik). Panelda yuklab olsa böladi."}
	}
	if err != nil {
		return TextResult{}, err
	}
	res.Total = len(text)
	if offset > len(text) {
		return TextResult{}, bad("offset matn hajmidan katta.")
	}
	return window(res, text[offset:], offset, limit, len(text)), nil
}

// window — b (matnning offset dan boşlangan qismi) dan limit gaça bölak: yarim UTF-8 belgilar boşidan taşlanadi,
// oxirida kesilmaydi.
func window(res TextResult, b []byte, offset, limit, total int) TextResult {
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b, offset = b[1:], offset+1
	}
	if len(b) > limit {
		n := limit
		for n > 0 && !utf8.RuneStart(b[n]) {
			n--
		}
		b = b[:n]
	}
	res.Offset, res.Text, res.Next = offset, string(b), -1
	if end := offset + len(b); end < total {
		res.Next = end
	}
	return res
}

// Image — rasm baytlari (MCP uçun, MaxImage gaça).
func (s *Store) Image(project, p string) (mime string, data []byte, err error) {
	f, e, err := s.OpenFile(project, p)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	if e.Size > MaxImage {
		return "", nil, &Error{Status: http.StatusUnprocessableEntity, Code: "too_large",
			Message: fmt.Sprintf("Rasm %s dan katta — panelda körsa böladi.", humanSize(MaxImage))}
	}
	data, err = io.ReadAll(io.LimitReader(f, MaxImage))
	if err != nil {
		return "", nil, err
	}
	kind, mime := Detect(e.Name, data)
	if kind != KindImage {
		return "", nil, bad("Fayl rasm emas.")
	}
	return mime, data, nil
}

// pdfText — pdftotext (poppler) alohida jarayonda, vaqt va hajm çegarasi bilan; fayl unga ochiq deskriptor orqali
// (/dev/fd/3), yöl berilmaydi.
func pdfText(ctx context.Context, f *os.File) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pdftotext", "-q", "-enc", "UTF-8", "-layout", "-l", strconv.Itoa(pdfMaxPages), "/dev/fd/3", "-")
	cmd.ExtraFiles = []*os.File{f}
	cmd.Env = []string{}
	out := &limitBuf{max: maxExtract}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil && !out.full {
		if ctx.Err() != nil {
			return nil, &Error{Status: http.StatusUnprocessableEntity, Code: "timeout", Message: "PDF dan matn ajratiş vaqti tugadi."}
		}
		return nil, &Error{Status: http.StatusUnprocessableEntity, Code: "pdf", Message: "PDF dan matn ajratib bölmadi (buzilgan yoki şifrlangan)."}
	}
	if len(bytes.TrimSpace(out.b)) == 0 {
		return nil, &Error{Status: http.StatusUnprocessableEntity, Code: "pdf_empty",
			Message: "PDF da matn yöq (skaner qilingan rasm bölişi mumkin) — panelda körsa böladi."}
	}
	// Sahifa ajratgiç (form feed) — yangi qator.
	return bytes.ReplaceAll(out.b, []byte("\f"), []byte("\n")), nil
}

type limitBuf struct {
	b    []byte
	max  int
	full bool
}

func (l *limitBuf) Write(p []byte) (int, error) {
	if room := l.max - len(l.b); len(p) > room {
		l.b, l.full = append(l.b, p[:room]...), true
		return room, errors.New("çegara")
	}
	l.b = append(l.b, p...)
	return len(p), nil
}

// officeText — DOCX (paragraflar), PPTX (slaydlar), XLSX (varaqlar TSV) — faqat matn qismlari, hajm çegarasi bilan.
func officeText(f *os.File, size int64, kind string) ([]byte, error) {
	zr, err := zip.NewReader(f, size)
	if err != nil {
		return nil, &Error{Status: http.StatusUnprocessableEntity, Code: "broken", Message: "Fayl buzilgan."}
	}
	files := map[string]*zip.File{}
	for _, zf := range zr.File {
		files[zf.Name] = zf
	}
	out := &limitBuf{max: maxExtract}
	switch kind {
	case KindDOCX:
		err = xmlText(files["word/document.xml"], out, "t", "p")
	case KindPPTX:
		err = pptxText(files, out)
	case KindXLSX:
		err = xlsxText(files, out)
	}
	if err != nil && !out.full {
		return nil, &Error{Status: http.StatusUnprocessableEntity, Code: "broken", Message: "Fayl mazmuni öqilmadi: " + err.Error()}
	}
	return out.b, nil
}

func openPart(zf *zip.File) (*xml.Decoder, func(), error) {
	if zf == nil {
		return nil, nil, errors.New("kerakli qism yöq")
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, nil, err
	}
	return xml.NewDecoder(io.LimitReader(rc, maxXMLPart)), func() { _ = rc.Close() }, nil
}

// xmlText — textTag ičidagi matn, paraTag tugaşida yangi qator (tab, br ham).
func xmlText(zf *zip.File, w io.Writer, textTag, paraTag string) error {
	dec, done, err := openPart(zf)
	if err != nil {
		return err
	}
	defer done()
	in := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case textTag:
				in = true
			case "tab":
				_, err = io.WriteString(w, "\t")
			case "br":
				_, err = io.WriteString(w, "\n")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case textTag:
				in = false
			case paraTag:
				_, err = io.WriteString(w, "\n")
			}
		case xml.CharData:
			if in {
				_, err = w.Write(t)
			}
		}
		if err != nil {
			return err
		}
	}
}

func pptxText(files map[string]*zip.File, w io.Writer) error {
	var slides []int
	for name := range files {
		if n, ok := strings.CutPrefix(name, "ppt/slides/slide"); ok {
			if i, err := strconv.Atoi(strings.TrimSuffix(n, ".xml")); err == nil && strings.HasSuffix(n, ".xml") {
				slides = append(slides, i)
			}
		}
	}
	slices.Sort(slides)
	for _, i := range slides {
		if _, err := fmt.Fprintf(w, "--- slayd %d ---\n", i); err != nil {
			return err
		}
		if err := xmlText(files[fmt.Sprintf("ppt/slides/slide%d.xml", i)], w, "t", "p"); err != nil {
			return err
		}
	}
	return nil
}

// xlsxText — har varaq: "### nom", keyin qatorlar TSV (bo'ş kataklar örni saqlanadi), varaqda köpi bilan 5000 qator.
func xlsxText(files map[string]*zip.File, w io.Writer) error {
	shared, err := xlsxShared(files["xl/sharedStrings.xml"])
	if err != nil {
		return err
	}
	sheets, err := xlsxSheets(files)
	if err != nil {
		return err
	}
	for _, sh := range sheets {
		if _, err := fmt.Fprintf(w, "### %s\n", sh.name); err != nil {
			return err
		}
		if err := xlsxSheet(files[sh.part], shared, w); err != nil {
			return err
		}
	}
	return nil
}

func xlsxShared(zf *zip.File) ([]string, error) {
	if zf == nil {
		return nil, nil
	}
	dec, done, err := openPart(zf)
	if err != nil {
		return nil, err
	}
	defer done()
	var out []string
	var cur strings.Builder
	in := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				cur.Reset()
			case "t":
				in = true
			case "rPh":
				// fonetik izoh (yapon) — matnga kirmaydi
				if err := dec.Skip(); err != nil {
					return nil, err
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				in = false
			case "si":
				out = append(out, cur.String())
			}
		case xml.CharData:
			if in && cur.Len() < maxExtract {
				cur.Write(t)
			}
		}
	}
}

type xlsxSheetRef struct{ name, part string }

func xlsxSheets(files map[string]*zip.File) ([]xlsxSheetRef, error) {
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := decodePart(files["xl/workbook.xml"], &wb); err != nil {
		return nil, err
	}
	if err := decodePart(files["xl/_rels/workbook.xml.rels"], &rels); err != nil {
		return nil, err
	}
	target := map[string]string{}
	for _, r := range rels.Rels {
		t := strings.TrimPrefix(r.Target, "/")
		if !strings.HasPrefix(t, "xl/") {
			t = path.Join("xl", t)
		}
		target[r.ID] = t
	}
	var out []xlsxSheetRef
	for _, s := range wb.Sheets {
		if p, ok := target[s.ID]; ok && files[p] != nil {
			out = append(out, xlsxSheetRef{name: s.Name, part: p})
		}
	}
	return out, nil
}

func decodePart(zf *zip.File, v any) error {
	dec, done, err := openPart(zf)
	if err != nil {
		return err
	}
	defer done()
	return dec.Decode(v)
}

func xlsxSheet(zf *zip.File, shared []string, w io.Writer) error {
	dec, done, err := openPart(zf)
	if err != nil {
		return err
	}
	defer done()
	var row []string
	var cellType, cellRef string
	var val strings.Builder
	inVal, rows := false, 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				row = row[:0]
			case "c":
				cellType, cellRef = attr(t, "t"), attr(t, "r")
				val.Reset()
			case "v", "t":
				inVal = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "t":
				inVal = false
			case "c":
				v := val.String()
				if cellType == "s" {
					if i, err := strconv.Atoi(v); err == nil && i >= 0 && i < len(shared) {
						v = shared[i]
					}
				}
				col := colIndex(cellRef)
				for col > len(row) && col < 16384 {
					row = append(row, "")
				}
				row = append(row, cellText(v))
			case "row":
				if rows++; rows > maxRows {
					_, err := fmt.Fprintf(w, "… (varaqda %d dan köp qator — qolgani qirqildi)\n", maxRows)
					return err
				}
				if _, err := io.WriteString(w, strings.Join(row, "\t")+"\n"); err != nil {
					return err
				}
			}
		case xml.CharData:
			if inVal && val.Len() < 1<<20 {
				val.Write(t)
			}
		}
	}
}

func attr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// colIndex — "C12" → 2 (0 dan); yöq bölsa -1 (ketma-ket qöşiladi).
func colIndex(ref string) int {
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		n = n*26 + int(r-'A'+1)
	}
	return n - 1
}

// cellText — TSV ni buzmasin: tab va yangi qator — böşliq.
func cellText(s string) string {
	return strings.NewReplacer("\t", " ", "\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}
