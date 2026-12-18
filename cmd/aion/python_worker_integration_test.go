//go:build integration

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pythonProcess is the real Python worker, started from the environment that `make python-env` builds.
type pythonProcess struct {
	command *exec.Cmd
	logs    *syncBuffer
	done    chan error
}

func startPython(t *testing.T, grpcAddr string, id uuid.UUID, extra ...string) *pythonProcess {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	python := filepath.Join(root, "bin", "pyworker", "bin", "python")
	require.FileExists(t, python, "run make python-env first")
	command := exec.Command(python, "-m", "aion_worker")
	command.Dir = filepath.Join(root, "workers", "python")
	command.Env = append(os.Environ(),
		"AION_GATEWAY_ADDR="+grpcAddr, "AION_GATEWAY_TOKEN="+gatewayToken, "AION_WORKER_ID="+id.String(),
		"AION_WORKER_CONCURRENCY=2", "AION_SHUTDOWN_GRACE=5s", "AION_LOG_LEVEL=debug",
		"AION_HANDLER_MODULES=support.e2e_handlers", "PYTHONPATH=tests", "PYTHONUNBUFFERED=1",
	)
	command.Env = append(command.Env, extra...) // a later value wins
	logs := &syncBuffer{}
	command.Stdout, command.Stderr = logs, logs
	require.NoError(t, command.Start())
	p := &pythonProcess{command: command, logs: logs, done: make(chan error, 1)}
	go func() { p.done <- command.Wait() }()
	t.Cleanup(func() { _ = command.Process.Kill() })
	return p
}

// stop sends SIGTERM and returns the exit code.
func (p *pythonProcess) stop(t *testing.T) int {
	t.Helper()
	require.NoError(t, p.command.Process.Signal(syscall.SIGTERM))
	select {
	case err := <-p.done:
		if err == nil {
			return 0
		}
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode()
		}
		require.NoError(t, err)
	case <-time.After(30 * time.Second):
		require.FailNow(t, "the Python worker did not stop", "%s", p.logs.String())
	}
	return -1
}

// AC-037-14
func TestAC_037_14_ARealPythonWorkerRunsTasksOfTheRealGateway(t *testing.T) {
	rig := newRelayRig(t)
	api, _ := startAPI(t, rig.values(nil))
	startRole(t, "scheduler", rig.values(nil))
	_, _, addr := startGateway(t, rig, map[string]string{"AION_HEARTBEAT_INTERVAL": "1s", "AION_HEARTBEAT_MISSES": "5"})
	id := uuid.New()
	python := startPython(t, addr, id)

	rig.waitWorker(t, id, "active")
	row := rig.workers(t)[id]
	assert.Equal(t, "python", row.Runtime)
	assert.Equal(t, 2, row.Concurrency)

	ok := rig.pythonJob(t, func(s *relaySeed) { s.Payload, s.MaxRetries, s.Timeout = `{"mode":"ok"}`, 0, 120 })
	rig.waitFor(t, ok, "succeeded")
	assert.JSONEq(t, `{"echo":{"mode":"ok"},"attempt":1}`, rig.result(t, ok))
	assert.Equal(t, id.String(), rig.text(t, `select worker_id::text from executions where task_id = $1`, ok))

	retryable := rig.pythonJob(t, func(s *relaySeed) { s.Payload, s.MaxRetries, s.Timeout = `{"mode":"retryable"}`, 0, 120 })
	rig.waitFor(t, retryable, "dead")
	assert.Equal(t, "1:retryable_error", rig.executions(t, retryable))
	assert.Equal(t, "try again later", rig.lastError(t, retryable))

	permanent := rig.pythonJob(t, func(s *relaySeed) { s.Payload, s.MaxRetries, s.Timeout = `{"mode":"permanent"}`, 5, 120 })
	rig.waitFor(t, permanent, "failed")
	assert.Equal(t, "1:permanent_error", rig.executions(t, permanent))
	assert.Equal(t, "this input can never work", rig.lastError(t, permanent))

	waiting := rig.pythonJob(t, func(s *relaySeed) { s.Payload, s.MaxRetries, s.Timeout = `{"mode":"wait"}`, 3, 120 })
	rig.waitFor(t, waiting, "running")
	code, body := cancelCall(t, api, waiting)
	require.Equal(t, 202, code, body)
	rig.waitFor(t, waiting, "cancelled")
	assert.Equal(t, "1:cancelled", rig.executions(t, waiting))

	assert.Equal(t, 0, python.stop(t), python.logs.String())
	rig.waitWorker(t, id, "stopped")
	for _, secret := range []string{gatewayToken, "this input can never work", "try again later"} {
		assert.NotContains(t, python.logs.String(), secret)
	}
}
