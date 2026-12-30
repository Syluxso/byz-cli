package cli

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// install is a fake Byzantine install on one server: IAM under /iam,
// notifications under /notify, pay under /pay. It records every request.
type install struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	requests []seen
	issuer   string // iss on tokens it mints; default the IAM URL

	orgs      []map[string]any
	clients   map[string][]map[string]any // org id -> clients
	secrets   map[string]string           // clientId -> secret
	tenants   map[string][]map[string]any // org id -> tenants
	users     []map[string]any
	usersIn   []map[string]any
	passwords []map[string]any
	email     []map[string]any
	emailIn   []map[string]any
	notes     []map[string]any
	pay       []map[string]any
	payIn     []map[string]any
}

type seen struct {
	Method, Path, Auth string
}

func newInstall(t *testing.T) *install {
	t.Helper()
	in := &install{t: t, clients: map[string][]map[string]any{}, secrets: map[string]string{}, tenants: map[string][]map[string]any{}}
	in.srv = httptest.NewServer(http.HandlerFunc(in.serve))
	t.Cleanup(in.srv.Close)
	return in
}

func (in *install) IAM() string    { return in.srv.URL + "/iam" }
func (in *install) Notify() string { return in.srv.URL + "/notify" }
func (in *install) Pay() string    { return in.srv.URL + "/pay" }

func (in *install) hits() int {
	in.mu.Lock()
	defer in.mu.Unlock()
	return len(in.requests)
}

func (in *install) seenAuth(prefix string) []string {
	in.mu.Lock()
	defer in.mu.Unlock()
	var out []string
	for _, r := range in.requests {
		if strings.HasPrefix(r.Path, prefix) {
			out = append(out, r.Auth)
		}
	}
	return out
}

// mint returns an unsigned JWT with the claims given.
func mint(claims map[string]any) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	b, _ := json.Marshal(claims)
	return h + "." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

func (in *install) iss() string {
	if in.issuer != "" {
		return in.issuer
	}
	return in.IAM()
}

// operatorToken is what IAM's login answers with.
func (in *install) operatorToken() string {
	return mint(map[string]any{
		"iss": in.iss(), "sub": "11111111-1111-1111-1111-111111111111", "organization_id": "00000000-0000-0000-0000-00000000a0a0",
		"client_id": "byz-admin", "grant_type": "password", "exp": time.Now().Add(time.Hour).Unix(),
	})
}

func (in *install) serviceToken(clientID, org string) string {
	return mint(map[string]any{
		"iss": in.iss(), "sub": clientID, "organization_id": org, "client_id": clientID,
		"grant_type": "client_credentials", "exp": time.Now().Add(time.Hour).Unix(),
	})
}

