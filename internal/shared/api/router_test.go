package api_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/observability"
)

func router() (*gin.Engine, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	logger := observability.NewLogger(logs, "aion", "api", 0)
	return api.NewRouter(logger, kernel.UUIDv7Generator{}), logs
}

func serve(engine http.Handler, method, target string, header ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	if len(header) == 1 {
		request.Header.Set("X-Request-ID", header[0])
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

// problem checks the form of an error response and returns it.
func problem(t *testing.T, response *httptest.ResponseRecorder, status int, name string) api.Problem {
	t.Helper()
	assert.Equal(t, status, response.Code)
	assert.Equal(t, "application/problem+json", response.Header().Get("Content-Type"))
	decoder := json.NewDecoder(bytes.NewReader(response.Body.Bytes()))
	decoder.DisallowUnknownFields()
	var result api.Problem
	require.NoError(t, decoder.Decode(&result), response.Body.String())
	assert.Equal(t, "urn:aion:problem:"+name, result.Type)
	assert.Equal(t, status, result.Status)
	assert.NotEmpty(t, result.Title)
	require.NotNil(t, result.Detail)
	assert.NotEmpty(t, *result.Detail)
	require.NotNil(t, result.Instance)
	return result
}

// AC-009-02
func TestAC_009_02_UnknownPath(t *testing.T) {
	engine, _ := router()
	engine.GET("/api/v1/things", func(*gin.Context) {})
	for _, path := range []string{"/api/v1/missing", "/", "/api/v1/things/"} {
		result := problem(t, serve(engine, http.MethodGet, path+"?token=s3cr3t"), 404, "not_found")
		assert.Equal(t, path, *result.Instance, "the query is not repeated")
	}
}

// AC-009-03
func TestAC_009_03_WrongMethod(t *testing.T) {
	engine, _ := router()
	engine.GET("/api/v1/things", func(*gin.Context) {})
	response := serve(engine, http.MethodDelete, "/api/v1/things")
	problem(t, response, 405, "method_not_allowed")
	assert.Equal(t, "GET", response.Header().Get("Allow"))
}

// AC-009-04
func TestAC_009_04_ErrorKinds(t *testing.T) {
	cases := map[kernel.Kind]struct {
		status int
		name   string
	}{
		kernel.KindUnauthenticated: {401, "unauthenticated"},
		kernel.KindForbidden:       {403, "forbidden"},
		kernel.KindNotFound:        {404, "not_found"},
		kernel.KindConflict:        {409, "conflict"},
		kernel.KindInvalidInput:    {422, "invalid_input"},
		kernel.KindRateLimited:     {429, "rate_limited"},
	}
	for kind, want := range cases {
		engine, _ := router()
		engine.GET("/fail", func(c *gin.Context) {
			api.WriteError(c, kernel.WrapError(kind, "what the client reads", errors.New("s3cr3t")))
		})
		response := serve(engine, http.MethodGet, "/fail")
		result := problem(t, response, want.status, want.name)
		assert.Equal(t, "what the client reads", *result.Detail)
		assert.NotContains(t, response.Body.String(), "s3cr3t")
		assert.Nil(t, result.Errors)
	}

	engine, _ := router()
	engine.GET("/invalid", func(c *gin.Context) {
		api.WriteError(c, kernel.InvalidInput("Invalid task.", kernel.FieldError{Field: "type", Message: "unknown"}))
	})
	engine.GET("/unreadable", func(c *gin.Context) { api.WriteBadRequest(c, "The body is not valid JSON.") })

	invalid := problem(t, serve(engine, http.MethodGet, "/invalid"), 422, "invalid_input")
	require.NotNil(t, invalid.Errors)
	assert.Equal(t, []api.FieldError{{Field: "type", Message: "unknown"}}, *invalid.Errors)
	problem(t, serve(engine, http.MethodGet, "/unreadable"), 400, "bad_request")
}

// AC-009-05
func TestAC_009_05_InternalErrorsAndPanics(t *testing.T) {
	engine, logs := router()
	engine.GET("/error", func(c *gin.Context) { api.WriteError(c, errors.New("select s3cr3t-error")) })
	engine.GET("/internal", func(c *gin.Context) {
		api.WriteError(c, kernel.WrapError(kernel.KindInternal, "s3cr3t-message", errors.New("s3cr3t-cause")))
	})
	engine.GET("/panic", func(*gin.Context) { panic("s3cr3t-panic") })

	for path, cause := range map[string]string{
		"/error": "s3cr3t-error", "/internal": "s3cr3t-cause", "/panic": "s3cr3t-panic",
	} {
		logs.Reset()
		response := serve(engine, http.MethodGet, path, "request-1")
		problem(t, response, 500, "internal")
		assert.NotContains(t, response.Body.String(), "s3cr3t", path)
		assert.Contains(t, logs.String(), cause, path)
		assert.Contains(t, logs.String(), `"request_id":"request-1"`, path)
		assert.Equal(t, 1, strings.Count(logs.String(), "\n"), "one log line for "+path)
	}
}

// AC-009-06
func TestAC_009_06_RequestID(t *testing.T) {
	engine, _ := router()
	engine.GET("/ok", func(c *gin.Context) { c.String(200, kernel.RequestID(c.Request.Context())) })

	kept := "Abc-123_x.y"
	response := serve(engine, http.MethodGet, "/ok", kept)
	assert.Equal(t, kept, response.Header().Get("X-Request-ID"))
	assert.Equal(t, kept, response.Body.String(), "handlers see it in the context")
	longest := strings.Repeat("a", 128)
	assert.Equal(t, longest, serve(engine, http.MethodGet, "/missing", longest).Header().Get("X-Request-ID"))

	for _, rejected := range []string{"", strings.Repeat("a", 129), "with space", "line\nbreak", `"quote"`, "ñ"} {
		generated := serve(engine, http.MethodGet, "/ok", rejected).Header().Get("X-Request-ID")
		id, err := uuid.Parse(generated)
		require.NoError(t, err, "%q", rejected)
		assert.EqualValues(t, 7, id[6]>>4, "UUIDv7")
	}
}
