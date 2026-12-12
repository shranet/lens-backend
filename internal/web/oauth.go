package web

// MCP avtorizatsiyasi (MCP authorization spec): OAuth 2.1 + PKCE S256, RFC 9728 (protected resource metadata),
// RFC 8414 (AS metadata), RFC 7591 (dinamik róyxatdan ótiş, faqat public mijoz; redirect — loopback yoki Claude
// connector callback i), RFC 7009 (revoke). Claude Code: `claude mcp add --transport http slens <origin>/mcp` → /mcp →
// Authenticate; claude.ai / Desktop / mobil: Connectors → <public>/mcp.
//
// Oqim: /oauth/authorize parametrlarni tekşiradi va brauzerni SPA dagi /authorize sahifasiga yuboradi (kiriş va
// rozilik óşa yerda) → POST /api/oauth/approve bir martalik kod (60 s) beradi → mijoz /oauth/token da kodni PKCE
// bilan access (1 soat) va refresh (30 kun, rotatsiya) tokenga almaştiradi. Access token — oddiy slens_ token
// (mcp_tokens, client_id bilan): /mcp uni şaxsiy token kabi tekşiradi. Kod va tokenlar bazada faqat hash.

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/db"
)

const (
	oauthScope    = "mcp"
	codeTTL       = 60 * time.Second
	accessTTL     = time.Hour
	refreshTTL    = 30 * 24 * time.Hour
	refreshPrefix = "slensr_"
	clientPrefix  = "slensc_"
	maxForm       = 64 << 10
	defaultClient = "MCP mijoz"
)

// webRedirects — loopback dan taşqi yagona ruxsat etilgan redirect_uri lar: claude.ai, Claude Desktop va mobil ilova
// connectorlari (OAuth ni Anthropic serveri qiladi). Aynan şu satrlar; boşqa https manzil — rad.
var webRedirects = []string{"https://claude.ai/api/mcp/auth_callback", "https://claude.com/api/mcp/auth_callback"}

// Origins — taşqi manzillar. Public: MCP internetga çiqqan manzil (Tailscale Funnel: faqat /mcp, /oauth/*,
// /.well-known/*), bóş — yóq. Panel: Tailscale dagi panel — public manzildagi /oauth/authorize brauzerni kiriş va
// rozilik uçun şu yerga yuboradi (panel internetga çiqmaydi).
type Origins struct {
	Public string
	Panel  string
}

func (o Origins) isPublic(r *http.Request) bool {
	return o.Public != "" && r.Host == strings.TrimPrefix(strings.TrimPrefix(o.Public, "https://"), "http://")
}

// base — taşqi manzil: public host — aynan o.Public; aks holda sórovdan (X-Forwarded-Proto — caddy zanjiri, Host).
func (o Origins) base(r *http.Request) string {
	if o.isPublic(r) {
		return o.Public
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (o Origins) resource(r *http.Request) string { return o.base(r) + "/mcp" }

func (o Origins) resourceMetadata(r *http.Request) string {
	return o.base(r) + "/.well-known/oauth-protected-resource"
}

func (s *Server) routesOAuth(mux *http.ServeMux) {
	// GET va OPTIONS (CORS preflight) — SDK handleri; boşqa metodlar 405.
	mux.HandleFunc("/.well-known/oauth-protected-resource", s.protectedResource)
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", s.protectedResource)
	mux.HandleFunc("/.well-known/oauth-authorization-server", s.authServerMeta)
	mux.HandleFunc("POST /oauth/register", s.oauthRegister)
	mux.HandleFunc("GET /oauth/authorize", s.oauthAuthorize)
	mux.HandleFunc("POST /oauth/token", s.oauthToken)
	mux.HandleFunc("POST /oauth/revoke", s.oauthRevoke)
	mux.HandleFunc("POST /api/oauth/check", s.user(s.oauthCheck))
	mux.HandleFunc("POST /api/oauth/approve", s.user(s.oauthApprove))
}

func (s *Server) protectedResource(w http.ResponseWriter, r *http.Request) {
	auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               s.origins.resource(r),
		AuthorizationServers:   []string{s.origins.base(r)},
		BearerMethodsSupported: []string{"header"},
		ScopesSupported:        []string{oauthScope},
		ResourceName:           "slens",
	}).ServeHTTP(w, r)
}

