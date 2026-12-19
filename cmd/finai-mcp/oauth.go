package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/agnathor/finances-go/internal/interfaces/api/dto"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type oauthClient struct {
	ID           string
	RedirectURIs []string
}
type authRequest struct {
	ClientID, RedirectURI, State, Challenge string
	Created                                 time.Time
}
type authCode struct {
	authRequest
	Tokens dto.AuthResponse
	Used   bool
}
type oauthStore struct {
	sync.Mutex
	clients     map[string]oauthClient
	requests    map[string]authRequest
	codes       map[string]*authCode
	clientsFile string
}

func newOAuthStore() *oauthStore {
	path := os.Getenv("FINAI_OAUTH_CLIENTS_FILE")
	if path == "" {
		path = "data/oauth_clients.json"
	}
	s := &oauthStore{clients: map[string]oauthClient{}, requests: map[string]authRequest{}, codes: map[string]*authCode{}, clientsFile: path}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &s.clients)
	}
	return s
}
func (s *oauthStore) saveClients() {
	_ = os.MkdirAll(filepath.Dir(s.clientsFile), 0700)
	raw, _ := json.Marshal(s.clients)
	tmp := s.clientsFile + ".tmp"
	if os.WriteFile(tmp, raw, 0600) == nil {
		_ = os.Rename(tmp, s.clientsFile)
	}
}
func randomString(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func validPKCE(v, c string) bool {
	h := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(h[:]) == c
}
func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v || loopbackRedirectMatch(x, v) {
			return true
		}
	}
	return false
}

