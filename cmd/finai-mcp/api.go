package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/agnathor/finances-go/internal/interfaces/api/dto"
)

type apiClient struct {
	baseURL    string
	http       *http.Client
	login      dto.LoginRequest
	fixedToken string

	mu     sync.Mutex
	tokens dto.AuthResponse
}

func newAPIAccessToken(baseURL, token string) (*apiClient, error) {
	a, err := newAPI(baseURL, "mcp@example.invalid", "placeholder-password")
	if err != nil {
		return nil, err
	}
	a.fixedToken = token
	return a, nil
}

func newAPI(baseURL, email, password string) (*apiClient, error) {
	if baseURL == "" {
		baseURL = "http://localhost:8080/api/v1"
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("FINAI_API_URL debe ser la URL base de la API de Finai")
	}
	ip := net.ParseIP(u.Hostname())
	local := strings.EqualFold(u.Hostname(), "localhost") || (ip != nil && ip.IsLoopback())
	internal := strings.EqualFold(u.Hostname(), "api")
	if u.Scheme != "https" && !(u.Scheme == "http" && (local || internal)) {
		return nil, errors.New("FINAI_API_URL requiere HTTPS salvo en localhost o el servicio interno api")
	}
	if strings.TrimSpace(email) == "" || password == "" {
		return nil, errors.New("configura FINAI_EMAIL y FINAI_PASSWORD para la cuenta de Finai")
	}
	return &apiClient{
		baseURL: strings.TrimRight(u.String(), "/"),
		http: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		login: dto.LoginRequest{Email: strings.TrimSpace(email), Password: password},
	}, nil
}

type apiError struct {
	status int
}

func (e apiError) Error() string {
	return fmt.Sprintf("la API de Finai rechazó la solicitud (HTTP %d)", e.status)
}

func (a *apiClient) accessToken(ctx context.Context, rejected string) (string, error) {
	if a.fixedToken != "" {
		if a.fixedToken == rejected {
			return "", errors.New("access token rejected")
		}
		return a.fixedToken, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.tokens.AccessToken != "" && a.tokens.AccessToken != rejected &&
		time.Unix(a.tokens.ExpiresAt, 0).After(time.Now().Add(15*time.Second)) {
		return a.tokens.AccessToken, nil
	}

	var tokens dto.AuthResponse
	if a.tokens.RefreshToken != "" {
		err := a.request(ctx, http.MethodPost, "/auth/refresh", "", dto.RefreshTokenRequest{RefreshToken: a.tokens.RefreshToken}, &tokens)
		if err == nil && tokens.AccessToken != "" {
			a.tokens = tokens
			return tokens.AccessToken, nil
		}
		var status apiError
		if err != nil && (!errors.As(err, &status) || status.status != http.StatusUnauthorized) {
			return "", err
		}
	}
	if err := a.request(ctx, http.MethodPost, "/auth/login", "", a.login, &tokens); err != nil {
		return "", fmt.Errorf("no se pudo iniciar sesión en Finai: %w", err)
	}
	if tokens.AccessToken == "" {
		return "", errors.New("Finai no devolvió un token de acceso")
	}
	a.tokens = tokens
	return tokens.AccessToken, nil
}

func (a *apiClient) loginDirect(ctx context.Context, email, password string) (dto.AuthResponse, error) {
	var tokens dto.AuthResponse
	err := a.request(ctx, http.MethodPost, "/auth/login", "", dto.LoginRequest{Email: email, Password: password}, &tokens)
	return tokens, err
}

func (a *apiClient) refreshDirect(ctx context.Context, refresh string) (dto.AuthResponse, error) {
	var tokens dto.AuthResponse
	err := a.request(ctx, http.MethodPost, "/auth/refresh", "", dto.RefreshTokenRequest{RefreshToken: refresh}, &tokens)
	return tokens, err
}

func (a *apiClient) do(ctx context.Context, method, path string, body, out any) error {
	token, err := a.accessToken(ctx, "")
	if err != nil {
		return err
	}
	err = a.request(ctx, method, path, token, body, out)
	var status apiError
	if !errors.As(err, &status) || status.status != http.StatusUnauthorized {
		return err
	}
	token, err = a.accessToken(ctx, token)
	if err != nil {
		return err
	}
	return a.request(ctx, method, path, token, body, out)
}

func (a *apiClient) request(ctx context.Context, method, path, token string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("no se pudo completar la conexión con Finai: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return apiError{status: res.StatusCode}
	}
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&envelope); err != nil || !envelope.Success || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return errors.New("respuesta inesperada de Finai")
	}
	return json.Unmarshal(envelope.Data, out)
}

func (a *apiClient) accounts(ctx context.Context) ([]dto.AccountResponse, error) {
	var accounts []dto.AccountResponse
	err := a.do(ctx, http.MethodGet, "/accounts", nil, &accounts)
	return accounts, err
}

func (a *apiClient) categories(ctx context.Context) ([]dto.CategoryResponse, error) {
	var categories []dto.CategoryResponse
	err := a.do(ctx, http.MethodGet, "/categories", nil, &categories)
	return categories, err
}

func (a *apiClient) transactions(ctx context.Context, dates dateRange) ([]dto.TransactionResponse, error) {
	var transactions []dto.TransactionResponse
	query := url.Values{"start_date": {dates.Start}, "end_date": {dates.End}}
	err := a.do(ctx, http.MethodGet, "/transactions?"+query.Encode(), nil, &transactions)
	return transactions, err
}