// authServerMeta — RFC 8414. oauthex.AuthServerMeta da jwks_uri omitempty emas (bóş "" URL sifatida rad etilişi
// mumkin), şu sababli óz tuzilmamiz.
func (s *Server) authServerMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, MCP-Protocol-Version")
	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	b := s.origins.base(r)
	_ = writeJSON(w, map[string]any{
		"issuer":                                     b,
		"authorization_endpoint":                     b + "/oauth/authorize",
		"token_endpoint":                             b + "/oauth/token",
		"registration_endpoint":                      b + "/oauth/register",
		"revocation_endpoint":                        b + "/oauth/revoke",
		"response_types_supported":                   []string{"code"},
		"grant_types_supported":                      []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":           []string{"S256"},
		"token_endpoint_auth_methods_supported":      []string{"none"},
		"revocation_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                           []string{oauthScope},
	})
}

// oauthErr — RFC 6749 xato javobi ({error, error_description}).
func oauthErr(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": desc})
}

// --- redirect_uri ---

// loopbackRedirect — faqat http://localhost|127.0.0.1|[::1][:port]/yól (RFC 8252 7.3), userinfo va fragment siz.
func loopbackRedirect(raw string) (*url.URL, bool) {
	if raw == "" || len(raw) > 512 {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Opaque != "" || u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return nil, false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, false
		}
	}
	return u, true
}

// redirectValid — loopback yoki webRedirects dagi aynan bir manzil.
func redirectValid(raw string) bool {
	_, ok := loopbackRedirect(raw)
	return ok || slices.Contains(webRedirects, raw)
}

// redirectAllowed — róyxatdagi URI bilan aynan bir xil, yoki loopback da faqat port farq qiladi (RFC 8252 7.3:
// mijoz har safar boşqa bóş portni oladi).
func redirectAllowed(registered []string, got string) bool {
	if slices.Contains(webRedirects, got) {
		return slices.Contains(registered, got)
	}
	g, ok := loopbackRedirect(got)
	if !ok {
		return false
	}
	for _, r := range registered {
		if r == got {
			return true
		}
		ru, ok := loopbackRedirect(r)
		if ok && ru.Hostname() == g.Hostname() && ru.EscapedPath() == g.EscapedPath() && ru.RawQuery == g.RawQuery {
			return true
		}
	}
	return false
}

