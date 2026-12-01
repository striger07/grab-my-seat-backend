package main

import (
	"log"
	"movie-booking-backend/config"
	"movie-booking-backend/routes"
)

func main() {
	cfg := config.Load()
	db, err := config.ConnectDB(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to connect to database:%v", err)
	}
	defer db.Close()

	rdb := config.InitRedis(cfg.RedisAddr)
	defer rdb.Close()

	router := routes.SetupRouter(db, rdb, cfg)
	log.Printf("server started on port %s...", cfg.Port)

	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Failed to start server :%v", err)
	}
}
