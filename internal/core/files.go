package core

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/shranet/lens-backend/internal/files"
)

// Proyekt fayllari: köriş va öqiş — proyekt aʼzolari (va ularning AI si), yuklaş, özgartiriş, öçiriş — faqat admin.
// Fayl amallari alohida files servisida (proyekt papkasi çegarasi, tur, hajm); bu yerda — kim, çeklov va audit.

func filesErr(err error) error {
	var fe *files.Error
	if errors.As(err, &fe) {
		return &Error{Status: fe.Status, Code: fe.Code, Message: fe.Message}
	}
	return err
}

// filesAccess — aʼzolik (write — admin ham).
func (c *Core) filesAccess(ctx context.Context, u User, folder string, write bool) error {
	if _, err := c.Project(ctx, u, folder); err != nil {
		return err
	}
	if write && !u.IsAdmin {
		return &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "Fayl yuklaş va özgartiriş — faqat admin uçun."}
	}
	return nil
}

func (c *Core) filesAudit(ctx context.Context, u User, folder, action string, detail map[string]any) error {
	if err := c.Audit(ctx, u, folder, action, true, detail); err != nil {
		c.Log.Error("audit", "err", err)
		return &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Audit yozilmadi — amal bajarilmadi."}
	}
	return nil
}

// FilesList — papka va proyekt hajmi.
func (c *Core) FilesList(ctx context.Context, u User, folder, path string) (files.ListResult, error) {
	if err := c.filesAccess(ctx, u, folder, false); err != nil {
		return files.ListResult{}, err
	}
	res, err := c.Files.List(ctx, folder, path)
	return res, filesErr(err)
}

// FilesRaw — yuklab oliş yoki brauzerda köriş (Body ni çaqiruvçi yopadi).
func (c *Core) FilesRaw(ctx context.Context, u User, folder, path string) (*files.RawFile, error) {
	if err := c.filesAccess(ctx, u, folder, false); err != nil {
		return nil, err
	}
	if err := c.filesAudit(ctx, u, folder, "file_download", map[string]any{"path": path}); err != nil {
		return nil, err
	}
	f, err := c.Files.Raw(ctx, folder, path)
	return f, filesErr(err)
}

func (c *Core) fileRead(ctx context.Context, u User, folder, path string) error {
	if err := c.filesAccess(ctx, u, folder, false); err != nil {
		return err
	}
	if !c.fileRate.allow("u:" + u.Login) {
		return errLimit("10 daqiqada köpi bilan 120 ta fayl öqiş — biroz kuting.")
	}
	return c.filesAudit(ctx, u, folder, "file_read", map[string]any{"path": path})
}

// FilesText — fayl matni (PDF, DOCX, XLSX, PPTX ajratiladi).
func (c *Core) FilesText(ctx context.Context, u User, folder, path string, offset, limit int) (files.TextResult, error) {
	if err := c.fileRead(ctx, u, folder, path); err != nil {
		return files.TextResult{}, err
	}
	res, err := c.Files.Text(ctx, folder, path, offset, limit)
	return res, filesErr(err)
}

// FilesImage — rasm (MCP).
func (c *Core) FilesImage(ctx context.Context, u User, folder, path string) (files.ImageResult, error) {
	if err := c.fileRead(ctx, u, folder, path); err != nil {
		return files.ImageResult{}, err
	}
	res, err := c.Files.Image(ctx, folder, path)
	return res, filesErr(err)
}

// FilesUpload — bitta bölak; oxirgisi saqlanganda audit.
func (c *Core) FilesUpload(ctx context.Context, u User, folder, path string, offset, total int64, body io.Reader) (files.UploadResult, error) {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return files.UploadResult{}, err
	}
	res, err := c.Files.Upload(ctx, folder, path, offset, total, body)
	if err != nil {
		return res, filesErr(err)
	}
	if res.Done {
		_ = c.filesAudit(ctx, u, folder, "file_upload", map[string]any{"path": res.Path, "size": total})
	}
	return res, nil
}

// FilesWrite — AI tayyorlagan fayl (file_save).
func (c *Core) FilesWrite(ctx context.Context, u User, folder, path string, data io.Reader) (string, error) {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return "", err
	}
	if err := c.filesAudit(ctx, u, folder, "file_save", map[string]any{"path": path}); err != nil {
		return "", err
	}
	p, err := c.Files.Write(ctx, folder, path, data)
	return p, filesErr(err)
}

// FilesMkdir — yangi papka.
func (c *Core) FilesMkdir(ctx context.Context, u User, folder, path string) error {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return err
	}
	if err := c.filesAudit(ctx, u, folder, "file_mkdir", map[string]any{"path": path}); err != nil {
		return err
	}
	return filesErr(c.Files.Mkdir(ctx, folder, path))
}

// FilesRename — nom yoki joy (proyekt içida).
func (c *Core) FilesRename(ctx context.Context, u User, folder, from, to string) error {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return err
	}
	if err := c.filesAudit(ctx, u, folder, "file_rename", map[string]any{"from": from, "to": to}); err != nil {
		return err
	}
	return filesErr(c.Files.Rename(ctx, folder, from, to))
}

// FilesDelete — fayl yoki papka.
func (c *Core) FilesDelete(ctx context.Context, u User, folder, path string) error {
	if err := c.filesAccess(ctx, u, folder, true); err != nil {
		return err
	}
	if err := c.filesAudit(ctx, u, folder, "file_delete", map[string]any{"path": path}); err != nil {
		return err
	}
	return filesErr(c.Files.Delete(ctx, folder, path))
}
