package config

import (
	"errors"
	"fmt"
	"net"
)

// Gateway holds the settings that only the role gateway needs (ADR-0129, ADR-0130).
type Gateway struct {
	// Addr is where the gRPC server listens. The default fits a local run; Kubernetes uses :50051.
	Addr string
	// Token is the secret that the Python workers send. It is never shown.
	Token string
}

// LoadGateway reads AION_GATEWAY_GRPC_ADDR and AION_GATEWAY_TOKEN. The error names every wrong
// variable and never repeats a value.
func LoadGateway(lookup func(string) (string, bool)) (Gateway, error) {
	l := &loader{lookup: lookup}
	gateway := Gateway{
		Addr:  read(l, "AION_GATEWAY_GRPC_ADDR", "127.0.0.1:50061", parseListenAddr),
		Token: read(l, "AION_GATEWAY_TOKEN", "", parseRequired),
	}
	if err := errors.Join(l.errs...); err != nil {
		return Gateway{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return gateway, nil
}

func parseListenAddr(value string) (string, error) {
	if _, _, err := net.SplitHostPort(value); err != nil {
		return "", errors.New("expected host:port")
	}
	return value, nil
}
