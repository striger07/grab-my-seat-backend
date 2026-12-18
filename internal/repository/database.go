package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func ConnectDB(databaseUrl string) (*pgxpool.Pool, error) {
	//try to connect with ps within 5 second
	// if is is connected within 5  seconds very well
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	//parses your db_url from .env(checks username,password,port and database name)
	pool, err := pgxpool.New(ctx, databaseUrl)
	if err != nil {
		return nil, fmt.Errorf("cant create connection pool:%w", err)
	}
	//ping forces go to send an immediate test packet to ps
	//if our ps service is stopped or password in env is incorrect
	//it catches it and right at startup so main can prevent the exact error
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("unable to ping database:%w", err)
	}
	return pool, nil

}
