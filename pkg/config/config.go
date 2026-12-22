package config

import (
	"log"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	Port              string
	DatabaseURL       string
	JWTSecret         string
	PayUKey           string
	PayUSalt          string
	PayUBaseURL       string
	FrontendURL       string
	GoogleClient      string
	RedisAddr         string
	SendGridAPIKey    string
	SendGridFromEmail string
}

// Load reads the environment variables
// from the .env file and returns a Config struct with the values.
// If the .env file is not found, it will read the environment variables directly.
func Load() *Config {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, reading env variables direclty")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	payuURL := os.Getenv("PAYU_BASE_URL")
	if payuURL == "" {
		payuURL = "https://test.payu.in/_payment"
	}
	frontendURL := os.Getenv("FRONT_END_URL")
	if frontendURL == "" {
		frontendURL = "http://localhost:5173"
	}
	//It checks your environment variables (or .env file) for REDIS_ADDR

	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	// passed config as a reference so that we can access real value not copied value
	return &Config{
		Port:              port,
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		JWTSecret:         os.Getenv("JWT_SECRET"),
		PayUKey:           os.Getenv("TEST_KEY"),
		PayUSalt:          os.Getenv("PAYU_SALT"),
		PayUBaseURL:       payuURL,
		FrontendURL:       frontendURL,
		GoogleClient:      os.Getenv("GOOGLE_CLIENT_ID"),
		RedisAddr:         redisAddr,
		SendGridAPIKey:    os.Getenv("SENDGRID_API_KEY"),
		SendGridFromEmail: os.Getenv("SENDGRID_FROM_EMAIL"),
	}
}
