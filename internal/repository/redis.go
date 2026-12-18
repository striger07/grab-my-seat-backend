package repository

import (
	"context"

	"github.com/redis/go-redis/v9"
)

// redis.go takes that addr string
//
//	from config.go (passed in from main.go as
//
// config.InitRedis(cfg.RedisAddr)) and opens the actual live connection:
func InitRedis(addr string) *redis.Client {
	//redis.NewClient(&redis.Options{ Addr: addr })
	//  creates a Redis client configured
	// to talk to that address (and manages a connection pool under the hood).
	rdb := redis.NewClient(&redis.Options{
		Addr: addr,
	})
	//rdb.Ping(context.Background()).Err() sends
	//  a quick PING command to Redis right
	// at startup to verify Redis is actually running and reachable
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		panic("failed to connect to Redis: " + err.Error())
	}
	return rdb
}
