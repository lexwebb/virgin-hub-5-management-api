// Package hub5 provides an authenticated Go client for the Virgin Media Hub 5 API.
package hub5

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	apispec "github.com/lexwebb/virgin-hub-5-management-api/openapi"
)

const defaultAPIURL = "https://192.168.0.1/rest/v1"

// Options controls the local HTTP connection to a Hub 5.
type Options struct {
	BaseURL     string
	CACertFile  string
	InsecureTLS bool
	HTTPClient  *http.Client
}

// Client talks to the Hub 5 local REST API. A Client owns at most one admin
// session; create one client per Hub and call Logout when finished.
type Client struct {
	baseURL string
	http    *http.Client

	sessionMu sync.RWMutex
	token     string
	userID    int
}

// New creates a client for a Hub 5 API URL. The URL must use HTTPS. For the
// Hub's self-signed certificate, provide its CA/certificate with CACertFile,
// or opt into InsecureTLS for a trusted local network.
func New(options Options) (*Client, error) {
	baseURL := strings.TrimRight(options.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultAPIURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse Hub URL: %w", err)
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		return nil, errors.New("hub URL must be an absolute https URL, including /rest/v1")
	}
	if parsed.User != nil || !strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/rest/v1") {
		return nil, errors.New("hub URL must end with /rest/v1 and must not contain URL credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("hub URL must not include a query or fragment")
	}

	httpClient := options.HTTPClient
	if httpClient == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		// The Hub's HTTP/2 implementation returned DATA after END_STREAM during
		// live reads; HTTP/1.1 responses were clean, so avoid HTTP/2 negotiation.
		transport.ForceAttemptHTTP2 = false
		tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
		if options.InsecureTLS {
			// This is an explicit opt-in for a Hub's self-signed certificate.
			// It disables certificate and hostname verification.
			tlsConfig.InsecureSkipVerify = true // #nosec G402 -- guarded by an explicit CLI option
		} else if options.CACertFile != "" {
			pem, readErr := os.ReadFile(options.CACertFile)
			if readErr != nil {
				return nil, fmt.Errorf("read CA certificate: %w", readErr)
			}
			roots, poolErr := x509.SystemCertPool()
			if poolErr != nil || roots == nil {
				roots = x509.NewCertPool()
			}
			if ok := roots.AppendCertsFromPEM(pem); !ok {
				return nil, fmt.Errorf("CA certificate file %q contains no PEM certificates", options.CACertFile)
			}
			tlsConfig.RootCAs = roots
		}
		transport.TLSClientConfig = tlsConfig
		httpClient = &http.Client{
			Transport: transport,
			Timeout:   15 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}

	return &Client{baseURL: baseURL, http: httpClient}, nil
}

// Login creates an admin session using the Hub's password-only login endpoint.
func (c *Client) Login(ctx context.Context, password string) error {
	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()
	if c.token != "" {
		return errors.New("this client already has an active session")
	}

	var response struct {
		Created struct {
			Token     string `json:"token"`
			UserID    int    `json:"userId"`
			UserLevel string `json:"userLevel"`
		} `json:"created"`
	}
	if err := c.request(ctx, http.MethodPost, "/user/login", map[string]string{"password": password}, "", &response); err != nil {
		return err
	}
	if response.Created.Token == "" {
		return errors.New("hub login response did not contain a session token")
	}
	c.token = response.Created.Token
	c.userID = response.Created.UserID
	return nil
}

// Logout closes the current session and frees the Hub's single admin session slot.
func (c *Client) Logout(ctx context.Context) error {
	c.sessionMu.Lock()
	defer c.sessionMu.Unlock()
	if c.token == "" {
		return nil
	}

	path := fmt.Sprintf("/user/%d/token/%s", c.userID, url.PathEscape(c.token))
	err := c.request(ctx, http.MethodDelete, path, nil, c.token, nil)
	if err == nil {
		c.token = ""
		c.userID = 0
	}
	return err
}

// Get fetches a JSON endpoint using the active admin session.
func (c *Client) Get(ctx context.Context, path string) (json.RawMessage, error) {
	return c.Request(ctx, http.MethodGet, path, nil)
}

