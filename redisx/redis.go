// Package redisx exposes the go-zero Redis client for project components to share.
package redisx

import "github.com/zeromicro/go-zero/core/stores/redis"

type Config = redis.RedisConf
type Client = redis.Redis

func New(cfg Config, opts ...redis.Option) (*Client, error) {
	return redis.NewRedis(cfg, opts...)
}

func MustNew(cfg Config, opts ...redis.Option) *Client {
	return redis.MustNewRedis(cfg, opts...)
}
