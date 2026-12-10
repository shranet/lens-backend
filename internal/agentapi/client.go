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
	"time"
)

// Client — agentga unix socket orqali.
type Client struct {
	http *http.Client
}

// maxResponse — agent javobi chegarasi (log bólimlari 7 × 256 KiB, DB 1 MiB).
const maxResponse = 4 << 20

// NewClient — socket yóli bilan.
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

// ErrUnavailable — agent ishlamayapti (socket yóq).
var ErrUnavailable = &Failure{Code: CodeInternal, Message: "Agent ishlamayapti — owner ga ayting."}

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
			return &Failure{Code: CodeInternal, Message: "Vaqt tugadi — keyinroq qayta urinib kóring."}
		}
		return ErrUnavailable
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
