package taskqueue

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"

	"github.com/redis/go-redis/v9"
)

type Config struct {
	Addr     string // DNS name and TLS port, for example master.example:6380
	Password string
	CAFile   string
}

// Open verifies the Selectel CA, the Redis DNS name, credentials, and PING.
// The caller owns the returned client and must close it.
func Open(ctx context.Context, config Config) (*redis.Client, error) {
	if config.Addr == "" || config.Password == "" || config.CAFile == "" {
		return nil, errors.New("Redis address, password, and CA file are required")
	}
	host, _, err := net.SplitHostPort(config.Addr)
	if err != nil {
		return nil, fmt.Errorf("invalid Redis address: %w", err)
	}
	certificate, err := os.ReadFile(config.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read Redis CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certificate) {
		return nil, errors.New("Redis CA file contains no valid certificates")
	}

	client := redis.NewClient(&redis.Options{
		Addr:     config.Addr,
		Password: config.Password,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    roots,
			ServerName: host,
		},
	})
	if err := client.Ping(ctx).Err(); err != nil {
		client.Close()
		return nil, fmt.Errorf("Redis PING: %w", err)
	}
	return client, nil
}
