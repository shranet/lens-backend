package web_test

// MCP OAuth: metadata, 401 + WWW-Authenticate, DCR (faqat loopback), kod oqimi (PKCE), refresh rotatsiyasi, bekor qiliş.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func getJSON(t *testing.T, req *http.Request, out any) int {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	return resp.StatusCode
}

// mcpCall — /mcp ga tools/list; status va WWW-Authenticate.
func (e *env) mcpCall(token string) (int, string, string) {
	req, _ := http.NewRequest("POST", e.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("WWW-Authenticate"), string(raw)
}

func TestOAuthMetadata(t *testing.T) {
	e := setup(t)
	base := e.srv.URL
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		var prm struct {
			Resource             string   `json:"resource"`
			AuthorizationServers []string `json:"authorization_servers"`
			Bearer               []string `json:"bearer_methods_supported"`
			Scopes               []string `json:"scopes_supported"`
		}
		req, _ := http.NewRequest("GET", base+p, nil)
		if code := getJSON(t, req, &prm); code != 200 || prm.Resource != base+"/mcp" || len(prm.AuthorizationServers) != 1 ||
			prm.AuthorizationServers[0] != base || prm.Bearer[0] != "header" || prm.Scopes[0] != "mcp" {
			t.Fatalf("%s: %d %+v", p, code, prm)
		}
	}
	// Taşqi manzil: X-Forwarded-Proto (caddy zanjiri) va Host.
	req, _ := http.NewRequest("GET", base+"/.well-known/oauth-protected-resource", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Host = "long.uz"
	var prm map[string]any
	if getJSON(t, req, &prm); prm["resource"] != "https://long.uz/mcp" {
		t.Fatalf("https prm: %v", prm)
	}

	var as map[string]any
	req, _ = http.NewRequest("GET", base+"/.well-known/oauth-authorization-server", nil)
	if code := getJSON(t, req, &as); code != 200 {
		t.Fatalf("as meta: %d", code)
	}
	want := map[string]string{"issuer": base, "authorization_endpoint": base + "/oauth/authorize", "token_endpoint": base + "/oauth/token",
		"registration_endpoint": base + "/oauth/register", "revocation_endpoint": base + "/oauth/revoke"}
	for k, v := range want {
		if as[k] != v {
			t.Fatalf("%s = %v", k, as[k])
		}
	}
	if _, ok := as["jwks_uri"]; ok {
		t.Fatalf("bóş jwks_uri: %v", as)
	}
	raw, _ := json.Marshal(as)
	for _, s := range []string{`"code_challenge_methods_supported":["S256"]`, `"token_endpoint_auth_methods_supported":["none"]`,
		`"grant_types_supported":["authorization_code","refresh_token"]`, `"response_types_supported":["code"]`, `"scopes_supported":["mcp"]`} {
		if !strings.Contains(string(raw), s) {
			t.Fatalf("as meta: %s yóq: %s", s, raw)
		}
	}

	for _, tok := range []string{"", "slens_notogri"} {
		code, wa, _ := e.mcpCall(tok)
		if code != 401 || !strings.Contains(wa, `resource_metadata="`+base+`/.well-known/oauth-protected-resource"`) {
			t.Fatalf("/mcp %q: %d %q", tok, code, wa)
		}
	}
}

type oauthClient struct {
	e        *env
	id       string
	redirect string
}

func (e *env) register(t *testing.T, body map[string]any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", e.srv.URL+"/oauth/register", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	var out map[string]any
	code := getJSON(t, req, &out)
	return code, out
}

func (e *env) newClient(t *testing.T, redirect string) *oauthClient {
	t.Helper()
	code, out := e.register(t, map[string]any{"client_name": "Claude Code (slens)", "redirect_uris": []string{redirect},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": "none", "scope": "mcp", "client_uri": "https://claude.ai"})
	if code != 201 || out["client_id"] == nil {
		t.Fatalf("register: %d %v", code, out)
	}
	return &oauthClient{e: e, id: out["client_id"].(string), redirect: redirect}
}

func TestOAuthRegister(t *testing.T) {
	e := setup(t)
	n := 0
	for _, bad := range [][]string{{"https://evil.example/cb"}, {"http://localhost.evil.example/cb"}, {"http://user@localhost/cb"},
		{"http://localhost:1/cb#x"}, {"myapp://cb"}, {"http://10.0.0.1/cb"}, {}, {"http://localhost/cb", "https://evil.example/cb"}} {
		n++
		if code, out := e.register(t, map[string]any{"redirect_uris": bad}); code != 400 || out["error"] != "invalid_redirect_uri" {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
	}
	for _, bad := range [][]string{{"https://claude.ai/api/mcp/auth_callback/x"}, {"https://claude.ai.evil.example/api/mcp/auth_callback"},
		{"http://claude.ai/api/mcp/auth_callback"}, {"https://claude.ai/api/mcp/auth_callback?x=1"}} {
		n++
		if code, out := e.register(t, map[string]any{"redirect_uris": bad}); code != 400 || out["error"] != "invalid_redirect_uri" {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
	}
	// Maxfiy mijoz sóralsa ham — public ("none"), secret berilmaydi.
	n++
	if code, out := e.register(t, map[string]any{"redirect_uris": []string{"https://claude.ai/api/mcp/auth_callback", "https://claude.com/api/mcp/auth_callback"},
		"token_endpoint_auth_method": "client_secret_post", "client_name": "Claude"}); code != 201 || out["token_endpoint_auth_method"] != "none" || out["client_secret"] != nil {
		t.Fatalf("claude.ai: %d %v", code, out)
	}
	n++
	code, out := e.register(t, map[string]any{"redirect_uris": []string{"http://127.0.0.1:5555/callback", "http://[::1]:5555/callback"}})
	if code != 201 || !strings.HasPrefix(out["client_id"].(string), "slensc_") || out["token_endpoint_auth_method"] != "none" ||
		out["client_name"] != "MCP mijoz" || out["client_id_issued_at"] == nil || out["client_secret"] != nil {
		t.Fatalf("register: %d %v", code, out)
	}
	for ; n < 20; n++ {
		e.register(t, map[string]any{"redirect_uris": []string{"http://localhost/cb"}})
	}
	if code, _ := e.register(t, map[string]any{"redirect_uris": []string{"http://localhost/cb"}}); code != 429 {
		t.Fatalf("IP çeklovi: %d", code)
	}
}

func pkce() (verifier, challenge string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *oauthClient) params(challenge string) map[string]string {
	return map[string]string{"response_type": "code", "client_id": c.id, "redirect_uri": c.redirect, "code_challenge": challenge,
		"code_challenge_method": "S256", "state": "st-1", "scope": "mcp", "resource": c.e.srv.URL + "/mcp"}
}

// authorize — GET /oauth/authorize, Location qaytaradi.
func (c *oauthClient) authorize(t *testing.T, p map[string]string) string {
	t.Helper()
	q := url.Values{}
	for k, v := range p {
		q.Set(k, v)
	}
	resp, err := noRedirect().Get(c.e.srv.URL + "/oauth/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 302 {
		t.Fatalf("authorize: %d", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// approve — sessiya bilan rozilik; redirect URL dagi parametrlar.
func (c *oauthClient) approve(t *testing.T, user *client, p map[string]string, ok bool) url.Values {
	t.Helper()
	body := map[string]any{"approve": ok}
	for k, v := range p {
		body[k] = v
	}
	var out struct {
		Redirect string `json:"redirect"`
	}
	user.json("POST", "/api/oauth/approve", body, &out)
	u, err := url.Parse(out.Redirect)
	if err != nil || !strings.HasPrefix(out.Redirect, strings.Split(c.redirect, "?")[0]) {
		t.Fatalf("redirect: %q", out.Redirect)
	}
	return u.Query()
}

func (c *oauthClient) token(t *testing.T, form url.Values) (int, map[string]any) {
	t.Helper()
	if form.Get("client_id") == "" {
		form.Set("client_id", c.id)
	}
	resp, err := http.PostForm(c.e.srv.URL+"/oauth/token", form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control: %q", cc)
	}
	var out map[string]any
	raw, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return resp.StatusCode, out
}

// grant — tóliq oqim: rozilik → kod → token.
func (c *oauthClient) grant(t *testing.T, user *client) (access, refresh string) {
	t.Helper()
	v, ch := pkce()
	q := c.approve(t, user, c.params(ch), true)
	code, out := c.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "code_verifier": {v},
		"redirect_uri": {c.redirect}, "resource": {c.e.srv.URL + "/mcp"}})
	if code != 200 || out["token_type"] != "Bearer" || out["expires_in"] != float64(3600) || out["scope"] != "mcp" {
		t.Fatalf("token: %d %v", code, out)
	}
	return out["access_token"].(string), out["refresh_token"].(string)
}

func (c *oauthClient) refresh(t *testing.T, rt string) (int, map[string]any) {
	t.Helper()
	return c.token(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}})
}

func TestOAuthFlow(t *testing.T) {
	e := setup(t)
	ali := e.login("ali")
	c := e.newClient(t, "http://127.0.0.1:33333/callback")
	_, ch := pkce()

	// /oauth/authorize: tóǵri — SPA rozilik sahifasiga; loopback da boşqa port ham (RFC 8252).
	p := c.params(ch)
	if loc := c.authorize(t, p); !strings.HasPrefix(loc, "/authorize?") || !strings.Contains(loc, "client_id="+c.id) {
		t.Fatalf("authorize: %q", loc)
	}
	p2 := c.params(ch)
	p2["redirect_uri"] = "http://127.0.0.1:44444/callback"
	if loc := c.authorize(t, p2); !strings.HasPrefix(loc, "/authorize?") {
		t.Fatalf("boşqa port: %q", loc)
	}
	// Róyxatda yóq redirect yoki mijoz — heç qaçon unga yuborilmaydi (sahifa xato kórsatadi).
	for _, bad := range []map[string]string{{"redirect_uri": "http://evil.example/cb"}, {"redirect_uri": "http://127.0.0.1:33333/boşqa"},
		{"client_id": "slensc_yoq"}} {
		pb := c.params(ch)
		for k, v := range bad {
			pb[k] = v
		}
		if loc := c.authorize(t, pb); !strings.HasPrefix(loc, "/authorize?") {
			t.Fatalf("%v: %q", bad, loc)
		}
		body := map[string]any{}
		for k, v := range pb {
			body[k] = v
		}
		if code, raw := ali.do("POST", "/api/oauth/check", body); code != 400 {
			t.Fatalf("check %v: %d %s", bad, code, raw)
		}
		body["approve"] = true
		if code, raw := ali.do("POST", "/api/oauth/approve", body); code != 400 || strings.Contains(raw, "code=") {
			t.Fatalf("approve %v: %d %s", bad, code, raw)
		}
	}
	// Mijozga qaytariladigan xatolar: PKCE yóq/plain, boşqa resource, boşqa scope.
	for k, v := range map[string]string{"code_challenge_method": "plain", "code_challenge": "", "resource": "https://evil.example/mcp",
		"scope": "admin", "response_type": "token"} {
		pb := c.params(ch)
		pb[k] = v
		loc := c.authorize(t, pb)
		u, _ := url.Parse(loc)
		if !strings.HasPrefix(loc, c.redirect+"?") || u.Query().Get("error") == "" || u.Query().Get("state") != "st-1" {
			t.Fatalf("%s=%s: %q", k, v, loc)
		}
	}

	// Rozilik: sessiya va CSRF şart.
	body := map[string]any{"approve": true}
	for k, v := range p {
		body[k] = v
	}
	if code, _ := e.client().do("POST", "/api/oauth/approve", body); code != 401 {
		t.Fatalf("sessiyasiz approve: %d", code)
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/oauth/approve", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "text/plain")
	if resp, err := ali.c.Do(req); err != nil || resp.StatusCode != 403 {
		t.Fatalf("CSRF content-type: %v %v", resp.StatusCode, err)
	}
	req, _ = http.NewRequest("POST", e.srv.URL+"/api/oauth/approve", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	if resp, err := ali.c.Do(req); err != nil || resp.StatusCode != 403 {
		t.Fatalf("CSRF origin: %v %v", resp.StatusCode, err)
	}
	var chk map[string]any
	checkBody := map[string]any{}
	for k, v := range p {
		checkBody[k] = v
	}
	ali.json("POST", "/api/oauth/check", checkBody, &chk)
	if chk["client_name"] != "Claude Code (slens)" {
		t.Fatalf("check: %v", chk)
	}
	if q := c.approve(t, ali, p, false); q.Get("error") != "access_denied" || q.Get("state") != "st-1" || q.Get("code") != "" {
		t.Fatalf("rad: %v", q)
	}

	// PKCE: notóǵri verifier — rad, kod yóqoladi (tóǵri verifier bilan ham endi işlamaydi).
	v, ch := pkce()
	q := c.approve(t, ali, c.params(ch), true)
	if q.Get("state") != "st-1" || q.Get("code") == "" {
		t.Fatalf("approve: %v", q)
	}
	wrong, _ := pkce()
	exch := func(code, verifier string) (int, map[string]any) {
		return c.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {c.redirect}})
	}
	if code, out := exch(q.Get("code"), wrong); code != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("notóǵri verifier: %d %v", code, out)
	}
	if code, out := exch(q.Get("code"), v); code != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("kuygan kod: %d %v", code, out)
	}
	// Boşqa redirect_uri yoki client_id — rad.
	v, ch = pkce()
	q = c.approve(t, ali, c.params(ch), true)
	if code, out := c.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "code_verifier": {v},
		"redirect_uri": {"http://127.0.0.1:1/callback"}}); code != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("boşqa redirect: %d %v", code, out)
	}
	other := e.newClient(t, "http://localhost:7777/callback")
	v, ch = pkce()
	q = c.approve(t, ali, c.params(ch), true)
	if code, out := other.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "code_verifier": {v},
		"redirect_uri": {c.redirect}}); code != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("boşqa mijoz: %d %v", code, out)
	}
	if code, out := c.token(t, url.Values{"grant_type": {"password"}}); code != 400 || out["error"] != "unsupported_grant_type" {
		t.Fatalf("grant_type: %d %v", code, out)
	}

	// Kod qayta işlatilsa — undan berilgan token bekor.
	v, ch = pkce()
	q = c.approve(t, ali, c.params(ch), true)
	code, out := exch(q.Get("code"), v)
	if code != 200 {
		t.Fatalf("token: %d %v", code, out)
	}
	at := out["access_token"].(string)
	if !strings.HasPrefix(at, "slens_") || !strings.HasPrefix(out["refresh_token"].(string), "slensr_") {
		t.Fatalf("token: %v", out)
	}
	if code, _, body := e.mcpCall(at); code != 200 || !strings.Contains(body, `"db_query"`) {
		t.Fatalf("mcp: %d %s", code, body)
	}
	if code, out := exch(q.Get("code"), v); code != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("kod qayta: %d %v", code, out)
	}
	if code, _, _ := e.mcpCall(at); code != 401 {
		t.Fatalf("kod qayta işlatilgandan keyin token işladi: %d", code)
	}

	// Refresh rotatsiyasi: eski access va refresh — yaroqsiz; eski refresh qayta kelsa — butun ruxsat bekor.
	at, rt := c.grant(t, ali)
	var toks []map[string]any
	ali.json("GET", "/api/me/tokens", nil, &toks)
	if len(toks) != 1 || toks[0]["oauth"] != true || toks[0]["name"] != "Claude Code (slens)" {
		t.Fatalf("tokenlar: %v", toks)
	}
	if code, _, _ := e.mcpCall(at); code != 200 {
		t.Fatalf("access: %d", code)
	}
	if code, out := other.refresh(t, rt); code != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("boşqa mijoz refresh: %d %v", code, out)
	}
	code, out = c.refresh(t, rt)
	if code != 200 || out["refresh_token"] == rt {
		t.Fatalf("refresh: %d %v", code, out)
	}
	at2, rt2 := out["access_token"].(string), out["refresh_token"].(string)
	if code, _, _ := e.mcpCall(at); code != 401 {
		t.Fatalf("eski access: %d", code)
	}
	if code, _, _ := e.mcpCall(at2); code != 200 {
		t.Fatalf("yangi access: %d", code)
	}
	if code, out := c.refresh(t, rt); code != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("eski refresh: %d %v", code, out)
	}
	if code, _, _ := e.mcpCall(at2); code != 401 {
		t.Fatalf("qayta işlatişdan keyin access: %d", code)
	}
	if code, _ := c.refresh(t, rt2); code != 400 {
		t.Fatalf("qayta işlatişdan keyin refresh: %d", code)
	}
	ali.json("GET", "/api/me/tokens", nil, &toks)
	if len(toks) != 0 {
		t.Fatalf("bekor qilingan ruxsat ró'yxatda: %v", toks)
	}

	// Profil dan bekor qiliş — access ham, refresh ham.
	at, rt = c.grant(t, ali)
	ali.json("GET", "/api/me/tokens", nil, &toks)
	ali.json("DELETE", "/api/me/tokens/"+itoa(int64(toks[0]["id"].(float64))), nil, nil)
	if code, _, _ := e.mcpCall(at); code != 401 {
		t.Fatalf("bekor qilingan access: %d", code)
	}
	if code, _ := c.refresh(t, rt); code != 400 {
		t.Fatalf("bekor qilingan refresh: %d", code)
	}

	// RFC 7009 revoke (refresh token bilan) — butun ruxsat.
	at, rt = c.grant(t, ali)
	resp, err := http.PostForm(e.srv.URL+"/oauth/revoke", url.Values{"token": {rt}, "client_id": {c.id}})
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("revoke: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if code, _, _ := e.mcpCall(at); code != 401 {
		t.Fatalf("revoke dan keyin access: %d", code)
	}

	// Bloklangan user: access va refresh işlamaydi (blokdan çiqarilsa ham).
	at, rt = c.grant(t, ali)
	admin := e.login("admin")
	var users []struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	admin.json("GET", "/api/admin/users", nil, &users)
	for _, u := range users {
		if u.Login == "ali" {
			admin.json("PATCH", "/api/admin/users/"+itoa(u.ID), map[string]any{"blocked": true}, nil)
			if code, _, _ := e.mcpCall(at); code != 401 {
				t.Fatalf("bloklangan access: %d", code)
			}
			if code, _ := c.refresh(t, rt); code != 400 {
				t.Fatalf("bloklangan refresh: %d", code)
			}
			admin.json("PATCH", "/api/admin/users/"+itoa(u.ID), map[string]any{"blocked": false}, nil)
			if code, _, _ := e.mcpCall(at); code != 401 {
				t.Fatalf("blokdan çiqqandan keyin eski access: %d", code)
			}
		}
	}

	// Şaxsiy token yaratiş yóq — faqat OAuth.
	vali := e.login("vali")
	if code, _ := vali.do("POST", "/api/me/tokens", map[string]string{"name": "noutbuk"}); code != 405 {
		t.Fatalf("şaxsiy token yaratiş: %d", code)
	}
}

