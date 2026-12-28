package main

import (
	"context"
	"errors"
	"log"
	"movie-booking-backend/cmd/api"
	"movie-booking-backend/internal/db"
	"movie-booking-backend/internal/jobs"
	"movie-booking-backend/internal/venue"
	"movie-booking-backend/pkg/config"
	"movie-booking-backend/pkg/mailer"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func runMigrations(databaseURL string) {
	m, err := migrate.New("file://migrations", databaseURL)
	if err != nil {
		log.Fatalf("Migration init failed: %v", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if srcErr != nil {
			log.Printf("Migration source close error: %v", srcErr)
		}
		if dbErr != nil {
			log.Printf("Migration db close error: %v", dbErr)
		}
	}()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		log.Fatalf("Migration failed: %v", err)
	}
	log.Println("Database migrations applied successfully")
}

func main() {
	// Config loading so that we can access env variables
	cfg := config.Load()

	// Connecting to the database
	pgPool, err := db.ConnectDB(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to connect to database:%v", err)
	}
	defer pgPool.Close()

	// Running migrations
	runMigrations(cfg.DatabaseURL)

	// Getting Redis client
	rdb := db.InitRedis(cfg.RedisAddr)
	defer rdb.Close()

	// Initializing SendGrid mailer
	m := mailer.NewMailer(cfg.SendGridAPIKey, cfg.SendGridFromEmail)

	// Initialize and start shared background worker
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	//creates a shared worker instance
	worker := jobs.NewWorker(rdb)
	//registers the queue-to-handler mapping
	worker.Register(jobs.QueueBulkTheaters, func(ctx context.Context, jobID string) {
		venue.ProcessBulkTheaterJob(ctx, pgPool, m, jobID)
	})
	//spawns a background goroutine running w.listen(...) for each registered queue.
	//listen() blocks on Redis 
	// BRPop(ctx, 0, "queue:bulk_theaters"), using near-zero CPU while waiting for a job
	worker.Start(ctx)

	// Creating router with api.SetupRouter function
	router := api.SetupRouter(pgPool, rdb, cfg)
	log.Printf("server started on port %s...", cfg.Port)

	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Failed to start server :%v", err)
	}
}
