package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"
)

// Client — agentga unix socket orqali.
type Client struct {
	http *http.Client
}

// maxResponse — agent javobi çegarasi (log bölimlari 7 × 256 KiB, DB 1 MiB).
const maxResponse = 4 << 20

// NewClient — socket yöli bilan.
func NewClient(socket string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		MaxIdleConns:    8,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Client{http: &http.Client{Transport: tr}}
}

// Unavailable — agentga ulanib bölmadi: sababi bilan (owner nima qilişni bilsin).
func Unavailable(err error) *Failure {
	reason := "agent javob bermadi"
	switch {
	case errors.Is(err, syscall.ENOENT):
		reason = "agent socketi yöq: agent konteyneri işlamayapti yoki qayta işga tuşyapti"
	case errors.Is(err, syscall.ECONNREFUSED):
		reason = "agent socketi bor, lekin agent tinglamayapti (töxtagan)"
	case errors.Is(err, syscall.EACCES):
		reason = "agent socketiga ruxsat yöq"
	}
	return &Failure{Code: CodeAgentDown, Message: "Agent bilan aloqa yöq: " + reason + ". Owner: docker compose logs agent."}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://agent"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return &Failure{Code: CodeInternal, Message: "Vaqt tugadi — keyinroq qayta urinib köring."}
		}
		return Unavailable(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return err
	}
	if len(raw) > maxResponse {
		return errors.New("agent javobi juda katta")
	}
	if resp.StatusCode != http.StatusOK {
		var f Failure
		if json.Unmarshal(raw, &f) == nil && f.Message != "" {
			return &f
		}
		return fmt.Errorf("agent: HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) Folders(ctx context.Context) (FoldersResult, error) {
	var r FoldersResult
	return r, c.do(ctx, http.MethodGet, "/v1/folders", nil, &r)
}

func (c *Client) Info(ctx context.Context, folder string) (ProjectInfo, error) {
	var r ProjectInfo
	return r, c.do(ctx, http.MethodPost, "/v1/project/info", InfoRequest{Folder: folder}, &r)
}

func (c *Client) DB(ctx context.Context, req DBRequest) (DBResult, error) {
	var r DBResult
	return r, c.do(ctx, http.MethodPost, "/v1/db", req, &r)
}

func (c *Client) Apply(ctx context.Context, req ApplyRequest) (ApplyResult, error) {
	var r ApplyResult
	return r, c.do(ctx, http.MethodPost, "/v1/db/apply", req, &r)
}

func (c *Client) Logs(ctx context.Context, req LogsRequest) (LogsResult, error) {
	var r LogsResult
	return r, c.do(ctx, http.MethodPost, "/v1/logs", req, &r)
}

func (c *Client) DevStatus(ctx context.Context, req DevRequest) (DevStatus, error) {
	var r DevStatus
	return r, c.do(ctx, http.MethodPost, "/v1/dev/status", req, &r)
}

func (c *Client) DevStart(ctx context.Context, req DevRequest) (DevStatus, error) {
	var r DevStatus
	return r, c.do(ctx, http.MethodPost, "/v1/dev/start", req, &r)
}

func (c *Client) DevStop(ctx context.Context, req DevRequest) (DevStatus, error) {
	var r DevStatus
	return r, c.do(ctx, http.MethodPost, "/v1/dev/stop", req, &r)
}

func (c *Client) DevReset(ctx context.Context, req DevRequest) (DevStatus, error) {
	var r DevStatus
	return r, c.do(ctx, http.MethodPost, "/v1/dev/reset", req, &r)
}

func (c *Client) DevList(ctx context.Context) (DevList, error) {
	var r DevList
	return r, c.do(ctx, http.MethodGet, "/v1/dev/list", nil, &r)
}

func (c *Client) Scan(ctx context.Context, req ScanRequest) (ScanResult, error) {
	var r ScanResult
	return r, c.do(ctx, http.MethodPost, "/v1/server/scan", req, &r)
}

func (c *Client) Check(ctx context.Context, req ServerRequest) (CheckResult, error) {
	var r CheckResult
	return r, c.do(ctx, http.MethodPost, "/v1/server/check", req, &r)
}

func (c *Client) Scripts(ctx context.Context) (Scripts, error) {
	var r Scripts
	return r, c.do(ctx, http.MethodGet, "/v1/scripts", nil, &r)
}

// Script — bitta skript (nom ^[a-z0-9_]+\.sh$; tekşiruvni agent ham qiladi).
func (c *Client) Script(ctx context.Context, name string) (ScriptDetail, error) {
	var r ScriptDetail
	return r, c.do(ctx, http.MethodGet, "/v1/scripts/"+url.PathEscape(name), nil, &r)
}

func (c *Client) Health(ctx context.Context) (Health, error) {
	var r Health
	return r, c.do(ctx, http.MethodGet, "/v1/health", nil, &r)
}

// Ask — tahlilçi (bir neça daqiqa; çaqiruvçi ctx bilan çeklaydi).
func (c *Client) Ask(ctx context.Context, req AskRequest) (AskResult, error) {
	var r AskResult
	return r, c.do(ctx, http.MethodPost, "/v1/ask", req, &r)
}

// AskFiles — .slensignore tekşiruvi.
func (c *Client) AskFiles(ctx context.Context, req AskFilesRequest) (AskFilesResult, error) {
	var r AskFilesResult
	return r, c.do(ctx, http.MethodPost, "/v1/ask/files", req, &r)
}

// PythonStart — python_run işini fonda boşlaydi (id darhol qaytadi).
func (c *Client) PythonStart(ctx context.Context, req PythonRequest) (PythonStarted, error) {
	var r PythonStarted
	return r, c.do(ctx, http.MethodPost, "/v1/python/start", req, &r)
}

// PythonStatus — işlar holati.
func (c *Client) PythonStatus(ctx context.Context, ids []string) (PythonStatuses, error) {
	var r PythonStatuses
	return r, c.do(ctx, http.MethodPost, "/v1/python/status", PythonStatusRequest{IDs: ids}, &r)
}

// PythonLog — töliq log bölagi.
func (c *Client) PythonLog(ctx context.Context, req PythonLogRequest) (PythonLog, error) {
	var r PythonLog
	return r, c.do(ctx, http.MethodPost, "/v1/python/log", req, &r)
}

// PythonKill — işni töxtatiş (tugagan bölsa — heç narsa).
func (c *Client) PythonKill(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/v1/python/kill", PythonJobRequest{ID: id}, nil)
}

// GitChanges — commit qilinmagan özgarişlar va oxirgi commitlar.
func (c *Client) GitChanges(ctx context.Context, req GitChangesRequest) (GitChanges, error) {
	var r GitChanges
	return r, c.do(ctx, http.MethodPost, "/v1/git/changes", req, &r)
}

// GitCommit — commit fayllari.
func (c *Client) GitCommit(ctx context.Context, req GitCommitRequest) (GitCommitFiles, error) {
	var r GitCommitFiles
	return r, c.do(ctx, http.MethodPost, "/v1/git/commit", req, &r)
}

// GitFile — bitta faylning ikki tomoni.
func (c *Client) GitFile(ctx context.Context, req GitFileRequest) (GitFileContent, error) {
	var r GitFileContent
	return r, c.do(ctx, http.MethodPost, "/v1/git/file", req, &r)
}

// GitSave — tanlangan fayllarni commit qiliş.
func (c *Client) GitSave(ctx context.Context, req GitSaveRequest) (GitSaved, error) {
	var r GitSaved
	return r, c.do(ctx, http.MethodPost, "/v1/git/save", req, &r)
}

// GitPush — hozirgi branch ni origin ga.
func (c *Client) GitPush(ctx context.Context, req GitPushRequest) error {
	return c.do(ctx, http.MethodPost, "/v1/git/push", req, nil)
}
