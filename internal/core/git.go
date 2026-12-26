package core

import (
	"context"

	"github.com/shranet/lens-backend/internal/agentapi"
)

// Git özgarişlari (panel «Diff»): faqat öqiş, proyekt aʼzolari uçun (dev konteynerda ham şu fayllarni köradi).
// MCP orqali berilmaydi — kod AI ga bu yöl bilan çiqmaydi.

func (c *Core) gitAccess(ctx context.Context, u User, folder string) error {
	if _, err := c.Project(ctx, u, folder); err != nil {
		return err
	}
	if !c.gitRate.allow("u:" + u.Login) {
		return errLimit("10 daqiqada köpi bilan 300 ta diff sörovi — biroz kuting.")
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
