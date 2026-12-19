package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"

	"github.com/agnathor/finances-go/internal/config"
	"github.com/agnathor/finances-go/pkg/jwt"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if os.Getenv("FINAI_MCP_TRANSPORT") == "http" {
		runHTTP()
		return
	}
	api, err := newAPI(os.Getenv("FINAI_API_URL"), os.Getenv("FINAI_EMAIL"), os.Getenv("FINAI_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := newServer(api).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func runHTTP() {
	// The MCP validates JWT/encryption/public URLs but does not connect to
	// PostgreSQL directly. Tell shared config validation not to require the API
	// database URL for this process.
	os.Setenv("FINAI_CONFIG_ROLE", "mcp")
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	manager := jwt.NewManager(cfg.JWT)
	baseURL := os.Getenv("FINAI_API_URL")
	configuredBaseURL := baseURL != ""
	if baseURL == "" {
		baseURL = "http://localhost:8080/api/v1"
	}
	publicURL := os.Getenv("FINAI_PUBLIC_URL")
	configuredPublicURL := publicURL != ""
	if publicURL == "" {
		publicURL = "http://localhost:8090"
	}
	if cfg.App.Env == "production" {
		if !configuredBaseURL || !configuredPublicURL {
			log.Fatal("FINAI_API_URL y FINAI_PUBLIC_URL son obligatorias en producción")
		}
		if !isHTTPS(publicURL) || (!isHTTPS(baseURL) && !isInternalAPIURL(baseURL)) {
			log.Fatal("FINAI_PUBLIC_URL debe usar HTTPS y FINAI_API_URL debe usar HTTPS o apuntar al servicio interno api")
		}
	}
	verify := func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		claims, err := manager.ValidateToken(token)
		if err != nil {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{UserID: claims.UserID, Expiration: claims.ExpiresAt.Time, Extra: map[string]any{"access_token": token}}, nil
	}
	handler := mcp.NewStreamableHTTPHandler(func(req *http.Request) *mcp.Server {
		info := auth.TokenInfoFromContext(req.Context())
		token := info.Extra["access_token"].(string)
		client, err := newAPIAccessToken(baseURL, token)
		if err != nil {
			return mcp.NewServer(&mcp.Implementation{Name: "finai", Version: "1.0.0"}, nil)
		}
		return newServer(client)
	}, &mcp.StreamableHTTPOptions{JSONResponse: true})
	protected := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{ResourceMetadataURL: publicURL + "/.well-known/oauth-protected-resource"})(handler)
	mux := http.NewServeMux()
	oauth := newOAuthStore()
	mux.Handle("/mcp", protected)
	mux.HandleFunc("/oauth/register", oauth.register)
	mux.HandleFunc("/oauth/authorize", func(w http.ResponseWriter, r *http.Request) { oauth.authorize(w, r, baseURL) })
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) { oauth.token(w, r, baseURL) })
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"issuer":"%s","authorization_endpoint":"%s/oauth/authorize","token_endpoint":"%s/oauth/token","registration_endpoint":"%s/oauth/register","response_types_supported":["code"],"grant_types_supported":["authorization_code","refresh_token"],"code_challenge_methods_supported":["S256"],"token_endpoint_auth_methods_supported":["none"]}`, publicURL, publicURL, publicURL, publicURL)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"resource":"%s/mcp","authorization_servers":["%s"],"scopes_supported":[]}`, publicURL, publicURL)
	})
	addr := os.Getenv("FINAI_MCP_HTTP_ADDR")
	if addr == "" {
		addr = ":8090"
	}
	log.Printf("Finai MCP Streamable HTTP listening on %s/mcp", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func isHTTPS(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

func isInternalAPIURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "http" && u.Hostname() == "api"
}