// TestOAuthSDKClient — go-sdk ning óz OAuth mijozi (discovery → DCR → PKCE → token) bilan tóliq ulaniş: spetsifikatsiyaga
// mosligini mustaqil tekşiradi. "Brauzer" — /oauth/authorize → /authorize → /api/oauth/approve (ali sessiyasi).
func TestOAuthSDKClient(t *testing.T) {
	e := setup(t)
	ali := e.login("ali")
	const redirect = "http://127.0.0.1:43210/callback"
	fetch := func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		resp, err := noRedirect().Get(args.URL)
		if err != nil {
			return nil, err
		}
		resp.Body.Close()
		loc, err := url.Parse(resp.Header.Get("Location"))
		if err != nil || loc.Path != "/authorize" {
			return nil, fmt.Errorf("authorize: %d %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		body := map[string]any{"approve": true}
		for k := range loc.Query() {
			body[k] = loc.Query().Get(k)
		}
		var out struct {
			Redirect string `json:"redirect"`
		}
		ali.json("POST", "/api/oauth/approve", body, &out)
		u, err := url.Parse(out.Redirect)
		if err != nil {
			return nil, err
		}
		return &auth.AuthorizationResult{Code: u.Query().Get("code"), State: u.Query().Get("state")}, nil
	}
	h, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "sdk-test", RedirectURIs: []string{redirect}}},
		RedirectURL:              redirect,
		AuthorizationCodeFetcher: fetch,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cl := mcp.NewClient(&mcp.Implementation{Name: "sdk-test", Version: "1"}, nil)
	sess, err := cl.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: e.srv.URL + "/mcp", OAuthHandler: h}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	res, err := sess.ListTools(ctx, nil)
	if err != nil || len(res.Tools) != 15 {
		t.Fatalf("tools: %v %v", res, err)
	}
	var toks []map[string]any
	ali.json("GET", "/api/me/tokens", nil, &toks)
	if len(toks) != 1 || toks[0]["name"] != "sdk-test" || toks[0]["oauth"] != true || toks[0]["last_used_at"] == nil {
		t.Fatalf("tokenlar: %v", toks)
	}
}

