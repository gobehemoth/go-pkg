// Package redisx configures a shared Redis client for project components.
package redisx

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

type Config struct {
	Host     string
	Port     int
	Db       int    `json:",optional"`
	UserName string `json:",optional"`
	PassWord string `json:",optional"`
	UseSsl   bool   `json:",optional"`
}

type Client = redis.Client

// New creates the client and checks the configured connection.
func New(cfg Config) (*Client, error) {
	options, err := cfg.options()
	if err != nil {
		return nil, err
	}
	client := redis.NewClient(options)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redisx: connect to %s (DB %d): %w", options.Addr, cfg.Db, err)
	}
	return client, nil
}

func MustNew(cfg Config) *Client {
	client, err := New(cfg)
	if err != nil {
		panic(err)
	}
	return client
}

func (cfg Config) options() (*redis.Options, error) {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return nil, fmt.Errorf("redisx: Host is required")
	}
	if strings.Contains(host, ":") {
		if _, err := netip.ParseAddr(host); err != nil {
			return nil, fmt.Errorf("redisx: Host must be a hostname or IP address without a port")
		}
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("redisx: Port must be between 1 and 65535")
	}
	if cfg.Db < 0 {
		return nil, fmt.Errorf("redisx: Db cannot be negative")
	}
	options := &redis.Options{
		Addr:                  net.JoinHostPort(host, strconv.Itoa(cfg.Port)),
		DB:                    cfg.Db,
		Username:              cfg.UserName,
		Password:              cfg.PassWord,
		ContextTimeoutEnabled: true,
	}
	if cfg.UseSsl {
		options.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return options, nil
}
