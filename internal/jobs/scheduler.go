package jobs

import (
	"context"
	"log"
	"time"
)

type ScheduledTask struct {
	Name     string
	Interval time.Duration
	Run      func(ctx context.Context)
}

type Scheduler struct {
	tasks []ScheduledTask
}

func NewScheduler() *Scheduler {
	return &Scheduler{}
}

func (s *Scheduler) Add(name string, interval time.Duration, fn func(ctx context.Context)) {
	s.tasks = append(s.tasks, ScheduledTask{
		Name:     name,
		Interval: interval,
		Run:      fn,
	})
}

// Start runs every registered periodic task in its own goroutine until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	for _, task := range s.tasks {
		t := task
		go func() {
			log.Printf("[jobs] Scheduler started task '%s' (every %s)", t.Name, t.Interval)
			ticker := time.NewTicker(t.Interval)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					log.Printf("[jobs] Scheduler stopped task '%s'", t.Name)
					return
				case <-ticker.C:
					t.Run(ctx)
				}
			}
		}()
	}
}
