package jobs

//Listening to Queues & Running Jobs
import (
	"context"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// This defines a custom function type
// Any function in your codebase that
// takes (context.Context, string) and returns nothing satisfies HandlerFunc
// This keeps worker.go decoupled from your domain logic.
// The worker doesn't import venue, pgxpool, or mailer
// In cmd/main.go, you wrap ProcessBulkTheaterJob inside a closure
// (func(ctx context.Context, jobID string) { ... })
// so it matches this exact signature while still having access to pgPool and m
type HandlerFunc func(ctx context.Context, jobID string)

// handlers: A lookup table mapping a queue name
// (e.g., "queue:bulk_theaters") to the function that processes it
// make(map[string]HandlerFunc) initializes
// the map so writing to it in Register
// doesn't panic with assignment to entry in nil map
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

// Simply stores the queue-to-function pair in the map.
// Nothing starts running yet—this is setup done before the worker begins listening
func (w *Worker) Register(queueKey string, handler HandlerFunc) {
	w.handlers[queueKey] = handler
}

// Iterates through every registered queue
// and spawns a separate goroutine (go w.listen(...)) for each one
// Because of go, Start returns immediately
// and does not block your Gin HTTP server from starting
// If you later add a second queue
// (e.g., "queue:bulk_movies"),
// it gets its own goroutine and won't block "queue:bulk_theaters"
func (w *Worker) Start(ctx context.Context) {
	for queueKey, handler := range w.handlers {
		go w.listen(ctx, queueKey, handler)
	}
}

func (w *Worker) listen(ctx context.Context, queueKey string, handler HandlerFunc) {
	log.Printf("[jobs] Worker listening on queue: %s", queueKey)
	//An infinite loop so this goroutine stays alive
	//for the lifetime of the server, handling one job after another
	for {
		//B = Blocking: If the Redis list is empty,
		//Redis holds the connection open and this
		//goroutine sleeps (almost zero CPU, no polling spam) until a jobID is pushed.
		//RPop = Right Pop: Pulls from the right end of the list.
		//Since Enqueue uses LPush (left end), jobs are processed FIFO (first-in, first-out)
		//0 = Timeout: 0 means block indefinitely until an item arrives or ctx is canceled.
		res, err := w.rdb.BRPop(ctx, 0, queueKey).Result()
		if err != nil {
			//Graceful shutdown (ctx.Err() != nil):
			//You stopped the server (Ctrl+C or Render restart),
			//cancel() ran in main.go, and BRPop aborted.
			//The goroutine logs and returns cleanly
			if ctx.Err() != nil {
				log.Printf("[jobs] Worker stopped for queue: %s", queueKey)
				return
			}
			log.Printf("[jobs] Redis BRPop error on %s: %v", queueKey, err)
			//Temporary Redis/network issue
			//(ctx.Err() == nil): Redis restarted or
			//briefly dropped the connection.
			//Sleeping 2 * time.Second prevents a tight
			//error loop from flooding your logs and
			//burning CPU while Redis recovers.
			// continue jumps back to the top of for and retries
			time.Sleep(2 * time.Second)
			continue
		}
		//BRPop returns a 2-element slice:
		//res[0] is the queue key ("queue:bulk_theaters"),
		//res[1] is the value (jobID)
		if len(res) < 2 {
			continue
		}
		jobID := res[1]
		handler(ctx, jobID)
	}
}

//Idle: listen() is paused on BRPop, waiting.
// Admin clicks Upload CSV: BulkUploadTheaters pushes "job-123" into Redis.
// Wake up: BRPop immediately unblocks and returns ["queue:bulk_theaters", "job-123"].
// Extract: jobID becomes "job-123".
// Execute: handler(ctx, "job-123") runs ProcessBulkTheaterJob.
// Repeat: Loop restarts and pauses on BRPop again.