// withParams — redirect_uri ga parametrlar (bor sórov qatori saqlanadi).
func withParams(uri string, kv ...string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	q := u.Query()
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// --- dinamik róyxatdan ótiş (RFC 7591) ---

type registerIn struct {
	RedirectURIs  []string `json:"redirect_uris"`
	GrantTypes    []string `json:"grant_types"`
	ResponseTypes []string `json:"response_types"`
	ClientName    string   `json:"client_name"`
}

func (s *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	if !s.oauthReg.Allow(clientIP(r)) {
		oauthErr(w, http.StatusTooManyRequests, "rate_limited", "Too many registrations from this address; try again later.")
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		oauthErr(w, http.StatusBadRequest, "invalid_client_metadata", "Content-Type must be application/json.")
		return
	}
	var in registerIn
	// Nomaʼlum maydonlar (logo_uri, client_uri, scope ...) — eʼtiborsiz (RFC 7591: server óziga keragini oladi).
	if err := json.NewDecoder(io.LimitReader(r.Body, maxForm)).Decode(&in); err != nil {
		oauthErr(w, http.StatusBadRequest, "invalid_client_metadata", "Invalid JSON.")
		return
	}
	if len(in.RedirectURIs) < 1 || len(in.RedirectURIs) > 10 {
		oauthErr(w, http.StatusBadRequest, "invalid_redirect_uri", "1..10 redirect_uris required.")
		return
	}
	for _, u := range in.RedirectURIs {
		if !redirectValid(u) {
			oauthErr(w, http.StatusBadRequest, "invalid_redirect_uri",
				"Only loopback http redirect URIs (http://localhost, http://127.0.0.1, http://[::1]) and the Claude connector callback are allowed.")
			return
		}
	}
	// token_endpoint_auth_method: faqat public mijoz — sóralgan usul eʼtiborsiz, javobda "none" (RFC 7591 3.2.1: server
	// óz qiymatini qaytaradi; secret berilmaydi, PKCE majburiy).
	grants := in.GrantTypes
	if len(grants) == 0 {
		grants = []string{"authorization_code", "refresh_token"}
	}
	for _, g := range grants {
		if g != "authorization_code" && g != "refresh_token" {
			oauthErr(w, http.StatusBadRequest, "invalid_client_metadata", "Unsupported grant_type: "+g)
			return
		}
	}
	resp := in.ResponseTypes
	if len(resp) == 0 {
		resp = []string{"code"}
	}
	for _, t := range resp {
		if t != "code" {
			oauthErr(w, http.StatusBadRequest, "invalid_client_metadata", "Unsupported response_type: "+t)
			return
		}
	}
	name := strings.TrimSpace(in.ClientName)
	if name == "" {
		name = defaultClient
	}
	if utf8.RuneCountInString(name) > 100 || strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name) {
		oauthErr(w, http.StatusBadRequest, "invalid_client_metadata", "client_name: up to 100 printable characters.")
		return
	}
	id, _, err := core.NewToken(clientPrefix)
	if err != nil {
		s.log.Error("oauth register", "err", err)
		oauthErr(w, http.StatusInternalServerError, "server_error", "Internal error.")
		return
	}
	id = id[:len(clientPrefix)+22] // 128 bit yetarli (client_id maxfiy emas)
	ctx := r.Context()
	if err := s.core.Q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{ID: id, Name: name, RedirectUris: in.RedirectURIs}); err != nil {
		s.log.Error("oauth register", "err", err)
		oauthErr(w, http.StatusInternalServerError, "server_error", "Internal error.")
		return
	}
	_ = s.core.Q.DeleteUnusedOAuthClients(ctx)
	_ = s.core.Audit(ctx, core.User{Via: "oauth"}, "", "oauth_register", true, map[string]any{"client_id": id, "name": name, "ip": clientIP(r)})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"client_id":                  id,
		"client_id_issued_at":        time.Now().Unix(),
		"client_name":                name,
		"redirect_uris":              in.RedirectURIs,
		"token_endpoint_auth_method": "none",
		"grant_types":                grants,
		"response_types":             resp,
	})
}

// --- avtorizatsiya ---

type authRequest struct {
	ResponseType        string `json:"response_type"`
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	State               string `json:"state"`
	Scope               string `json:"scope"`
	Resource            string `json:"resource"`
}

var authParams = []string{"response_type", "client_id", "redirect_uri", "code_challenge", "code_challenge_method", "state", "scope", "resource"}

// authErr — redirect=false: mijoz yoki redirect_uri yaroqsiz, xato faqat sahifada (róyxatda yóq URI ga heç qaçon
// yuborilmaydi); redirect=true: xato mijozga redirect_uri orqali qaytariladi.
type authErr struct {
	redirect bool
	code     string
	desc     string
}

var pkceRe = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// grantedScope — bóş yoki "mcp" (offline_access — eʼtiborsiz: refresh baribir beriladi); boşqasi — xato.
func grantedScope(scope string) (string, bool) {
	for _, s := range strings.Fields(scope) {
		if s != oauthScope && s != "offline_access" {
			return "", false
		}
	}
	return oauthScope, true
}

// sameResource — bóş, şu sórov manzilidagi /mcp yoki public /mcp (public dagi authorize rozilik uçun panelga keladi).
func (o Origins) sameResource(r *http.Request, res string) bool {
	res = strings.TrimRight(res, "/")
	return res == "" || res == o.resource(r) || (o.Public != "" && res == o.Public+"/mcp")
}

