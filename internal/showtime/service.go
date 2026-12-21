package showtime

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// ServiceError maps domain/service failures to HTTP status codes for the handler.
type ServiceError struct {
	Status  int
	Message string
	Err     error
}

func (e *ServiceError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "internal server error"
}

func (e *ServiceError) Unwrap() error {
	return e.Err
}

type ShowtimeService struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

func NewShowtimeService(db *pgxpool.Pool, rdb *redis.Client) *ShowtimeService {
	return &ShowtimeService{DB: db, RDB: rdb}
}

type ShowtimeRequest struct {
	MovieID    string             `json:"movie_id"`
	ScreenID   string             `json:"screen_id" binding:"required"`
	StartTime  string             `json:"start_time" binding:"required"`
	Language   string             `json:"language" binding:"required"`
	Format     string             `json:"format" binding:"required"`
	Price      float64            `json:"price"`
	TierPrices map[string]float64 `json:"tier_prices"`
}

func (s *ShowtimeService) CreateShowtime(ctx context.Context, req ShowtimeRequest) (*ShowTime, error) {
	if strings.TrimSpace(req.MovieID) == "" {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "movie_id is required"}
	}
	if req.Price <= 0 && len(req.TierPrices) == 0 {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Price or tier_prices is required"}
	}
	parsedTime, err := time.Parse(time.RFC3339, strings.TrimSpace(req.StartTime))
	if err != nil {
		return nil, &ServiceError{
			Status:  http.StatusBadRequest,
			Message: "Invalid start_time format. Use ISO-8601 / RFC3339 (e.g. 2026-11-22T18:30:00+05:30)",
			Err:     err,
		}
	}
	ist := time.FixedZone("IST", 5*60*60+30*60)
	parsedTime = parsedTime.In(ist)
	now := time.Now().In(ist)
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ist)
	if parsedTime.Before(startOfToday) {
		return nil, &ServiceError{
			Status:  http.StatusBadRequest,
			Message: "Showtime and seats cannot be created before today's date",
		}
	}

	showtime := ShowTime{
		MovieID:    strings.TrimSpace(req.MovieID),
		ScreenID:   strings.TrimSpace(req.ScreenID),
		StartTime:  parsedTime,
		Language:   strings.TrimSpace(req.Language),
		Format:     strings.TrimSpace(req.Format),
		Price:      req.Price,
		TierPrices: req.TierPrices,
	}

	if err := CreateShowtime(ctx, s.DB, &showtime); err != nil {
		var pgErr *pgconn.PgError
		//pgErr.Code == "23503" (foreign_key_violation):
		// movie_id or screen_id does not exist → 400 Bad Request.
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, &ServiceError{
				Status:  http.StatusBadRequest,
				Message: "Invalid movie_id or screen_id: record does not exist",
				Err:     err,
			}
		}
		//pgErr.Code == "23P01" (exclusion_violation)
		//  or "screen time collision": Overlaps an existing
		// screening on the same screen → 409 Conflict.
		if (errors.As(err, &pgErr) && pgErr.Code == "23P01") || strings.HasPrefix(err.Error(), "screen time collision") {
			return nil, &ServiceError{Status: http.StatusConflict, Message: err.Error(), Err: err}
		}
		if err.Error() == "screen has no seats configured" || err.Error() == "movie not found" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: err.Error(), Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "failed to create showtime", Err: err}
	}

	return &showtime, nil
}