func (in *install) serve(w http.ResponseWriter, r *http.Request) {
	in.mu.Lock()
	in.requests = append(in.requests, seen{r.Method, r.URL.Path, r.Header.Get("Authorization")})
	in.mu.Unlock()

	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	str := func(k string) string { s, _ := body[k].(string); return s }
	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	needAuth := func() bool {
		if bearer == "" {
			reply(401, map[string]any{"title": "Unauthorized", "status": 401, "detail": "Authentication required"})
			return false
		}
		return true
	}

	in.mu.Lock()
	defer in.mu.Unlock()
	p := r.URL.Path
	switch {
	case r.Method == "POST" && p == "/iam/api/v1/login":
		if str("password") != "pw" || str("clientId") != "byz-admin" {
			reply(401, map[string]any{"status": 401, "detail": "Invalid credentials"})
			return
		}
		reply(200, map[string]any{"accessToken": in.operatorToken(), "tokenType": "Bearer", "expiresIn": 3600})

	case r.Method == "POST" && p == "/iam/api/v1/oauth/token":
		cid := str("clientId")
		if str("grantType") != "client_credentials" || in.secrets[cid] == "" || in.secrets[cid] != str("clientSecret") {
			reply(401, map[string]any{"status": 401, "detail": "Invalid client credentials"})
			return
		}
		org := ""
		for o, list := range in.clients {
			for _, c := range list {
				if c["clientId"] == cid {
					org = o
				}
			}
		}
		reply(200, map[string]any{"accessToken": in.serviceToken(cid, org), "tokenType": "Bearer", "expiresIn": 3600})

	case r.Method == "GET" && p == "/iam/api/v1/admin/iam/ping":
		if needAuth() {
			reply(200, map[string]string{"status": "ok"})
		}

	case p == "/iam/api/v1/admin/iam/orgs":
		if !needAuth() {
			return
		}
		if r.Method == "GET" {
			reply(200, in.orgs)
			return
		}
		slug := str("slug")
		if slug == "" {
			slug = strings.ToLower(strings.ReplaceAll(str("name"), " ", "-"))
		}
		o := map[string]any{"id": fmt.Sprintf("00000000-0000-0000-0000-%012d", len(in.orgs)+1), "name": str("name"), "slug": slug, "active": true}
		in.orgs = append(in.orgs, o)
		reply(201, o)

	case strings.HasPrefix(p, "/iam/api/v1/admin/iam/orgs/") && strings.HasSuffix(p, "/clients"):
		if !needAuth() {
			return
		}
		org := strings.TrimSuffix(strings.TrimPrefix(p, "/iam/api/v1/admin/iam/orgs/"), "/clients")
		if r.Method == "GET" {
			list := in.clients[org]
			if list == nil {
				list = []map[string]any{}
			}
			reply(200, list)
			return
		}
		typ := str("type")
		c := map[string]any{
			"id": fmt.Sprintf("c0000000-0000-0000-0000-%012d", len(in.secrets)+len(in.clients[org])+1), "clientId": str("clientId"),
			"organizationId": org, "name": str("name"), "clientType": strings.ToUpper(typ), "active": true,
			"appBaseUrl": str("appBaseUrl"),
		}
		in.clients[org] = append(in.clients[org], c)
		out := map[string]any{}
		for k, v := range c {
			out[k] = v
		}
		if typ == "confidential" {
			secret := "s3cr3t-" + str("clientId") + "-do-not-print"
			in.secrets[str("clientId")] = secret
			out["clientSecret"] = secret
		}
		reply(201, out)

	case strings.HasPrefix(p, "/iam/api/v1/admin/iam/orgs/") && strings.HasSuffix(p, "/tenants"):
		if !needAuth() {
			return
		}
		org := strings.TrimSuffix(strings.TrimPrefix(p, "/iam/api/v1/admin/iam/orgs/"), "/tenants")
		list := in.tenants[org]
		if list == nil {
			list = []map[string]any{}
		}
		reply(200, list)

	case r.Method == "POST" && strings.Contains(p, "/clients/") && strings.HasSuffix(p, "/rotate-secret"):
		if !needAuth() {
			return
		}
		rest := strings.TrimPrefix(p, "/iam/api/v1/admin/iam/orgs/")
		parts := strings.Split(rest, "/")
		if len(parts) != 4 {
			reply(404, map[string]any{"status": 404, "detail": "no route " + r.Method + " " + p})
			return
		}
		org, id := parts[0], parts[2]
		var found map[string]any
		for _, c := range in.clients[org] {
			if c["id"] == id {
				found = c
			}
		}
		if found == nil {
			reply(404, map[string]any{"status": 404, "detail": "no client"})
			return
		}
		cid, _ := found["clientId"].(string)
		secret := "s3cr3t-rotated-" + cid
		in.secrets[cid] = secret
		out := map[string]any{}
		for k, v := range found {
			out[k] = v
		}
		out["clientSecret"] = secret
		reply(200, out)

	case r.Method == "POST" && strings.Contains(p, "/users/") && strings.HasSuffix(p, "/password"):
		if !needAuth() {
			return
		}
		in.passwords = append(in.passwords, body)
		if str("password") == "" {
			reply(400, map[string]any{"status": 400, "detail": "password is required"})
			return
		}
		reply(200, map[string]any{})

	case r.Method == "POST" && strings.HasPrefix(p, "/iam/api/v1/admin/iam/orgs/") && strings.HasSuffix(p, "/users"):
		if !needAuth() {
			return
		}
		org := strings.TrimSuffix(strings.TrimPrefix(p, "/iam/api/v1/admin/iam/orgs/"), "/users")
		in.usersIn = append(in.usersIn, body)
		for _, u := range in.users {
			if u["organizationId"] == org && u["email"] == str("email") {
				reply(409, map[string]any{"status": 409, "detail": "Email already registered in this organization"})
				return
			}
		}
		u := map[string]any{"id": fmt.Sprintf("u0000000-0000-0000-0000-%012d", len(in.users)+1), "organizationId": org,
			"tenantId": body["tenantId"], "email": str("email"), "name": str("name"), "active": true}
		in.users = append(in.users, u)
		reply(201, u)

	case r.Method == "POST" && p == "/notify/api/v1/notifications/in-app":
		if !needAuth() {
			return
		}
		if str("userId") == "" || str("title") == "" || str("message") == "" || str("organizationId") == "" {
			reply(400, map[string]any{"status": 400, "detail": "title and message are required"})
			return
		}
		n := map[string]any{
			"id":             fmt.Sprintf("n0000000-0000-0000-0000-%012d", len(in.notes)+1),
			"organizationId": str("organizationId"), "userId": str("userId"),
			"title": str("title"), "message": str("message"), "data": body["data"], "source": str("source"),
		}
		in.notes = append(in.notes, n)
		reply(201, n)

	case p == "/notify/api/v1/admin/email-config":
		if !needAuth() {
			return
		}
		if r.Method == "GET" {
			reply(200, in.email)
			return
		}
		in.emailIn = append(in.emailIn, body)
		creds, _ := body["credentials"].(map[string]any)
		key, _ := creds["apiKey"].(string)
		cfg := map[string]any{
			"id": "e1", "organizationId": str("organizationId"), "provider": str("provider"),
			"keyHint": "..." + key[len(key)-4:], "fromEmail": creds["fromEmail"], "fromName": creds["fromName"],
			"brandName": creds["brandName"], "active": true,
		}
		in.email = []map[string]any{cfg}
		reply(200, cfg)

	case p == "/pay/api/v1/provider-configs":
		claims, _ := peekForTest(bearer)
		if claims["grant_type"] != "client_credentials" {
			reply(403, map[string]any{"code": "scope.service_required", "detail": "this route needs a service (client_credentials) token"})
			return
		}
		if r.Method == "GET" {
			reply(200, map[string]any{"items": in.pay})
			return
		}
		in.payIn = append(in.payIn, body)
		key := str("secretKey")
		mode := str("mode")
		if mode == "" {
			mode = "test"
		}
		cfg := map[string]any{"id": "p1", "organizationId": claims["organization_id"], "provider": "stripe", "mode": mode,
			"secretKeyHint": "..." + key[len(key)-4:], "publishableKey": str("publishableKey"), "hasWebhookSecret": str("webhookSecret") != "",
			"webhookPath": "/pay/webhooks/stripe/p1"}
		in.pay = []map[string]any{cfg}
		reply(201, cfg)

	default:
		reply(404, map[string]any{"status": 404, "detail": "no route " + r.Method + " " + p})
	}
}

func peekForTest(tok string) (map[string]any, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("not a jwt")
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(b, &m)
}
