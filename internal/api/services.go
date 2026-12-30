package api

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ── IAM ──────────────────────────────────────────────────────────────────────

// Token is IAM's TokenResponse.
type Token struct {
	AccessToken  string `json:"accessToken"`
	TokenType    string `json:"tokenType"`
	ExpiresIn    int64  `json:"expiresIn"`
	RefreshToken string `json:"refreshToken,omitempty"`
}

// Login is POST /api/v1/login with the operator's email and password.
func Login(ctx context.Context, iam, email, password, clientID string) (*Token, error) {
	var t Token
	err := New(iam, "").Do(ctx, http.MethodPost, "/api/v1/login", map[string]string{
		"email": email, "password": password, "clientId": clientID, "deviceName": "byz-cli",
	}, &t)
	return &t, err
}

// ClientCredentials is POST /api/v1/oauth/token for a confidential client.
func ClientCredentials(ctx context.Context, iam, clientID, secret string) (*Token, error) {
	var t Token
	err := New(iam, "").Do(ctx, http.MethodPost, "/api/v1/oauth/token", map[string]string{
		"grantType": "client_credentials", "clientId": clientID, "clientSecret": secret,
	}, &t)
	return &t, err
}

// Ping is GET /api/v1/admin/iam/ping, which needs a valid token.
func (c *Client) Ping(ctx context.Context) error {
	return c.Do(ctx, http.MethodGet, "/api/v1/admin/iam/ping", nil, nil)
}

// Org is IAM's OrgResponse.
type Org struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
}

func (c *Client) ListOrgs(ctx context.Context) ([]Org, error) {
	var out []Org
	return out, c.Do(ctx, http.MethodGet, "/api/v1/admin/iam/orgs", nil, &out)
}

func (c *Client) CreateOrg(ctx context.Context, name, slug string) (*Org, error) {
	body := map[string]string{"name": name}
	if slug != "" {
		body["slug"] = slug
	}
	var out Org
	return &out, c.Do(ctx, http.MethodPost, "/api/v1/admin/iam/orgs", body, &out)
}

// IAMClient is IAM's ClientResponse. ClientSecret is set only on the
// answer to a create, once.
type IAMClient struct {
	ID             string    `json:"id"`
	ClientID       string    `json:"clientId"`
	OrganizationID string    `json:"organizationId"`
	TenantID       string    `json:"tenantId"`
	Name           string    `json:"name"`
	ClientType     string    `json:"clientType"`
	GrantTypes     string    `json:"grantTypes"`
	AppBaseURL     string    `json:"appBaseUrl"`
	Active         bool      `json:"active"`
	CreatedAt      time.Time `json:"createdAt"`
	ClientSecret   string    `json:"clientSecret,omitempty"`
}

// NewClient is IAM's CreateClientRequest.
type NewClient struct {
	ClientID   string `json:"clientId"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	TenantID   string `json:"tenantId,omitempty"`
	AppBaseURL string `json:"appBaseUrl,omitempty"`
}

func (c *Client) ListClients(ctx context.Context, orgID string) ([]IAMClient, error) {
	var out []IAMClient
	return out, c.Do(ctx, http.MethodGet, "/api/v1/admin/iam/orgs/"+url.PathEscape(orgID)+"/clients", nil, &out)
}

func (c *Client) CreateClient(ctx context.Context, orgID string, in NewClient) (*IAMClient, error) {
	var out IAMClient
	return &out, c.Do(ctx, http.MethodPost, "/api/v1/admin/iam/orgs/"+url.PathEscape(orgID)+"/clients", in, &out)
}

// UpdateClient changes appBaseUrl, the one field IAM's update takes. id is
// the row id, not the clientId.
func (c *Client) UpdateClient(ctx context.Context, orgID, id, appBaseURL string) (*IAMClient, error) {
	var out IAMClient
	return &out, c.Do(ctx, http.MethodPatch, "/api/v1/admin/iam/orgs/"+url.PathEscape(orgID)+"/clients/"+url.PathEscape(id),
		map[string]string{"appBaseUrl": appBaseURL}, &out)
}

// Tenant is IAM's TenantResponse.
type Tenant struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organizationId"`
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	Active         bool   `json:"active"`
}

func (c *Client) ListTenants(ctx context.Context, orgID string) ([]Tenant, error) {
	var out []Tenant
	return out, c.Do(ctx, http.MethodGet, "/api/v1/admin/iam/orgs/"+url.PathEscape(orgID)+"/tenants", nil, &out)
}

