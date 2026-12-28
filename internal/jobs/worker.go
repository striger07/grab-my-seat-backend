package jobs

//Listening to Queues & Running Jobs
import (
	"context"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// A function signature contract.
// Every domain job handler just needs to accept a ctx
// and a jobID—the worker itself doesn't know or care
// whether the job imports theaters, sends emails, or processes refunds.
type HandlerFunc func(ctx context.Context, jobID string)

// Holds the Redis client (rdb) and a map
// (handlers) pairing each queueKey string to its HandlerFunc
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

// Stores the mapping in w.handlers[queueKey] = handler.
// In cmd/main.go, this is where you bind QueueBulkTheaters to venue.ProcessBulkTheaterJob
func (w *Worker) Register(queueKey string, handler HandlerFunc) {
	w.handlers[queueKey] = handler
}

// Loops over w.handlers and launches
// one goroutine per registered queue
// (go w.listen()), so multiple
// queues can run concurrently without blocking each other or the HTTP server.
func (w *Worker) Start(ctx context.Context) {
	for queueKey, handler := range w.handlers {
		go w.listen(ctx, queueKey, handler)
	}
}

// This is the consumer side.
// It sits quietly in the background waiting
// for Redis jobs and dispatches them
// to whichever domain function registered for that queue
func (w *Worker) listen(ctx context.Context, queueKey string, handler HandlerFunc) {
	log.Printf("[jobs] Worker listening on queue: %s", queueKey)
	//This keeps the waiter working forever.
	// After finishing one job,
	// it loops right back to the top
	// and waits for the next one—it never shuts down on its own.
	for {
		//Your HTTP handler uses LPush
		//to drop a jobID into the left side of the Redis list (queue:bulk_theaters).
		//BRPop stands for Blocking Right Pop. It pulls that jobID out from the right side.
		//If the queue is empty,
		//Go pauses right on this line and sleeps
		//(using almost zero CPU) until a new jobID arrives

		//If BRPop returned an error, there are two reasons why:-
		//1:-You stopped the server (Ctrl + C) → ctx.Err() != nil is true
		//cancel() was called in main.go, which cancelled ctx
		//The worker logs "Worker stopped" and executes return to exit cleanly.
		// 2:-Redis had a temporary hiccup (network blip or restart) → ctx.Err() is nil
		//We don't want the worker to die permanently or spam 10,000 error logs per second
		//So it logs the error, waits 2 seconds (time.Sleep),
		//and hits continue to jump back to the top of the for loop and try again.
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
		//res look like:-
		//res[0] = the queue name ("queue:bulk_theaters")
		//res[1] = the actual value

		//if len(res) < 2 { continue } — a quick guard
		//just in case Redis returned something
		//unexpected so res[1] can never crash
		//the program with an "index out of range" panic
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
