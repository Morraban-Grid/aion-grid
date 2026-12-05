package httpserver_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/httpserver"
)

// AC-007-06: an open request is finished before the server stops.
func TestServeFinishesOpenRequests(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	started, release := make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})
	ctx, cancel := context.WithCancel(context.Background())
	stopping, served := make(chan struct{}), make(chan error, 1)
	go func() {
		served <- httpserver.Serve(ctx, listener, handler, 10*time.Second, func() { close(stopping) })
	}()

	body := make(chan string, 1)
	go func() {
		response, err := http.Get("http://" + listener.Addr().String())
		if err != nil {
			body <- err.Error()
			return
		}
		defer func() { _ = response.Body.Close() }()
		data, _ := io.ReadAll(response.Body)
		body <- string(data)
	}()

	<-started
	cancel()
	<-stopping
	close(release)
	assert.Equal(t, "done", <-body)
	assert.NoError(t, <-served)
}

// AC-007-06: the grace period bounds the stop.
func TestServeGivesUpAfterTheGrace(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { close(started); <-release })
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- httpserver.Serve(ctx, listener, handler, 50*time.Millisecond, func() {}) }()
	go func() {
		if response, err := http.Get("http://" + listener.Addr().String()); err == nil {
			_ = response.Body.Close()
		}
	}()

	<-started
	cancel()
	select {
	case err := <-served:
		assert.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not stop")
	}
}