func (s *Server) validateAuth(r *http.Request, a authRequest) (db.OauthClient, *authErr, error) {
	if a.ClientID == "" {
		return db.OauthClient{}, &authErr{code: "invalid_client", desc: "client_id yóq."}, nil
	}
	c, err := s.core.Q.GetOAuthClient(r.Context(), a.ClientID)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, &authErr{code: "invalid_client", desc: "Mijoz topilmadi — Claude Code da /mcp → slens → qayta Authenticate qiling."}, nil
	}
	if err != nil {
		return c, nil, err
	}
	if !redirectAllowed(c.RedirectUris, a.RedirectURI) {
		return c, &authErr{code: "invalid_redirect_uri", desc: "redirect_uri mijoz róyxatdan ótgan manzilga mos emas."}, nil
	}
	switch {
	case a.ResponseType != "code":
		return c, &authErr{redirect: true, code: "unsupported_response_type", desc: "response_type must be code"}, nil
	case a.CodeChallengeMethod != "S256":
		return c, &authErr{redirect: true, code: "invalid_request", desc: "PKCE with code_challenge_method=S256 is required"}, nil
	case !pkceRe.MatchString(a.CodeChallenge):
		return c, &authErr{redirect: true, code: "invalid_request", desc: "invalid code_challenge"}, nil
	case len(a.State) > 1024:
		return c, &authErr{redirect: true, code: "invalid_request", desc: "state too long"}, nil
	case !s.origins.sameResource(r, a.Resource):
		return c, &authErr{redirect: true, code: "invalid_target", desc: "unknown resource; expected " + s.origins.resource(r)}, nil
	}
	if _, ok := grantedScope(a.Scope); !ok {
		return c, &authErr{redirect: true, code: "invalid_scope", desc: "only scope \"mcp\" is supported"}, nil
	}
	return c, nil, nil
}

