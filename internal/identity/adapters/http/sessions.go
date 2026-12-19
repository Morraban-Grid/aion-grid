package httpadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	loginPath   = "/api/v1/auth/login"
	consentPath = "/api/v1/auth/consent"
	logoutPath  = "/api/v1/auth/logout"
	mePath      = "/api/v1/auth/me"
	// The challenges of Hydra are long: the contract allows 4096 characters,
	// which escaped in JSON can take 12 bytes each.
	maxSessionBody = 64 * 1024
)

// SessionService is what the handler needs from the use cases.
type SessionService interface {
	LoginSkips(ctx context.Context, challenge string) (bool, error)
	Login(ctx context.Context, attempt app.LoginAttempt) (string, error)
	ConsentRequest(ctx context.Context, challenge string) (app.ConsentView, error)
	Consent(ctx context.Context, challenge string, accept bool) (string, error)
	Logout(ctx context.Context, challenge string) (string, error)
	Me(ctx context.Context, actor domain.Principal) (domain.User, error)
}

// Sessions serves the /auth endpoints.
type Sessions struct{ sessions SessionService }

// NewSessions returns the handler.
func NewSessions(sessions SessionService) *Sessions { return &Sessions{sessions: sessions} }

// SessionScopes tells what each /auth route needs: the challenges of Hydra are their own proof.
func SessionScopes() []domain.Requirement {
	public := func(method, path string) domain.Requirement {
		return domain.Requirement{Method: method, Path: path, Public: true}
	}
	return []domain.Requirement{
		public(http.MethodGet, loginPath), public(http.MethodPost, loginPath),
		public(http.MethodGet, consentPath), public(http.MethodPost, consentPath),
		public(http.MethodPost, logoutPath),
		{Method: http.MethodGet, Path: mePath, AnyUser: true},
	}
}

// The members of each body and whether they are a boolean.
var sessionBodies = map[string]map[string]bool{
	loginPath:   {"login_challenge": false, "email": false, "password": false},
	consentPath: {"consent_challenge": false, "accept": true},
	logoutPath:  {"logout_challenge": false},
}

type sessionInput struct {
	text   map[string]string
	accept bool
}

// ReadBody reads and checks the bodies of the /auth routes itself, because the generated code
// would ignore unknown fields. Only JSON is taken, which a form of another site cannot send.
func (h *Sessions) ReadBody(c *gin.Context) {
	if !strings.HasPrefix(c.FullPath(), "/api/v1/auth/") {
		return
	}
	c.Header("Cache-Control", "no-store")
	known, ok := sessionBodies[c.FullPath()]
	if !ok || c.Request.Method != http.MethodPost {
		return
	}
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		api.WriteBadRequest(c, "The body has to be sent as application/json.")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxSessionBody))
	var overLimit *http.MaxBytesError
	if errors.As(err, &overLimit) {
		api.WriteError(c, kernel.NewError(kernel.KindContentTooLarge, "the body is too large"))
		return
	}
	var members map[string]json.RawMessage
	if err != nil || !utf8.Valid(body) || json.Unmarshal(body, &members) != nil || members == nil {
		api.WriteBadRequest(c, "The body has to be a JSON object.")
		return
	}
	input := sessionInput{text: map[string]string{}}
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		raw := bytes.TrimSpace(members[name])
		boolean, is := known[name]
		switch {
		case !is:
			wrong(name, "is not a known field")
		case boolean:
			if value := string(raw); value == "true" || value == "false" {
				input.accept = value == "true"
			} else {
				wrong(name, "must be true or false")
			}
		default:
			value, ok := text(raw)
			if !ok {
				wrong(name, "must be a string")
			}
			input.text[name] = value
		}
	}
	if _, present := members["accept"]; known["accept"] && !present {
		wrong("accept", "is required")
	}
	if len(fields) > 0 {
		api.WriteError(c, kernel.InvalidInput("the request is not valid", fields...))
		return
	}
	c.Set(inputKey, input)
	// The generated code decodes the body again; it has nothing left to do with it.
	c.Request.Body = io.NopCloser(strings.NewReader("{}"))
}

// read returns the context of a public request and the input that ReadBody prepared.
func read(ctx context.Context) (context.Context, *gin.Context, sessionInput, error) {
	c, ok := ctx.(*gin.Context)
	if !ok {
		return ctx, nil, sessionInput{}, errors.New("sessions: no request context")
	}
	input, ok := c.MustGet(inputKey).(sessionInput)
	if !ok {
		return ctx, nil, sessionInput{}, errors.New("sessions: the request was not read")
	}
	return c.Request.Context(), c, input, nil
}

// GetLogin answers GET /auth/login.
func (h *Sessions) GetLogin(ctx context.Context, r api.GetLoginRequestObject) (api.GetLoginResponseObject, error) {
	skip, err := h.sessions.LoginSkips(ctx, r.Params.LoginChallenge)
	if err != nil {
		return nil, err
	}
	return api.GetLogin200JSONResponse{Body: api.LoginState{Skip: skip}}, nil
}

// Login answers POST /auth/login.
func (h *Sessions) Login(ctx context.Context, _ api.LoginRequestObject) (api.LoginResponseObject, error) {
	ctx, c, input, err := read(ctx)
	if err != nil {
		return nil, err
	}
	next, err := h.sessions.Login(ctx, app.LoginAttempt{
		Challenge: input.text["login_challenge"], Email: input.text["email"],
		Password: input.text["password"], Address: c.ClientIP(),
	})
	var limited *app.TooManyAttempts
	if errors.As(err, &limited) {
		seconds := max(int(math.Ceil(limited.RetryAfter.Seconds())), 1)
		c.Header("Retry-After", strconv.Itoa(seconds))
	}
	if err != nil {
		return nil, err
	}
	return api.Login200JSONResponse{Body: api.Redirect{RedirectTo: next}}, nil
}

// GetConsent answers GET /auth/consent.
func (h *Sessions) GetConsent(ctx context.Context, r api.GetConsentRequestObject) (api.GetConsentResponseObject, error) {
	view, err := h.sessions.ConsentRequest(ctx, r.Params.ConsentChallenge)
	if err != nil {
		return nil, err
	}
	return api.GetConsent200JSONResponse{Body: api.ConsentView{ClientName: view.ClientName, Scopes: view.Scopes}}, nil
}

// Consent answers POST /auth/consent.
func (h *Sessions) Consent(ctx context.Context, _ api.ConsentRequestObject) (api.ConsentResponseObject, error) {
	ctx, _, input, err := read(ctx)
	if err != nil {
		return nil, err
	}
	next, err := h.sessions.Consent(ctx, input.text["consent_challenge"], input.accept)
	if err != nil {
		return nil, err
	}
	return api.Consent200JSONResponse{Body: api.Redirect{RedirectTo: next}}, nil
}

// Logout answers POST /auth/logout.
func (h *Sessions) Logout(ctx context.Context, _ api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	ctx, _, input, err := read(ctx)
	if err != nil {
		return nil, err
	}
	next, err := h.sessions.Logout(ctx, input.text["logout_challenge"])
	if err != nil {
		return nil, err
	}
	return api.Logout200JSONResponse{Body: api.Redirect{RedirectTo: next}}, nil
}

// GetMe answers GET /auth/me.
func (h *Sessions) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	ctx, _, principal, err := request(ctx)
	if err != nil {
		return nil, err
	}
	user, err := h.sessions.Me(ctx, principal)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse{Body: api.Me{Id: user.ID.String(), Email: user.Email, Role: api.UserRole(user.Role)}}, nil
}
