package jobs

import (
	"context"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// HandlerFunc is implemented by each domain (e.g., venue.ProcessBulkTheaterJob).
type HandlerFunc func(ctx context.Context, jobID string)

type Worker struct {
	rdb      *redis.Client
	handlers map[string]HandlerFunc
}

func NewWorker(rdb *redis.Client) *Worker {
	return &Worker{
		rdb:      rdb,
		handlers: make(map[string]HandlerFunc),
	}
}

// Register binds a Redis queue key to a domain job handler.
func (w *Worker) Register(queueKey string, handler HandlerFunc) {
	w.handlers[queueKey] = handler
}

// Start launches one goroutine per registered queue so jobs run concurrently in the background.
func (w *Worker) Start(ctx context.Context) {
	for queueKey, handler := range w.handlers {
		go w.listen(ctx, queueKey, handler)
	}
}

func (w *Worker) listen(ctx context.Context, queueKey string, handler HandlerFunc) {
	log.Printf("[jobs] Worker listening on queue: %s", queueKey)
	for {
		res, err := w.rdb.BRPop(ctx, 0, queueKey).Result()
		if err != nil {
			if ctx.Err() != nil {
				log.Printf("[jobs] Worker stopped for queue: %s", queueKey)
				return
			}
			log.Printf("[jobs] Redis BRPop error on %s: %v", queueKey, err)
			time.Sleep(2 * time.Second)
			continue
		}
		if len(res) < 2 {
			continue
		}
		jobID := res[1]
		handler(ctx, jobID)
	}
}
