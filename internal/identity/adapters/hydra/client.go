// Package hydraadapter calls the admin API of Ory Hydra.
package hydraadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	timeout = 5 * time.Second
	maxBody = 1 << 20
	logins  = "/admin/oauth2/auth/requests/login"
	consent = "/admin/oauth2/auth/requests/consent"
	logouts = "/admin/oauth2/auth/requests/logout"
)

// Client is the OAuthProvider of Hydra.
type Client struct {
	base string
	http *http.Client
}

var _ ports.OAuthProvider = (*Client)(nil)

// New returns the client of the admin API at the address.
func New(adminURL string) *Client {
	return &Client{base: strings.TrimRight(adminURL, "/"), http: &http.Client{Timeout: timeout}}
}

// call sends the body, if any, and reads the answer into out, if any. The body that Hydra answers
// to a failure is never passed on.
func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	var content io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode the request to hydra: %w", err)
		}
		content = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.base+path, content)
	if err != nil {
		return unavailable(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		// The address of the error would carry the challenge.
		var address *url.Error
		if errors.As(err, &address) {
			err = address.Err
		}
		return unavailable(err)
	}
	defer func() { _ = response.Body.Close() }()
	switch {
	case response.StatusCode == http.StatusNotFound:
		return kernel.NewError(kernel.KindNotFound, "The challenge is not known.")
	case response.StatusCode == http.StatusConflict, response.StatusCode == http.StatusGone:
		return kernel.NewError(kernel.KindConflict, "The challenge has been used.")
	case response.StatusCode < 200 || response.StatusCode > 299:
		return unavailable(fmt.Errorf("hydra answered %d", response.StatusCode))
	case out == nil:
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBody)).Decode(out); err != nil {
		return unavailable(err)
	}
	return nil
}

func unavailable(err error) error {
	return kernel.WrapError(kernel.KindUnavailable, "The authorization server is not available.", err)
}

func challenged(path, name, challenge string) string {
	return path + "?" + url.Values{name: {challenge}}.Encode()
}

// redirect is the answer to an accept or a reject.
func (c *Client) redirect(ctx context.Context, path string, body any) (string, error) {
	var answer struct {
		RedirectTo string `json:"redirect_to"`
	}
	if err := c.call(ctx, http.MethodPut, path, body, &answer); err != nil {
		return "", err
	}
	return answer.RedirectTo, nil
}

type rejection struct {
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

var denied = rejection{Error: "access_denied", Description: "The request was refused."}

// LoginRequest reads a login challenge.
func (c *Client) LoginRequest(ctx context.Context, challenge string) (ports.LoginRequest, error) {
	var answer struct {
		Skip    bool   `json:"skip"`
		Subject string `json:"subject"`
	}
	err := c.call(ctx, http.MethodGet, challenged(logins, "login_challenge", challenge), nil, &answer)
	return ports.LoginRequest{Skip: answer.Skip, Subject: answer.Subject}, err
}

// AcceptLogin says who logged in and for how long Hydra remembers it.
func (c *Client) AcceptLogin(ctx context.Context, challenge, subject string, remember time.Duration) (string, error) {
	return c.redirect(ctx, challenged(logins+"/accept", "login_challenge", challenge), struct {
		Subject     string `json:"subject"`
		Remember    bool   `json:"remember"`
		RememberFor int    `json:"remember_for"`
	}{subject, true, int(remember.Seconds())})
}

// RejectLogin refuses a login.
func (c *Client) RejectLogin(ctx context.Context, challenge string) (string, error) {
	return c.redirect(ctx, challenged(logins+"/reject", "login_challenge", challenge), denied)
}

// ConsentRequest reads a consent challenge.
func (c *Client) ConsentRequest(ctx context.Context, challenge string) (ports.ConsentRequest, error) {
	var answer struct {
		Subject string `json:"subject"`
		Client  struct {
			ID   string `json:"client_id"`
			Name string `json:"client_name"`
		} `json:"client"`
		Scopes []string `json:"requested_scope"`
	}
	err := c.call(ctx, http.MethodGet, challenged(consent, "consent_challenge", challenge), nil, &answer)
	return ports.ConsentRequest{
		ClientID: answer.Client.ID, ClientName: answer.Client.Name, Subject: answer.Subject, Scopes: answer.Scopes,
	}, err
}

// AcceptConsent grants the scopes and the audience, and puts the role in the access token.
func (c *Client) AcceptConsent(ctx context.Context, challenge string, grant ports.Grant) (string, error) {
	type session struct {
		AccessToken map[string]string `json:"access_token"`
	}
	return c.redirect(ctx, challenged(consent+"/accept", "consent_challenge", challenge), struct {
		Scopes   []string `json:"grant_scope"`
		Audience []string `json:"grant_access_token_audience"`
		Session  session  `json:"session"`
		Remember bool     `json:"remember"`
	}{grant.Scopes, []string{grant.Audience}, session{map[string]string{"role": grant.Role}}, false})
}

// RejectConsent refuses a consent.
func (c *Client) RejectConsent(ctx context.Context, challenge string) (string, error) {
	return c.redirect(ctx, challenged(consent+"/reject", "consent_challenge", challenge), denied)
}

// AcceptLogout ends the session.
func (c *Client) AcceptLogout(ctx context.Context, challenge string) (string, error) {
	return c.redirect(ctx, challenged(logouts+"/accept", "logout_challenge", challenge), struct{}{})
}

// SaveClient replaces the client, or creates it when Hydra does not have it.
func (c *Client) SaveClient(ctx context.Context, client ports.DashboardClient) error {
	body := struct {
		ID            string   `json:"client_id"`
		Name          string   `json:"client_name"`
		GrantTypes    []string `json:"grant_types"`
		ResponseTypes []string `json:"response_types"`
		AuthMethod    string   `json:"token_endpoint_auth_method"`
		RedirectURIs  []string `json:"redirect_uris"`
		LogoutURIs    []string `json:"post_logout_redirect_uris"`
		Scope         string   `json:"scope"`
		Audience      []string `json:"audience"`
		AccessToken   string   `json:"authorization_code_grant_access_token_lifespan"`
	}{
		client.ID, client.Name, []string{"authorization_code"}, []string{"code"}, "none",
		[]string{client.RedirectURI}, []string{client.PostLogoutURI}, strings.Join(client.Scopes, " "),
		[]string{client.Audience}, client.AccessTokenLifespan.String(),
	}
	err := c.call(ctx, http.MethodPut, "/admin/clients/"+url.PathEscape(client.ID), body, nil)
	if kernel.KindOf(err) == kernel.KindNotFound {
		return c.call(ctx, http.MethodPost, "/admin/clients", body, nil)
	}
	return err
}
