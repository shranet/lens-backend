package core

import (
	"context"

	"github.com/shranet/lens-backend/internal/agentapi"
)

// Git özgarişlari (panel «Git diff»): köriş, commit va push — proyekt aʼzolari uçun (dev konteynerda ham şu huquqi bor).
// MCP orqali berilmaydi — AI bu yöl bilan kodni olmaydi va heç narsa yozmaydi.

func (c *Core) gitAccess(ctx context.Context, u User, folder string) error {
	if _, err := c.Project(ctx, u, folder); err != nil {
		return err
	}
	if !c.gitRate.allow("u:" + u.Login) {
		return errLimit("10 daqiqada köpi bilan 300 ta git sörovi — biroz kuting.")
	}
	return nil
}

func (c *Core) GitChanges(ctx context.Context, u User, folder string) (agentapi.GitChanges, error) {
	if err := c.gitAccess(ctx, u, folder); err != nil {
		return agentapi.GitChanges{}, err
	}
	return c.Agent.GitChanges(ctx, agentapi.GitChangesRequest{Folder: folder})
}

func (c *Core) GitCommit(ctx context.Context, u User, folder, repo, commit string) (agentapi.GitCommitFiles, error) {
	if err := c.gitAccess(ctx, u, folder); err != nil {
		return agentapi.GitCommitFiles{}, err
	}
	return c.Agent.GitCommit(ctx, agentapi.GitCommitRequest{Folder: folder, Repo: repo, Commit: commit})
}

// GitFile — fayl mazmuni: oldin auditga yoziladi.
func (c *Core) GitFile(ctx context.Context, u User, req agentapi.GitFileRequest) (agentapi.GitFileContent, error) {
	if err := c.gitAccess(ctx, u, req.Folder); err != nil {
		return agentapi.GitFileContent{}, err
	}
	if err := c.filesAudit(ctx, u, req.Folder, "git_diff", map[string]any{"repo": req.Repo, "commit": req.Commit, "path": req.Path}); err != nil {
		return agentapi.GitFileContent{}, err
	}
	return c.Agent.GitFile(ctx, req)
}

// GitSave — tanlangan fayllarni commit qiliş: oldin auditga yoziladi.
func (c *Core) GitSave(ctx context.Context, u User, req agentapi.GitSaveRequest) (agentapi.GitSaved, error) {
	if err := c.gitAccess(ctx, u, req.Folder); err != nil {
		return agentapi.GitSaved{}, err
	}
	if err := c.filesAudit(ctx, u, req.Folder, "git_commit", map[string]any{"repo": req.Repo, "head": req.Head, "files": len(req.Paths)}); err != nil {
		return agentapi.GitSaved{}, err
	}
	return c.Agent.GitSave(ctx, req)
}

// GitPush — hozirgi branch ni origin ga: oldin auditga yoziladi.
func (c *Core) GitPush(ctx context.Context, u User, req agentapi.GitPushRequest) error {
	if err := c.gitAccess(ctx, u, req.Folder); err != nil {
		return err
	}
	if err := c.filesAudit(ctx, u, req.Folder, "git_push", map[string]any{"repo": req.Repo, "head": req.Head}); err != nil {
		return err
	}
	return c.Agent.GitPush(ctx, req)
}