func loopbackRedirectMatch(registered, requested string) bool {
	a, errA := url.Parse(registered)
	b, errB := url.Parse(requested)
	if errA != nil || errB != nil || a.Scheme != "http" || b.Scheme != "http" || a.Path != b.Path || a.RawQuery != b.RawQuery {
		return false
	}
	isLoopback := func(host string) bool { return host == "localhost" || host == "127.0.0.1" || host == "[::1]" }
	return isLoopback(a.Hostname()) && isLoopback(b.Hostname())
}
func (s *oauthStore) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RedirectURIs []string `json:"redirect_uris"`
		ClientName   string   `json:"client_name"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.RedirectURIs) == 0 {
		http.Error(w, "invalid_client_metadata", 400)
		return
	}
	id := randomString(18)
	s.Lock()
	s.clients[id] = oauthClient{id, in.RedirectURIs}
	s.saveClients()
	s.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"client_id": id, "client_name": in.ClientName, "redirect_uris": in.RedirectURIs, "grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}, "token_endpoint_auth_method": "none"})
}
func (s *oauthStore) authorize(w http.ResponseWriter, r *http.Request, apiURL string) {
	q := r.URL.Query()
	req := authRequest{q.Get("client_id"), q.Get("redirect_uri"), q.Get("state"), q.Get("code_challenge"), time.Now()}
	s.Lock()
	client, ok := s.clients[req.ClientID]
	s.Unlock()
	if !ok || req.Challenge == "" || !contains(client.RedirectURIs, req.RedirectURI) {
		http.Error(w, "invalid_request", 400)
		return
	}
	if r.Method == http.MethodGet {
		s.Lock()
		id := randomString(12)
		s.requests[id] = req
		s.Unlock()
		t := template.Must(template.New("login").Parse(`<!doctype html><html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Conectar Finai</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px;background:#f5f7fb;color:#14213d;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}.card{width:min(440px,100%);background:white;border:1px solid #e3e8f1;border-radius:24px;padding:32px;box-shadow:0 18px 50px #14213d1a}h1{text-align:center;font-size:26px;margin:0 0 10px}p{text-align:center;color:#687892;line-height:1.5}.brand{text-align:center;font-weight:700;font-size:22px;margin-bottom:22px}.mark{display:inline-grid;place-items:center;width:38px;height:38px;border-radius:12px;background:#173f3a;color:white;margin-right:8px}.app,.permissions{background:#f6f8fb;border-radius:12px;padding:14px;margin:20px 0}.app strong{display:block}.app small{color:#687892}label{display:block;font-size:13px;font-weight:650;margin:16px 0 7px}input{width:100%;box-sizing:border-box;border:1px solid #d7dfeb;border-radius:11px;padding:12px;font:inherit}.actions{display:flex;flex-direction:row-reverse;gap:10px;margin-top:4px}button{flex:1;padding:12px;border-radius:11px;font-weight:650;cursor:pointer}button[value=cancel]{background:white;border:1px solid #d7dfeb}button[value=allow]{background:#173f3a;color:white;border:1px solid #173f3a}.permissions{font-size:13px;color:#687892;line-height:1.8}</style></head><body><main class="card"><div class="brand"><span class="mark">F</span>Finai</div><h1>Conectar una aplicación</h1><p>Autoriza el acceso seguro de tu asistente de IA.</p><div class="app"><strong>Asistente de IA</strong><small>Solicitud de conexión MCP</small></div><form method="post"><input type="hidden" name="request" value="{{.Request}}"><label>Correo electrónico</label><input name="email" type="email" autocomplete="email" required><label>Contraseña</label><input name="password" type="password" autocomplete="current-password" required><div class="permissions">✓ Consultar cuentas, categorías y movimientos<br>✓ Crear movimientos y generar reportes<br>✓ Acceso limitado a tu usuario</div><div class="actions"><button type="submit" name="decision" value="allow">Autorizar conexión</button><button type="submit" name="decision" value="cancel">Cancelar</button></div></form></main></body></html>`))
		_ = t.Execute(w, map[string]string{"Request": id})
		return
	}
	if r.ParseForm() != nil || r.Form.Get("decision") != "allow" {
		redirectError(w, r, req, "access_denied")
		return
	}
	id := r.Form.Get("request")
	s.Lock()
	saved, ok := s.requests[id]
	delete(s.requests, id)
	s.Unlock()
	if !ok || time.Since(saved.Created) > 5*time.Minute {
		http.Error(w, "expired_request", 400)
		return
	}
	api, e := newAPI(apiURL, "placeholder@example.invalid", "placeholder")
	if e != nil {
		http.Error(w, "server_error", 500)
		return
	}
	tokens, e := api.loginDirect(r.Context(), r.Form.Get("email"), r.Form.Get("password"))
	if e != nil {
		var apiErr apiError
		if errors.As(e, &apiErr) && apiErr.status == http.StatusUnauthorized {
			http.Error(w, "invalid_credentials", http.StatusUnauthorized)
			return
		}
		// Do not expose upstream details or credentials in the browser. A
		// non-401 response indicates deployment/API configuration, not a bad
		// password.
		http.Error(w, "server_error", http.StatusBadGateway)
		return
	}
	code := randomString(32)
	s.Lock()
	s.codes[code] = &authCode{authRequest: saved, Tokens: tokens}
	s.Unlock()
	u, _ := url.Parse(saved.RedirectURI)
	v := u.Query()
	v.Set("code", code)
	if saved.State != "" {
		v.Set("state", saved.State)
	}
	u.RawQuery = v.Encode()
	http.Redirect(w, r, u.String(), 302)
}
func (s *oauthStore) token(w http.ResponseWriter, r *http.Request, apiURL string) {
	if r.ParseForm() != nil {
		http.Error(w, "invalid_request", 400)
		return
	}
	if r.Form.Get("grant_type") == "refresh_token" {
		api, e := newAPI(apiURL, "placeholder@example.invalid", "placeholder")
		if e != nil {
			http.Error(w, "server_error", 500)
			return
		}
		tokens, e := api.refreshDirect(r.Context(), r.Form.Get("refresh_token"))
		if e != nil {
			http.Error(w, "invalid_grant", 400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"access_token": tokens.AccessToken, "token_type": "Bearer", "expires_in": tokens.ExpiresAt - time.Now().Unix(), "refresh_token": tokens.RefreshToken})
		return
	}
	code := r.Form.Get("code")
	s.Lock()
	entry, ok := s.codes[code]
	s.Unlock()
	if !ok || entry.Used || time.Since(entry.Created) > 60*time.Second || r.Form.Get("client_id") != entry.ClientID || r.Form.Get("redirect_uri") != entry.RedirectURI || !validPKCE(r.Form.Get("code_verifier"), entry.Challenge) {
		http.Error(w, "invalid_grant", 400)
		return
	}
	s.Lock()
	if current := s.codes[code]; current == nil || current != entry || current.Used {
		s.Unlock()
		http.Error(w, "invalid_grant", 400)
		return
	}
	entry.Used = true
	delete(s.codes, code)
	s.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"access_token": entry.Tokens.AccessToken, "token_type": "Bearer", "expires_in": entry.Tokens.ExpiresAt - time.Now().Unix(), "refresh_token": entry.Tokens.RefreshToken})
}
func redirectError(w http.ResponseWriter, r *http.Request, req authRequest, code string) {
	u, _ := url.Parse(req.RedirectURI)
	v := u.Query()
	v.Set("error", code)
	if req.State != "" {
		v.Set("state", req.State)
	}
	u.RawQuery = v.Encode()
	http.Redirect(w, r, u.String(), 302)
}
