package core

// Fayl ulaşiş: admin proyekt faylini login siz yuklab olinadigan havola bilan beradi (token, muddat). Bazada faqat
// token xeşi; havola faqat yaratilganda qaytadi. Har yuklab oliş auditga (user siz, IP bilan) va hisoblagiçga yoziladi.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shranet/lens-backend/internal/db"
	"github.com/shranet/lens-backend/internal/files"
)

// ShareHours — havola muddatlari (soat): 1 soat, 1 kun, 1 hafta, 30 kun.
var ShareHours = []int{1, 24, 7 * 24, 30 * 24}

// sharePrefix — havola tokeni (boşqa tokenlardan ajralsin).
const sharePrefix = "s_"

// ErrShareNotFound — token yöq, muddati ötgan, öçirilgan yoki fayl yöq (farqi aytilmaydi).
var ErrShareNotFound = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Havola yaroqsiz yoki muddati tugagan."}

// FileShare — yaratilgan havola (Token — faqat şu javobda).
type FileShare struct {
	ID        int64     `json:"id"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SharedFile — ommaviy havola ortidagi fayl (Body ni çaqiruvçi yopadi).
type SharedFile struct {
	ID        int64
	Folder    string
	Path      string
	ExpiresAt time.Time
	*files.RawFile
}

// FileShareCreate — faqat admin; fayl mavjud bölişi kerak.
func (c *Core) FileShareCreate(ctx context.Context, u User, folder, path string, hours int) (FileShare, error) {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return FileShare{}, err
	}
	if !slices.Contains(ShareHours, hours) {
		return FileShare{}, &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "Muddat yaroqsiz (1, 24, 168 yoki 720 soat)."}
	}
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return FileShare{}, err
	}
	f, err := c.Files.Raw(ctx, folder, path)
	if err != nil {
		return FileShare{}, filesErr(err)
	}
	_ = f.Body.Close()
	token, hash, err := NewToken(sharePrefix)
	if err != nil {
		return FileShare{}, err
	}
	var out FileShare
	err = pgx.BeginFunc(ctx, c.Pool, func(tx pgx.Tx) error {
		q := c.Q.WithTx(tx)
		r, err := q.CreateFileShare(ctx, db.CreateFileShareParams{ProjectID: p.ID, Path: path, TokenHash: hash,
			CreatedBy: pgtype.Int8{Int64: u.ID, Valid: true}, Hours: int32(hours)})
		if err != nil {
			return err
		}
		out = FileShare{ID: r.ID, Token: token, ExpiresAt: r.ExpiresAt.Time}
		return q.InsertAudit(ctx, auditParams(u, folder, "file_share", map[string]any{"path": path, "hours": hours, "share": r.ID}))
	})
	return out, err
}

// FileShares — proyektning amaldagi havolalari (faqat admin).
func (c *Core) FileShares(ctx context.Context, u User, folder string) ([]db.ListFileSharesRow, error) {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return nil, err
	}
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return nil, err
	}
	return c.Q.ListFileShares(ctx, p.ID)
}

// FileShareRevoke — havolani öçiriş (faqat admin, şu proyektniki).
func (c *Core) FileShareRevoke(ctx context.Context, u User, folder string, id int64) error {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return err
	}
	p, err := c.Project(ctx, u, folder)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.Pool, func(tx pgx.Tx) error {
		q := c.Q.WithTx(tx)
		path, err := q.RevokeFileShare(ctx, db.RevokeFileShareParams{ID: id, ProjectID: p.ID, RevokedBy: pgtype.Int8{Int64: u.ID, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrShareNotFound
		}
		if err != nil {
			return err
		}
		return q.InsertAudit(ctx, auditParams(u, folder, "file_share_revoke", map[string]any{"path": path, "share": id}))
	})
}

// ShareOpen — ommaviy havola: amaldagi token va mavjud fayl. download — yuklab oliş (audit va hisoblagiç); aks holda
// faqat nomi va hajmi uçun (Body darhol yopiladi).
func (c *Core) ShareOpen(ctx context.Context, token, ip string, download bool) (SharedFile, error) {
	if len(token) > 100 {
		return SharedFile{}, ErrShareNotFound
	}
	s, err := c.Q.GetFileShare(ctx, HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return SharedFile{}, ErrShareNotFound
	}
	if err != nil {
		return SharedFile{}, err
	}
	f, err := c.Files.Raw(ctx, s.Folder, s.Path)
	var fe *files.Error
	if errors.As(err, &fe) && fe.Status == http.StatusNotFound {
		return SharedFile{}, ErrShareNotFound
	}
	if err != nil {
		return SharedFile{}, filesErr(err)
	}
	out := SharedFile{ID: s.ID, Folder: s.Folder, Path: s.Path, ExpiresAt: s.ExpiresAt.Time, RawFile: f}
	if !download {
		_ = f.Body.Close()
		return out, nil
	}
	if err := c.filesAudit(ctx, User{}, s.Folder, "file_share_download", map[string]any{"path": s.Path, "share": s.ID, "ip": ip}); err != nil {
		_ = f.Body.Close()
		return SharedFile{}, err
	}
	if err := c.Q.CountFileShareDownload(ctx, s.ID); err != nil {
		c.Log.Error("share: hisoblagiç", "id", s.ID, "err", err)
	}
	return out, nil
}
