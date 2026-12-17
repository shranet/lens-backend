package files

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Client — backend dan files servisiga (unix socket).
type Client struct {
	http *http.Client
}

const maxJSON = 16 << 20

// NewClient — socket yöli bilan.
func NewClient(socket string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Client{http: &http.Client{Transport: tr}}
}

var errDown = &Error{Status: http.StatusServiceUnavailable, Code: "files_down",
	Message: "Fayllar servisi javob bermadi. Owner: docker compose logs files."}

// RawFile — oqim (Body ni çaqiruvçi yopadi).
type RawFile struct {
	Body  io.ReadCloser
	Size  int64
	Kind  string
	MIME  string
	MTime string
}

func (c *Client) send(ctx context.Context, method, op string, q url.Values, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://files/"+op+"?"+q.Encode(), body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, &Error{Status: http.StatusGatewayTimeout, Code: "timeout", Message: "Vaqt tugadi — qayta urinib köring."}
		}
		return nil, errDown
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		var fe Error
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if json.Unmarshal(raw, &fe) == nil && fe.Message != "" {
			fe.Status = resp.StatusCode
			return nil, &fe
		}
		return nil, fmt.Errorf("files: HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (c *Client) call(ctx context.Context, method, op string, q url.Values, body io.Reader, out any) error {
	resp, err := c.send(ctx, method, op, q, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(out)
}

func pq(project, path string) url.Values { return url.Values{"project": {project}, "path": {path}} }

// List — papka va proyekt hajmi.
func (c *Client) List(ctx context.Context, project, path string) (ListResult, error) {
	var out ListResult
	return out, c.call(ctx, http.MethodGet, "list", pq(project, path), nil, &out)
}

// Raw — fayl oqimi.
func (c *Client) Raw(ctx context.Context, project, path string) (*RawFile, error) {
	resp, err := c.send(ctx, http.MethodGet, "raw", pq(project, path), nil)
	if err != nil {
		return nil, err
	}
	return &RawFile{Body: resp.Body, Size: resp.ContentLength, Kind: resp.Header.Get("X-File-Kind"),
		MIME: resp.Header.Get("X-File-Mime"), MTime: resp.Header.Get("Last-Modified")}, nil
}

// Text — ajratilgan matn bölagi.
func (c *Client) Text(ctx context.Context, project, path string, offset, limit int) (TextResult, error) {
	q := pq(project, path)
	q.Set("offset", strconv.Itoa(offset))
	q.Set("limit", strconv.Itoa(limit))
	var out TextResult
	return out, c.call(ctx, http.MethodGet, "text", q, nil, &out)
}

// Image — rasm.
func (c *Client) Image(ctx context.Context, project, path string) (ImageResult, error) {
	var out ImageResult
	return out, c.call(ctx, http.MethodGet, "image", pq(project, path), nil, &out)
}

// Upload — bitta bölak.
func (c *Client) Upload(ctx context.Context, project, path string, offset, total int64, body io.Reader) (UploadResult, error) {
	q := pq(project, path)
	q.Set("offset", strconv.FormatInt(offset, 10))
	q.Set("total", strconv.FormatInt(total, 10))
	var out UploadResult
	return out, c.call(ctx, http.MethodPost, "upload", q, body, &out)
}

// Write — butun fayl (AI).
func (c *Client) Write(ctx context.Context, project, path string, body io.Reader) (string, error) {
	var out PathResult
	return out.Path, c.call(ctx, http.MethodPost, "write", pq(project, path), body, &out)
}

// Mkdir — yangi papka.
func (c *Client) Mkdir(ctx context.Context, project, path string) error {
	return c.call(ctx, http.MethodPost, "mkdir", pq(project, path), nil, &PathResult{})
}

// Rename — nom yoki joy.
func (c *Client) Rename(ctx context.Context, project, from, to string) error {
	q := url.Values{"project": {project}, "from": {from}, "to": {to}}
	return c.call(ctx, http.MethodPost, "rename", q, nil, &PathResult{})
}

// Delete — fayl yoki papka.
func (c *Client) Delete(ctx context.Context, project, path string) error {
	return c.call(ctx, http.MethodPost, "delete", pq(project, path), nil, &PathResult{})
}

// Health — servis tirikmi (panel «Tizim holati»).
func (c *Client) Health(ctx context.Context) error {
	resp, err := c.send(ctx, http.MethodGet, "healthz", url.Values{}, nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}