func (s *ShowtimeService) UpdateShowtime(ctx context.Context, showtimeID string, req ShowtimeRequest) (*ShowTime, error) {
	if showtimeID == "" {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Showtime ID is required"}
	}
	if req.Price <= 0 && len(req.TierPrices) == 0 {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Price or tier_prices is required"}
	}
	parsedTime, err := time.Parse(time.RFC3339, strings.TrimSpace(req.StartTime))
	if err != nil {
		return nil, &ServiceError{
			Status:  http.StatusBadRequest,
			Message: "Invalid start_time format. Use ISO-8601 / RFC3339",
			Err:     err,
		}
	}
	ist := time.FixedZone("IST", 5*60*60+30*60)
	parsedTime = parsedTime.In(ist)

	showtime := ShowTime{
		ID:         showtimeID,
		MovieID:    strings.TrimSpace(req.MovieID),
		ScreenID:   strings.TrimSpace(req.ScreenID),
		StartTime:  parsedTime,
		Language:   strings.TrimSpace(req.Language),
		Format:     strings.TrimSpace(req.Format),
		Price:      req.Price,
		TierPrices: req.TierPrices,
	}

	if err := UpdateShowtime(ctx, s.DB, &showtime); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ServiceError{Status: http.StatusNotFound, Message: "Showtime not found", Err: err}
		}
		var pgErr *pgconn.PgError
		//23503 → 400 Bad Request (invalid movie_id or screen_id).
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, &ServiceError{
				Status:  http.StatusBadRequest,
				Message: "Invalid movie_id or screen_id: record does not exist",
				Err:     err,
			}
		}
		// 23P01 or "screen time collision" → 409 Conflict (time overlap with another screening).
		if (errors.As(err, &pgErr) && pgErr.Code == "23P01") || strings.HasPrefix(err.Error(), "screen time collision") {
			return nil, &ServiceError{Status: http.StatusConflict, Message: err.Error(), Err: err}
		}
		if strings.HasPrefix(err.Error(), "cannot change screen") || err.Error() == "screen has no seats configured" || err.Error() == "movie not found" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: err.Error(), Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "failed to update showtime", Err: err}
	}

	return &showtime, nil
}

func (s *ShowtimeService) GetShowtimesbyMovie(ctx context.Context, movieID, rawCityID, rawDate, rawIncludePast string) ([]ShowtimeWithVenue, error) {
	cityID := 0
	if cityIDStr := strings.TrimSpace(rawCityID); cityIDStr != "" {
		parsed, err := strconv.Atoi(cityIDStr)
		if err != nil || parsed < 1 {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid city_id query parameter", Err: err}
		}
		cityID = parsed
	}
	date := strings.TrimSpace(rawDate)
	if date != "" {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid date format, use YYYY-MM-DD", Err: err}
		}
	}
	includePast := strings.EqualFold(strings.TrimSpace(rawIncludePast), "true")
	showtimes, err := GetShowtimesbyMovie(ctx, s.DB, movieID, cityID, date, includePast)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "failed to fetch showtimes", Err: err}
	}
	return showtimes, nil
}

func (s *ShowtimeService) GetShowtimeSeats(ctx context.Context, showtimeID string) (*ShowtimeWithVenue, []ShowtimeSeatView, error) {
	seats, err := GetShowtimeSeats(ctx, s.DB, s.RDB, showtimeID)
	if err != nil {
		return nil, nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch showtime seats", Err: err}
	}
	showtime, _ := GetShowtimeByID(ctx, s.DB, showtimeID)
	return showtime, seats, nil
}

// SubscribeSeats opens a dedicated Pub/Sub subscription on the topic channel
// for that specific showtime.
func (s *ShowtimeService) SubscribeSeats(ctx context.Context, showtimeID string) *redis.PubSub {
	return s.RDB.Subscribe(ctx, "showtime:"+showtimeID)
}

func (s *ShowtimeService) DeleteShowtime(ctx context.Context, showtimeID string) error {
	if showtimeID == "" {
		return &ServiceError{Status: http.StatusBadRequest, Message: "Showtime ID is required"}
	}
	if err := DeleteShowtime(ctx, s.DB, showtimeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &ServiceError{Status: http.StatusNotFound, Message: "Showtime not found", Err: err}
		}
		return &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to delete showtime", Err: err}
	}
	return nil
}
