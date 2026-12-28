package redisx

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestNewRejectsMissingHost(t *testing.T) {
	if _, err := New(Config{Port: 6379}); err == nil {
		t.Fatal("New must reject a missing host")
	}
}

func TestNewRejectsLegacyAddress(t *testing.T) {
	if _, err := New(Config{Host: "127.0.0.1:6379", Port: 6379}); err == nil {
		t.Fatal("New must reject Host with an embedded port")
	}
}

func TestTLSOptions(t *testing.T) {
	opts, err := (Config{Host: "::1", Port: 6380, UseSsl: true}).options()
	if err != nil {
		t.Fatal(err)
	}
	if opts.Addr != "[::1]:6380" || opts.TLSConfig == nil || opts.TLSConfig.InsecureSkipVerify {
		t.Fatal("expected the configured IPv6 address and TLS certificate verification")
	}
}

func TestRedisClient(t *testing.T) {
	server := miniredis.RunT(t)
	server.RequireUserAuth("session-user", "test-password")
	var cfg Config
	yaml := fmt.Sprintf("Host: %q\nPort: %s\nDb: 3\nUserName: session-user\nPassWord: test-password\nUseSsl: false\n", server.Host(), server.Port())
	if err := conf.LoadFromYamlBytes([]byte(yaml), &cfg); err != nil {
		t.Fatal(err)
	}
	client := MustNew(cfg)
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()

	if err := client.Set(ctx, "expiring", "value", 10*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	if got, err := client.Get(ctx, "expiring").Result(); err != nil || got != "value" {
		t.Fatalf("Get = %q, %v; want value", got, err)
	}
	if !server.DB(3).Exists("expiring") || server.DB(0).Exists("expiring") {
		t.Fatal("key must be written only to the configured database")
	}
	server.FastForward(10 * time.Second)
	if server.DB(3).Exists("expiring") {
		t.Fatal("key must expire")
	}

	if err := client.Set(ctx, "deleted", "value", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if count, err := client.Del(ctx, "deleted").Result(); err != nil || count != 1 {
		t.Fatalf("Del = %d, %v; want one deleted key", count, err)
	}

	cfg.PassWord = "incorrect"
	if invalidClient, err := New(cfg); err == nil {
		_ = invalidClient.Close()
		t.Fatal("New must reject invalid credentials")
	}
}
