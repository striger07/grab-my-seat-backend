package jobs

import (
	"context"

	"github.com/redis/go-redis/v9"
)

const (
	QueueBulkTheaters = "queue:bulk_theaters"
)

// Enqueue pushes a jobID onto the left side of the given Redis queue list.
func Enqueue(ctx context.Context, rdb *redis.Client, queueKey string, jobID string) error {
	return rdb.LPush(ctx, queueKey, jobID).Err()
}