// oauthAuthorize — brauzer şu yerga keladi: xato mijozga qaytariladi (mumkin bólsa), aks holda SPA rozilik sahifasi.
func (s *Server) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var a authRequest
	dup := false
	for _, k := range authParams {
		dup = dup || len(q[k]) > 1
	}
	a = authRequest{ResponseType: q.Get("response_type"), ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"),
		CodeChallenge: q.Get("code_challenge"), CodeChallengeMethod: q.Get("code_challenge_method"), State: q.Get("state"),
		Scope: q.Get("scope"), Resource: q.Get("resource")}
	_, aerr, err := s.validateAuth(r, a)
	if err != nil {
		s.fail(w, err)
		return
	}
	if aerr == nil && dup {
		aerr = &authErr{redirect: true, code: "invalid_request", desc: "duplicate parameter"}
	}
	if aerr != nil && aerr.redirect {
		http.Redirect(w, r, withParams(a.RedirectURI, "error", aerr.code, "error_description", aerr.desc, "state", a.State), http.StatusFound)
		return
	}
	// Kiriş, rozilik va mijoz/redirect xatosi — SPA sahifasida (u /api/oauth/check bilan qayta tekşiradi). Public
	// manzildan — Tailscale dagi panelga; resource bóş bólsa public /mcp yoziladi (panel óz manzilini qóymasin).
	if s.origins.isPublic(r) {
		if a.Resource == "" {
			q.Set("resource", s.origins.resource(r))
		}
		http.Redirect(w, r, s.origins.Panel+"/authorize?"+q.Encode(), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/authorize?"+r.URL.RawQuery, http.StatusFound)
}

func (s *Server) oauthCheck(w http.ResponseWriter, r *http.Request, u core.User) error {
	var a authRequest
	if err := readJSON(r, &a); err != nil {
		return err
	}
	c, aerr, err := s.validateAuth(r, a)
	if err != nil {
		return err
	}
	if aerr != nil {
		return &core.Error{Status: http.StatusBadRequest, Code: aerr.code, Message: aerr.desc}
	}
	return writeJSON(w, map[string]any{"client_name": c.Name, "client_id": c.ID, "redirect_uri": a.RedirectURI})
}

func (s *Server) oauthApprove(w http.ResponseWriter, r *http.Request, u core.User) error {
	var in struct {
		authRequest
		Approve bool `json:"approve"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	a := in.authRequest
	c, aerr, err := s.validateAuth(r, a)
	if err != nil {
		return err
	}
	if aerr != nil && !aerr.redirect {
		return &core.Error{Status: http.StatusBadRequest, Code: aerr.code, Message: aerr.desc}
	}
	if aerr != nil {
		return writeJSON(w, map[string]string{"redirect": withParams(a.RedirectURI, "error", aerr.code, "error_description", aerr.desc, "state", a.State)})
	}
	detail := map[string]any{"client_id": c.ID, "client": c.Name}
	if !in.Approve {
		_ = s.core.Audit(r.Context(), u, "", "oauth_deny", true, detail)
		return writeJSON(w, map[string]string{"redirect": withParams(a.RedirectURI, "error", "access_denied", "state", a.State)})
	}
	code, hash, err := core.NewToken("")
	if err != nil {
		return err
	}
	res := a.Resource
	if res == "" {
		res = s.origins.resource(r)
	}
	scope, _ := grantedScope(a.Scope)
	if err := s.core.Q.CreateOAuthCode(r.Context(), db.CreateOAuthCodeParams{CodeHash: hash, ClientID: c.ID, UserID: u.ID,
		RedirectUri: a.RedirectURI, CodeChallenge: a.CodeChallenge, Resource: strings.TrimRight(res, "/"), Scope: scope,
		ExpiresAt: tsz(time.Now().Add(codeTTL))}); err != nil {
		return err
	}
	_ = s.core.Audit(r.Context(), u, "", "oauth_approve", true, detail)
	return writeJSON(w, map[string]string{"redirect": withParams(a.RedirectURI, "code", code, "state", a.State)})
}

// --- token ---

// tokenForm — application/x-www-form-urlencoded tana (faqat tana, URL parametrlari emas); takroriy parametr — xato.
func tokenForm(w http.ResponseWriter, r *http.Request) (url.Values, string, bool) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		oauthErr(w, http.StatusBadRequest, "invalid_request", "Content-Type must be application/x-www-form-urlencoded.")
		return nil, "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		oauthErr(w, http.StatusBadRequest, "invalid_request", "Invalid form body.")
		return nil, "", false
	}
	f := r.PostForm
	for k, v := range f {
		if len(v) > 1 {
			oauthErr(w, http.StatusBadRequest, "invalid_request", "Duplicate parameter: "+k)
			return nil, "", false
		}
	}
	clientID := f.Get("client_id")
	if user, _, ok := r.BasicAuth(); ok && clientID == "" {
		clientID, _ = url.QueryUnescape(user)
	}
	if clientID == "" {
		oauthErr(w, http.StatusUnauthorized, "invalid_client", "client_id is required.")
		return nil, "", false
	}
	return f, clientID, true
}

func (s *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	f, clientID, ok := tokenForm(w, r)
	if !ok {
		return
	}
	if sc := f.Get("scope"); sc != "" {
		if _, ok := grantedScope(sc); !ok {
			oauthErr(w, http.StatusBadRequest, "invalid_scope", "only scope \"mcp\" is supported")
			return
		}
	}
	var (
		tok  issued
		oerr *tokenErr
		err  error
	)
	switch f.Get("grant_type") {
	case "authorization_code":
		tok, oerr, err = s.exchangeCode(r, f, clientID)
	case "refresh_token":
		tok, oerr, err = s.refresh(r, f, clientID)
	default:
		oauthErr(w, http.StatusBadRequest, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token")
		return
	}
	if err != nil {
		s.log.Error("oauth token", "err", err)
		oauthErr(w, http.StatusInternalServerError, "server_error", "Internal error.")
		return
	}
	if oerr != nil {
		oauthErr(w, http.StatusBadRequest, oerr.code, oerr.desc)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	_ = s.core.Q.DeleteOldOAuthCodes(ctx)
	_ = s.core.Q.DeleteOldOAuthRefresh(ctx)
	w.Header().Set("Pragma", "no-cache")
	_ = writeJSON(w, map[string]any{"access_token": tok.access, "token_type": "Bearer", "expires_in": int(accessTTL / time.Second),
		"refresh_token": tok.refresh, "scope": oauthScope})
}

type issued struct{ access, refresh string }

type tokenErr struct{ code, desc string }

func invalidGrant(desc string) *tokenErr { return &tokenErr{code: "invalid_grant", desc: desc} }

func pkceOK(verifier, challenge string) bool {
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

// newPair — yangi access va refresh tokenlar (hashlari bilan).
func newPair() (access, refresh string, ah, rh []byte, err error) {
	if access, ah, err = core.NewToken(TokenPrefix); err != nil {
		return
	}
	refresh, rh, err = core.NewToken(refreshPrefix)
	return
}

func truncName(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// exchangeCode — authorization_code: kod bir martalik (har qanday uriniş uni yóqotadi), qayta kelsa undan berilgan
// ruxsat bekor qilinadi; PKCE S256, client_id va redirect_uri kod bilan bir xil bólişi şart.
func (s *Server) exchangeCode(r *http.Request, f url.Values, clientID string) (issued, *tokenErr, error) {
	code, verifier, redirect := f.Get("code"), f.Get("code_verifier"), f.Get("redirect_uri")
	if code == "" || verifier == "" || redirect == "" {
		return issued{}, &tokenErr{code: "invalid_request", desc: "code, code_verifier and redirect_uri are required"}, nil
	}
	ctx := r.Context()
	tx, err := s.core.Pool.Begin(ctx)
	if err != nil {
		return issued{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.core.Q.WithTx(tx)
	hash := core.HashToken(code)
	c, err := q.GetOAuthCodeForUpdate(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return issued{}, invalidGrant("invalid authorization code"), nil
	}
	if err != nil {
		return issued{}, nil, err
	}
	if c.UsedAt.Valid {
		if c.TokenID.Valid {
			if err := q.RevokeTokenByID(ctx, c.TokenID.Int64); err != nil {
				return issued{}, nil, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return issued{}, nil, err
		}
		_ = s.core.Audit(ctx, core.User{ID: c.UserID, Via: "oauth"}, "", "oauth_code_reuse", false, map[string]any{"client_id": c.ClientID})
		return issued{}, invalidGrant("authorization code already used; tokens issued from it are revoked"), nil
	}
	if err := q.UseOAuthCode(ctx, db.UseOAuthCodeParams{CodeHash: hash}); err != nil {
		return issued{}, nil, err
	}
	fail := func(desc string) (issued, *tokenErr, error) {
		if err := tx.Commit(ctx); err != nil {
			return issued{}, nil, err
		}
		return issued{}, invalidGrant(desc), nil
	}
	switch {
	case !c.ExpiresAt.Valid || time.Now().After(c.ExpiresAt.Time):
		return fail("authorization code expired")
	case c.ClientID != clientID:
		return fail("client_id does not match the authorization code")
	case c.RedirectUri != redirect:
		return fail("redirect_uri does not match the authorization request")
	case f.Get("resource") != "" && strings.TrimRight(f.Get("resource"), "/") != c.Resource:
		return fail("resource does not match the authorization request")
	case !pkceRe.MatchString(verifier) || !pkceOK(verifier, c.CodeChallenge):
		return fail("PKCE verification failed")
	}
	user, err := q.GetUser(ctx, c.UserID)
	if err != nil {
		return issued{}, nil, err
	}
	if user.BlockedAt.Valid {
		return fail("user is blocked")
	}
	client, err := q.GetOAuthClient(ctx, c.ClientID)
	if err != nil {
		return issued{}, nil, err
	}
	access, refresh, ah, rh, err := newPair()
	if err != nil {
		return issued{}, nil, err
	}
	now := time.Now()
	id, err := q.CreateOAuthToken(ctx, db.CreateOAuthTokenParams{UserID: c.UserID, Name: truncName(client.Name, 60),
		Prefix: access[:len(TokenPrefix)+4], TokenHash: ah, ClientID: pgtype.Text{String: c.ClientID, Valid: true},
		Resource: pgtype.Text{String: c.Resource, Valid: true}, ExpiresAt: tsz(now.Add(accessTTL))})
	if err != nil {
		return issued{}, nil, err
	}
	if err := q.CreateOAuthRefresh(ctx, db.CreateOAuthRefreshParams{TokenHash: rh, TokenID: id, ExpiresAt: tsz(now.Add(refreshTTL))}); err != nil {
		return issued{}, nil, err
	}
	if err := q.UseOAuthCode(ctx, db.UseOAuthCodeParams{CodeHash: hash, TokenID: pgtype.Int8{Int64: id, Valid: true}}); err != nil {
		return issued{}, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return issued{}, nil, err
	}
	_ = s.core.Audit(ctx, core.User{ID: user.ID, Login: user.Login, Via: "oauth"}, "", "oauth_token", true,
		map[string]any{"token_id": id, "client_id": c.ClientID, "client": client.Name})
	return issued{access: access, refresh: refresh}, nil, nil
}

// refresh — rotatsiya: eski refresh token işlatilgan deb belgilanadi; u qayta kelsa — butun ruxsat bekor qilinadi.
func (s *Server) refresh(r *http.Request, f url.Values, clientID string) (issued, *tokenErr, error) {
	rt := f.Get("refresh_token")
	if rt == "" {
		return issued{}, &tokenErr{code: "invalid_request", desc: "refresh_token is required"}, nil
	}
	ctx := r.Context()
	tx, err := s.core.Pool.Begin(ctx)
	if err != nil {
		return issued{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.core.Q.WithTx(tx)
	hash := core.HashToken(rt)
	row, err := q.GetOAuthRefreshForUpdate(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return issued{}, invalidGrant("invalid refresh token"), nil
	}
	if err != nil {
		return issued{}, nil, err
	}
	// Boşqa mijoz — tokenga tegmaymiz (egasining keyingi refresh i "qayta işlatiş" bólib qolmasin).
	if row.ClientID.String != clientID {
		return issued{}, invalidGrant("refresh token was issued to another client"), nil
	}
	if row.UsedAt.Valid {
		if err := q.RevokeTokenByID(ctx, row.TokenID); err != nil {
			return issued{}, nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return issued{}, nil, err
		}
		_ = s.core.Audit(ctx, core.User{ID: row.UserID, Via: "oauth"}, "", "oauth_refresh_reuse", false,
			map[string]any{"token_id": row.TokenID, "client_id": clientID})
		return issued{}, invalidGrant("refresh token already used; the grant is revoked"), nil
	}
	if err := q.UseOAuthRefresh(ctx, hash); err != nil {
		return issued{}, nil, err
	}
	var desc string
	switch {
	case time.Now().After(row.ExpiresAt.Time):
		desc = "refresh token expired"
	case row.RevokedAt.Valid:
		desc = "grant revoked"
	case row.BlockedAt.Valid:
		desc = "user is blocked"
	case f.Get("resource") != "" && strings.TrimRight(f.Get("resource"), "/") != row.Resource.String:
		desc = "resource does not match the grant"
	}
	if desc != "" {
		if err := tx.Commit(ctx); err != nil {
			return issued{}, nil, err
		}
		return issued{}, invalidGrant(desc), nil
	}
	access, refresh, ah, rh, err := newPair()
	if err != nil {
		return issued{}, nil, err
	}
	now := time.Now()
	if err := q.RotateOAuthToken(ctx, db.RotateOAuthTokenParams{ID: row.TokenID, Prefix: access[:len(TokenPrefix)+4], TokenHash: ah,
		ExpiresAt: tsz(now.Add(accessTTL))}); err != nil {
		return issued{}, nil, err
	}
	if err := q.CreateOAuthRefresh(ctx, db.CreateOAuthRefreshParams{TokenHash: rh, TokenID: row.TokenID, ExpiresAt: tsz(now.Add(refreshTTL))}); err != nil {
		return issued{}, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return issued{}, nil, err
	}
	return issued{access: access, refresh: refresh}, nil, nil
}

// oauthRevoke — RFC 7009: access yoki refresh token (şu mijozniki) — butun ruxsat bekor; nomaʼlum token ham 200.
func (s *Server) oauthRevoke(w http.ResponseWriter, r *http.Request) {
	f, clientID, ok := tokenForm(w, r)
	if !ok {
		return
	}
	token := f.Get("token")
	if token == "" {
		oauthErr(w, http.StatusBadRequest, "invalid_request", "token is required")
		return
	}
	ctx := r.Context()
	var id int64
	switch {
	case strings.HasPrefix(token, refreshPrefix):
		row, err := s.core.Q.GetOAuthRefreshForUpdate(ctx, core.HashToken(token))
		if err == nil && row.ClientID.String == clientID {
			id = row.TokenID
		}
	case strings.HasPrefix(token, TokenPrefix):
		row, err := s.core.Q.GetOAuthAccessToken(ctx, core.HashToken(token))
		if err == nil && row.ClientID.String == clientID {
			id = row.ID
		}
	}
	if id != 0 {
		if err := s.core.Q.RevokeTokenByID(ctx, id); err != nil {
			s.log.Error("oauth revoke", "err", err)
			oauthErr(w, http.StatusInternalServerError, "server_error", "Internal error.")
			return
		}
		_ = s.core.Audit(ctx, core.User{Via: "oauth"}, "", "oauth_revoke", true, map[string]any{"token_id": id, "client_id": clientID})
	}
	_ = writeJSON(w, map[string]bool{"ok": true})
}
