// Package api is byz's HTTP client for IAM, notifications and pay. Every
// call goes to a base URL taken from the selected profile; nothing here
// knows a hostname of its own.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// HTTP is the client every call uses. Tests may swap it.
// A request that carries a token is not followed onto another host or
// onto a different scheme: that would send the token somewhere other
// than the host that issued it.
var HTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: refuseTokenRedirect}

func refuseTokenRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	prev := via[len(via)-1]
	if prev.Header.Get("Authorization") == "" {
		return nil
	}
	if req.URL.Scheme != prev.URL.Scheme || !strings.EqualFold(req.URL.Host, prev.URL.Host) {
		return fmt.Errorf("refusing to send a token from %s to %s", prev.URL, req.URL)
	}
	return nil
}

// Client is one base URL with an optional bearer token.
type Client struct {
	Base  string
	Token string
}

// New returns a client for base. token may be empty.
func New(base, token string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), Token: token}
}

// Error is a non-2xx answer. The services return a few problem shapes
// (byz-platform httpx, Spring ProblemDetail, Spring ResponseStatusException);
// Error reads the fields they share.
type Error struct {
	Method string
	URL    string
	Status int
	Code   string
	Detail string
}

func (e *Error) Error() string {
	msg := e.Detail
	if e.Code != "" {
		msg = strings.TrimSpace(e.Code + ": " + msg)
	}
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	return fmt.Sprintf("%s %s: %d %s", e.Method, e.URL, e.Status, msg)
}

// Do sends body as JSON (nil sends none) and decodes the answer into out
// (nil discards it).
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	u := c.Base + path
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%s unreachable: %w", c.Base, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return problem(method, u, resp.StatusCode, raw)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("%s %s: unreadable answer: %w", method, u, err)
		}
	}
	return nil
}

func problem(method, u string, status int, raw []byte) error {
	e := &Error{Method: method, URL: u, Status: status}
	var p struct {
		Code    string `json:"code"`
		Detail  string `json:"detail"`
		Message string `json:"message"`
		Title   string `json:"title"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(raw, &p) == nil {
		e.Code = p.Code
		for _, s := range []string{p.Detail, p.Message, p.Title, p.Error} {
			if s != "" {
				e.Detail = s
				break
			}
		}
	} else {
		s := strings.TrimSpace(string(raw))
		if len(s) > 200 {
			s = s[:200]
		}
		e.Detail = s
	}
	return e
}
