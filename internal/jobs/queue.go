package jobs

///This is the producer side.
// Any domain handler calls this when it wants
//  work done in the background instead of making the user wait.
import (
	"context"

	"github.com/redis/go-redis/v9"
)

// A single shared constant for the Redis list name.
// Keeping queue names here prevents typos between
// the code that pushes jobs and the worker that reads them
const (
	QueueBulkTheaters = "queue:bulk_theaters"
)

// Calls rdb.LPush(ctx, queueKey, jobID) to add
// the jobID to the left side of the Redis list.
// Paired with the worker's BRPop (which pops from the right side),
// this gives you a FIFO (first-in, first-out) queue.
func Enqueue(ctx context.Context, rdb *redis.Client, queueKey string, jobID string) error {
	return rdb.LPush(ctx, queueKey, jobID).Err()
}