// publicReq — PVDS orqali kelgan sórov (slens.long.uz, https).
func (e *env) publicReq(method, path, ctype, body string) *http.Request {
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	req.Host = "slens.long.uz"
	req.Header.Set("X-Forwarded-Proto", "https")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	return req
}

// TestOAuthPublic — claude.ai / Desktop / mobil connector PVDS orqali: metadata, DCR (claude.ai callback), authorize,
// rozilik, token, /mcp.
func TestOAuthPublic(t *testing.T) {
	e := setup(t)
	ali := e.login("ali")
	pub := "https://slens.long.uz"

	var prm map[string]any
	if code := getJSON(t, e.publicReq("GET", "/.well-known/oauth-protected-resource", "", ""), &prm); code != 200 ||
		prm["resource"] != pub+"/mcp" || prm["authorization_servers"].([]any)[0] != pub {
		t.Fatalf("prm: %d %v", code, prm)
	}
	var as map[string]any
	if getJSON(t, e.publicReq("GET", "/.well-known/oauth-authorization-server", "", ""), &as); as["issuer"] != pub ||
		as["authorization_endpoint"] != pub+"/oauth/authorize" || as["token_endpoint"] != pub+"/oauth/token" {
		t.Fatalf("as: %v", as)
	}
	resp, err := http.DefaultClient.Do(e.publicReq("POST", "/mcp", "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if wa := resp.Header.Get("WWW-Authenticate"); resp.StatusCode != 401 || !strings.Contains(wa, pub+"/.well-known/oauth-protected-resource") {
		t.Fatalf("/mcp: %d %q", resp.StatusCode, wa)
	}

	cb := "https://claude.ai/api/mcp/auth_callback"
	var reg map[string]any
	if code := getJSON(t, e.publicReq("POST", "/oauth/register", "application/json",
		`{"client_name":"Claude","redirect_uris":["`+cb+`"],"token_endpoint_auth_method":"none"}`), &reg); code != 201 {
		t.Fatalf("register: %d %v", code, reg)
	}
	c := &oauthClient{e: e, id: reg["client_id"].(string), redirect: cb}
	v, ch := pkce()
	p := c.params(ch)
	p["resource"] = pub + "/mcp"
	q := url.Values{}
	for k, val := range p {
		q.Set(k, val)
	}
	resp, err = noRedirect().Do(e.publicReq("GET", "/oauth/authorize?"+q.Encode(), "", ""))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc, _ := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != 302 || loc.Host != "" || loc.Path != "/authorize" || loc.Query().Get("resource") != pub+"/mcp" ||
		loc.Query().Get("client_id") != c.id {
		t.Fatalf("authorize: %d %v", resp.StatusCode, loc)
	}
	// Rozilik (óşa host da, sessiya bilan) — javob claude.ai callback i.
	ab := map[string]any{"approve": true}
	for k := range loc.Query() {
		ab[k] = loc.Query().Get(k)
	}
	raw, _ := json.Marshal(ab)
	var ar struct {
		Redirect string `json:"redirect"`
	}
	areq := e.publicReq("POST", "/api/oauth/approve", "application/json", string(raw))
	su, _ := url.Parse(e.srv.URL)
	for _, ck := range ali.c.Jar.Cookies(su) {
		areq.AddCookie(ck)
	}
	resp, err = http.DefaultClient.Do(areq)
	if err != nil {
		t.Fatal(err)
	}
	_ = json.NewDecoder(resp.Body).Decode(&ar)
	resp.Body.Close()
	ru, _ := url.Parse(ar.Redirect)
	got := ru.Query()
	if resp.StatusCode != 200 || !strings.HasPrefix(ar.Redirect, cb+"?") || got.Get("code") == "" || got.Get("state") != "st-1" {
		t.Fatalf("approve: %d %q", resp.StatusCode, ar.Redirect)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {got.Get("code")}, "code_verifier": {v}, "redirect_uri": {cb},
		"resource": {pub + "/mcp"}, "client_id": {c.id}}
	var tok map[string]any
	if code := getJSON(t, e.publicReq("POST", "/oauth/token", "application/x-www-form-urlencoded", form.Encode()), &tok); code != 200 {
		t.Fatalf("token: %d %v", code, tok)
	}
	if code, _, body := e.mcpCall(tok["access_token"].(string)); code != 200 || !strings.Contains(body, `"python_run"`) {
		t.Fatalf("mcp: %d %s", code, body)
	}

	// Loopback mijoz claude.ai callback ga, claude.ai mijozi boşqa callback ga yuborolmaydi (sahifada xato).
	lo := e.newClient(t, "http://127.0.0.1:5555/callback")
	for _, tc := range []struct {
		c   *oauthClient
		uri string
	}{{lo, cb}, {c, "https://claude.com/api/mcp/auth_callback"}} {
		pb := tc.c.params(ch)
		pb["redirect_uri"] = tc.uri
		body := map[string]any{"approve": true}
		for k, val := range pb {
			body[k] = val
		}
		if code, raw := ali.do("POST", "/api/oauth/approve", body); code != 400 || strings.Contains(raw, "code=") {
			t.Fatalf("%s: %d %s", tc.uri, code, raw)
		}
	}
	// Boşqa resource — rad (faqat óz /mcp).
	pb := c.params(ch)
	pb["resource"] = "https://evil.example/mcp"
	if q := c.approve(t, ali, pb, true); q.Get("error") != "invalid_target" {
		t.Fatalf("resource: %v", q)
	}
}