// Request calls an authenticated Hub API endpoint and returns its JSON response.
// The method must be GET, POST, PUT, PATCH, or DELETE; path must be relative to
// the configured API base URL. Write operations are sent immediately, so callers
// should obtain explicit confirmation before invoking them.
func (c *Client) Request(ctx context.Context, method, path string, body json.RawMessage) (json.RawMessage, error) {
	token := c.sessionToken()
	if token == "" {
		return nil, errors.New("not logged in")
	}
	method = strings.ToUpper(method)
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return nil, fmt.Errorf("unsupported Hub API method %q", method)
	}
	if err := validateAPIPath(path); err != nil {
		return nil, err
	}
	if method == http.MethodPut && strings.SplitN(path, "?", 2)[0] == "/network/ipv4/dhcp" {
		return nil, errors.New("use SetIPv4DHCP for IPv4 DHCP changes; the generic request method does not perform DHCP-specific safety checks")
	}
	if method == http.MethodGet && len(body) > 0 {
		return nil, errors.New("GET requests cannot include a body")
	}
	if _, err := apispec.Validate(method, path, body); err != nil {
		return nil, err
	}
	var payload any
	if len(body) > 0 {
		if !json.Valid(body) {
			return nil, errors.New("request body must be valid JSON")
		}
		payload = body
	}
	var raw json.RawMessage
	if err := c.request(ctx, method, path, payload, token, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func validateAPIPath(path string) error {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return errors.New("API path must start with one slash, for example /network/ipv4/info")
	}
	if strings.ContainsAny(path, "#\\\r\n\x00") {
		return errors.New("API path cannot contain a fragment, backslash, or control character")
	}
	u, err := url.ParseRequestURI(path)
	if err != nil || u.IsAbs() || u.Host != "" {
		return errors.New("API path must be a relative path on the configured Hub")
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return errors.New("API path cannot contain dot segments")
		}
	}
	return nil
}

// IPv4DHCPSettings is the Hub's current DHCP configuration and address filters.
type IPv4DHCPSettings struct {
	Enable     bool                `json:"enable"`
	MinAddress string              `json:"minAddress"`
	MaxAddress string              `json:"maxAddress"`
	SubnetMask string              `json:"subnetMask"`
	LeaseTime  int                 `json:"leaseTime"`
	MaxIPs     int                 `json:"maxIps"`
	AllowedIPs []DHCPAllowedSubnet `json:"allowedIps"`
	BlockedIPs []DHCPBlockedSubnet `json:"blockedIps"`
}

// DHCPAllowedSubnet describes a LAN subnet in which the Hub may lease addresses.
type DHCPAllowedSubnet struct {
	IP   string `json:"lanAllowedSubnetIp"`
	Mask string `json:"lanAllowedSubnetMask"`
}

// DHCPBlockedSubnet describes an address range excluded from DHCP use.
type DHCPBlockedSubnet struct {
	IP   string `json:"lanBlockedSubnetIp"`
	Mask string `json:"lanBlockedSubnetMask"`
}

// IPv4DHCPConfig is the writable IPv4 DHCP configuration accepted by the Hub.
type IPv4DHCPConfig struct {
	Enable     bool   `json:"enable"`
	MinAddress string `json:"minAddress"`
	MaxAddress string `json:"maxAddress"`
	SubnetMask string `json:"subnetMask"`
	LeaseTime  int    `json:"leaseTime"`
}

// IPv4DHCP reads the current IPv4 DHCP configuration.
func (c *Client) IPv4DHCP(ctx context.Context) (IPv4DHCPSettings, error) {
	token := c.sessionToken()
	if token == "" {
		return IPv4DHCPSettings{}, errors.New("not logged in")
	}
	var response struct {
		DHCP IPv4DHCPSettings `json:"dhcp"`
	}
	if err := c.request(ctx, http.MethodGet, "/network/ipv4/dhcp", nil, token, &response); err != nil {
		return IPv4DHCPSettings{}, err
	}
	return response.DHCP, nil
}

// SetIPv4DHCP writes the full IPv4 DHCP configuration. Callers should validate
// the proposed range and warn about connectivity loss before invoking this.
func (c *Client) SetIPv4DHCP(ctx context.Context, config IPv4DHCPConfig) error {
	if c.sessionToken() == "" {
		return errors.New("not logged in")
	}
	return c.request(ctx, http.MethodPut, "/network/ipv4/dhcp", map[string]IPv4DHCPConfig{"dhcp": config}, c.sessionToken(), nil)
}

// CloseIdleConnections releases reusable transport connections.
func (c *Client) CloseIdleConnections() {
	c.http.CloseIdleConnections()
}

func (c *Client) sessionToken() string {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return c.token
}

func (c *Client) request(ctx context.Context, method, path string, payload any, token string, out any) error {
	endpoint := c.baseURL + path
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	response, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("hub request failed: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("read Hub response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return decodeAPIError(response.StatusCode, data)
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode Hub response: %w", err)
	}
	return nil
}

type apiErrorBody struct {
	ErrorCode any    `json:"errorCode"`
	Message   string `json:"message"`
	Error     string `json:"error"`
}

// APIError describes a non-2xx response returned by the Hub.
type APIError struct {
	StatusCode int
	ErrorCode  string
	Message    string
}

func (e *APIError) Error() string {
	message := fmt.Sprintf("Hub API returned HTTP %d", e.StatusCode)
	if e.ErrorCode != "" {
		message += " (error code " + e.ErrorCode + ")"
	}
	if e.Message != "" {
		message += ": " + e.Message
	}
	return message
}

func decodeAPIError(status int, data []byte) error {
	var body apiErrorBody
	_ = json.Unmarshal(data, &body)
	errorCode := ""
	if body.ErrorCode != nil {
		errorCode = fmt.Sprint(body.ErrorCode)
	}
	message := body.Message
	if message == "" {
		message = body.Error
	}
	return &APIError{StatusCode: status, ErrorCode: errorCode, Message: message}
}