// SetUserPassword is POST /api/v1/admin/iam/orgs/{orgId}/users/{userId}/password.
// The deployed IAM has this route. It has no route that creates a user.
func (c *Client) SetUserPassword(ctx context.Context, orgID, userID, password string) error {
	return c.Do(ctx, http.MethodPost, "/api/v1/admin/iam/orgs/"+url.PathEscape(orgID)+"/users/"+url.PathEscape(userID)+"/password",
		map[string]string{"password": password}, nil)
}

// RotateClientSecret is POST .../clients/{id}/rotate-secret. id is the row
// id. The new secret is on the response once.
func (c *Client) RotateClientSecret(ctx context.Context, orgID, id string) (*IAMClient, error) {
	var out IAMClient
	return &out, c.Do(ctx, http.MethodPost, "/api/v1/admin/iam/orgs/"+url.PathEscape(orgID)+"/clients/"+url.PathEscape(id)+"/rotate-secret", nil, &out)
}

// ── Notifications ────────────────────────────────────────────────────────────

// EmailConfig is notifications' EmailProviderConfigResponse. It never
// carries the provider key, only keyHint.
type EmailConfig struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organizationId"`
	Provider       string    `json:"provider"`
	KeyHint        string    `json:"keyHint"`
	FromEmail      string    `json:"fromEmail"`
	FromName       string    `json:"fromName"`
	BrandName      string    `json:"brandName"`
	Active         bool      `json:"active"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// EmailSender is notifications' EmailProviderConfigRequest.
type EmailSender struct {
	OrganizationID string            `json:"organizationId"`
	Provider       string            `json:"provider"`
	Credentials    map[string]string `json:"credentials"`
}

func (c *Client) ListEmailConfigs(ctx context.Context) ([]EmailConfig, error) {
	var out []EmailConfig
	return out, c.Do(ctx, http.MethodGet, "/api/v1/admin/email-config", nil, &out)
}

func (c *Client) SetEmailSender(ctx context.Context, in EmailSender) (*EmailConfig, error) {
	var out EmailConfig
	return &out, c.Do(ctx, http.MethodPost, "/api/v1/admin/email-config", in, &out)
}

// InAppNotification is what POST /api/v1/notifications/in-app returns.
type InAppNotification struct {
	ID      string `json:"id"`
	UserID  string `json:"userId"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

// InAppInput is the body of POST /api/v1/notifications/in-app.
// Data is the extra JSON object; title and message are the visible text.
type InAppInput struct {
	OrganizationID string         `json:"organizationId"`
	UserID         string         `json:"userId"`
	Title          string         `json:"title"`
	Message        string         `json:"message"`
	Data           map[string]any `json:"data,omitempty"`
	Source         string         `json:"source,omitempty"`
}

func (c *Client) CreateInApp(ctx context.Context, in InAppInput) (*InAppNotification, error) {
	var out InAppNotification
	return &out, c.Do(ctx, http.MethodPost, "/api/v1/notifications/in-app", in, &out)
}

// ── Pay ──────────────────────────────────────────────────────────────────────

// PayConfig is byz-pay's public view of a provider config. It never
// carries the secret key or the webhook secret.
type PayConfig struct {
	ID               string    `json:"id"`
	OrganizationID   string    `json:"organizationId"`
	TenantID         string    `json:"tenantId"`
	Provider         string    `json:"provider"`
	Mode             string    `json:"mode"`
	PublishableKey   string    `json:"publishableKey"`
	SecretKeyHint    string    `json:"secretKeyHint"`
	HasWebhookSecret bool      `json:"hasWebhookSecret"`
	WebhookPath      string    `json:"webhookPath"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// PayConfigInput is byz-pay's configRequest. Nil leaves a value as it is.
type PayConfigInput struct {
	TenantID       string  `json:"tenantId,omitempty"`
	Provider       string  `json:"provider"`
	Mode           string  `json:"mode,omitempty"`
	PublishableKey *string `json:"publishableKey,omitempty"`
	SecretKey      *string `json:"secretKey,omitempty"`
	WebhookSecret  *string `json:"webhookSecret,omitempty"`
}

func (c *Client) PutPayConfig(ctx context.Context, in PayConfigInput) (*PayConfig, error) {
	var out PayConfig
	return &out, c.Do(ctx, http.MethodPost, "/api/v1/provider-configs", in, &out)
}

func (c *Client) ListPayConfigs(ctx context.Context) ([]PayConfig, error) {
	var out struct {
		Items []PayConfig `json:"items"`
	}
	return out.Items, c.Do(ctx, http.MethodGet, "/api/v1/provider-configs", nil, &out)
}
