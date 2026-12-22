package main

import (
	"context"
	"errors"
	"log"
	"movie-booking-backend/cmd/api"
	"movie-booking-backend/internal/db"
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
	//config loading so that we can access env variables
	cfg := config.Load()
	// connecting the database
	pgPool, err := db.ConnectDB(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to connect to database:%v", err)
	}
	defer pgPool.Close()

	//running migrations
	runMigrations(cfg.DatabaseURL)

	//getting redis address
	rdb := db.InitRedis(cfg.RedisAddr)
	defer rdb.Close()

	//initializing sendgrid mailer and starting bulk theater background worker
	m := mailer.NewMailer(cfg.SendGridAPIKey, cfg.SendGridFromEmail)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go venue.StartBulkTheaterWorker(ctx, pgPool, rdb, m)

	//creating router with api setuprouter functuon
	router := api.SetupRouter(pgPool, rdb, cfg)
	log.Printf("server started on port %s...", cfg.Port)

	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Failed to start server :%v", err)
	}
}
