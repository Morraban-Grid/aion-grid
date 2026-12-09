package asynqadapter_test

import (
	"context"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	asynqadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/asynq"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// AC-017-10
func TestAC_017_10_BrokerDown(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", Password: "s3cr3t-redis", MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	broker := asynqadapter.NewBroker(client)
	queue, err := domain.NewQueue("go", "default")
	require.NoError(t, err)
	job := domain.Job{TaskID: "t1", Type: "chaos.run", Queue: queue, Payload: []byte(`{}`), Timeout: time.Minute}

	for name, call := range map[string]func() error{
		"enqueue": func() error { return broker.Enqueue(context.Background(), job) },
		"remove":  func() error { return broker.Remove(context.Background(), queue, "t1") },
	} {
		err := call()
		require.Error(t, err, name)
		assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err), name)
		var shown *kernel.Error
		require.ErrorAs(t, err, &shown, name)
		assert.NotContains(t, shown.Message, "127.0.0.1", name)
		assert.NotContains(t, err.Error(), "s3cr3t", name)
	}
}

func TestEnqueueRefusesAnInvalidJobBeforeRedis(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	err := asynqadapter.NewBroker(client).Enqueue(context.Background(), domain.Job{})
	require.Error(t, err)
	assert.Equal(t, kernel.KindInvalidInput, kernel.KindOf(err), "not unavailable: Redis was not used")
}
