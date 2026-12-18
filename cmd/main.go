package main

import (
	"errors"
	"log"
	"movie-booking-backend/internal/repository"
	"movie-booking-backend/internal/routes"
	"movie-booking-backend/pkg/config"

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
	cfg := config.Load()
	db, err := repository.ConnectDB(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to connect to database:%v", err)
	}
	defer db.Close()

	runMigrations(cfg.DatabaseURL)

	rdb := repository.InitRedis(cfg.RedisAddr)
	defer rdb.Close()

	router := routes.SetupRouter(db, rdb, cfg)
	log.Printf("server started on port %s...", cfg.Port)

	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Failed to start server :%v", err)
	}
}
