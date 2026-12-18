package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
)

// AC-036-01
func TestAC_036_01_GatewaySettings(t *testing.T) {
	got, err := config.LoadGateway(lookup(map[string]string{"AION_GATEWAY_TOKEN": "t0ken"}))
	require.NoError(t, err)
	assert.Equal(t, config.Gateway{Addr: "127.0.0.1:50061", Token: "t0ken"}, got)

	got, err = config.LoadGateway(lookup(map[string]string{"AION_GATEWAY_TOKEN": "t0ken", "AION_GATEWAY_GRPC_ADDR": ":50051"}))
	require.NoError(t, err)
	assert.Equal(t, ":50051", got.Addr)
}

// AC-036-01
func TestAC_036_01_TheTokenIsRequiredAndNeverShown(t *testing.T) {
	_, err := config.LoadGateway(lookup(nil))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AION_GATEWAY_TOKEN")

	_, err = config.LoadGateway(lookup(map[string]string{"AION_GATEWAY_TOKEN": "s3cr3t", "AION_GATEWAY_GRPC_ADDR": "s3cr3t-no-port"}))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "AION_GATEWAY_GRPC_ADDR")
	assert.NotContains(t, err.Error(), "s3cr3t")
}
