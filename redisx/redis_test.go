package redisx

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestNewRejectsMissingHost(t *testing.T) {
	if _, err := New(Config{Type: "node"}); err == nil {
		t.Fatal("New must reject a missing host")
	}
}

func TestRedisClient(t *testing.T) {
	server := miniredis.RunT(t)
	var cfg Config
	if err := conf.LoadFromYamlBytes([]byte("Host: "+server.Addr()+"\nNonBlock: false\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	client := MustNew(cfg)
	ctx := context.Background()

	if err := client.SetexCtx(ctx, "expiring", "value", 10); err != nil {
		t.Fatal(err)
	}
	if got, err := client.GetCtx(ctx, "expiring"); err != nil || got != "value" {
		t.Fatalf("GetCtx = %q, %v; want value", got, err)
	}
	server.FastForward(10 * time.Second)
	if got, err := client.GetCtx(ctx, "expiring"); err != nil || got != "" {
		t.Fatalf("GetCtx after expiration = %q, %v; want empty", got, err)
	}

	if err := client.SetCtx(ctx, "deleted", "value"); err != nil {
		t.Fatal(err)
	}
	if count, err := client.DelCtx(ctx, "deleted"); err != nil || count != 1 {
		t.Fatalf("DelCtx = %d, %v; want one deleted key", count, err)
	}
}
