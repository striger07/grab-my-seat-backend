package venue

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type VenueService struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

func NewVenueService(db *pgxpool.Pool, rdb *redis.Client) *VenueService {
	return &VenueService{DB: db, RDB: rdb}
}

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

type TheaterListResult struct {
	Theaters []Theater
	Total    int
	Page     int
	Limit    int
}

type CreateCityRequest struct {
	Name      string  `json:"name" binding:"required"`
	State     string  `json:"state" binding:"required"`
	IconURL   *string `json:"icon_url"`
	IsPopular bool    `json:"is_popular"`
}

type TheaterRequest struct {
	CityID  int     `json:"city_id" binding:"required,min=1"`
	Name    string  `json:"name" binding:"required"`
	Address string  `json:"address" binding:"required"`
	LogoURL *string `json:"logo_url"`
	Status  string  `json:"status"`
}

type CreateScreenRequest struct {
	Name        string           `json:"name" binding:"required"`
	RowsCount   int              `json:"rows_count"`
	SeatsPerRow int              `json:"seats_per_row"`
	Tiers       []SeatTierConfig `json:"tiers"`
}

func (s *VenueService) GetCities(ctx context.Context) ([]City, error) {
	cities, err := GetCities(ctx, s.DB)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch cities", Err: err}
	}
	return cities, nil
}

func (s *VenueService) CreateCity(ctx context.Context, req CreateCityRequest) (*City, error) {
	city := City{
		Name:      strings.TrimSpace(req.Name),
		State:     strings.TrimSpace(req.State),
		IconURL:   req.IconURL,
		IsPopular: req.IsPopular,
	}

	if err := CreateCity(ctx, s.DB, &city); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { //23505 is the code for duplicates in ps
			return nil, &ServiceError{Status: http.StatusConflict, Message: "City already exists", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to create city", Err: err}
	}

	return &city, nil
}

func (s *VenueService) UpdateCityPopular(ctx context.Context, rawID string, isPopular bool) (City, error) {
	id, err := strconv.Atoi(strings.TrimSpace(rawID))
	if err != nil || id < 1 {
		return City{}, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid city id", Err: err}
	}

	city, err := UpdateCityPopular(ctx, s.DB, id, isPopular)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return City{}, &ServiceError{Status: http.StatusNotFound, Message: "City not found", Err: err}
		}
		return City{}, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to update city", Err: err}
	}

	return city, nil
}

func (s *VenueService) GetTheaters(ctx context.Context, rawCityID, rawState, rawCitySearch, rawTheaterSearch, rawSort, rawLimit, rawPage string) (*TheaterListResult, error) {
	cityID := 0
	if cityIDStr := strings.TrimSpace(rawCityID); cityIDStr != "" && !strings.EqualFold(cityIDStr, "ALL") {
		parsed, err := strconv.Atoi(cityIDStr)
		if err != nil || parsed < 1 {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid city_id query parameter", Err: err}
		}
		cityID = parsed
	}

	state := strings.TrimSpace(rawState)
	if strings.EqualFold(state, "ALL") {
		state = ""
	}
	citySearch := strings.TrimSpace(rawCitySearch)
	theaterSearch := strings.TrimSpace(rawTheaterSearch)
	sortBy := strings.TrimSpace(rawSort)

	limit := 0
	offset := 0
	page := 1

	if limitStr := strings.TrimSpace(rawLimit); limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err == nil && parsedLimit > 0 {
			limit = parsedLimit
		}
	}
	if pageStr := strings.TrimSpace(rawPage); pageStr != "" {
		if parsedPage, err := strconv.Atoi(pageStr); err == nil && parsedPage > 0 {
			page = parsedPage
		}
	}
	if limit > 0 {
		offset = (page - 1) * limit
	}

	theaters, total, err := GetTheatersbyCity(ctx, s.DB, cityID, state, citySearch, theaterSearch, sortBy, limit, offset)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch theaters", Err: err}
	}

	return &TheaterListResult{
		Theaters: theaters,
		Total:    total,
		Page:     page,
		Limit:    limit,
	}, nil
}

func (s *VenueService) CreateTheater(ctx context.Context, req TheaterRequest) (*Theater, error) {
	theater := Theater{
		CityID:  req.CityID,
		Name:    strings.TrimSpace(req.Name),
		Address: strings.TrimSpace(req.Address),
		LogoURL: req.LogoURL,
		Status:  strings.TrimSpace(req.Status),
	}

	if err := CreateTheater(ctx, s.DB, &theater); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, &ServiceError{Status: http.StatusConflict, Message: "This theatre already exists", Err: err}
		}
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid city_id: city does not exist", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to create theater", Err: err}
	}

	return &theater, nil
}

func (s *VenueService) UpdateTheater(ctx context.Context, id string, req TheaterRequest) (*Theater, error) {
	theater := Theater{
		ID:      id,
		CityID:  req.CityID,
		Name:    strings.TrimSpace(req.Name),
		Address: strings.TrimSpace(req.Address),
		LogoURL: req.LogoURL,
		Status:  strings.TrimSpace(req.Status),
	}

	if err := UpdateTheater(ctx, s.DB, &theater); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ServiceError{Status: http.StatusNotFound, Message: "Theater not found", Err: err}
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, &ServiceError{Status: http.StatusConflict, Message: "This theatre already exists", Err: err}
		}
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid city_id: city does not exist", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to update theater", Err: err}
	}

	return &theater, nil
}

func (s *VenueService) DeleteTheater(ctx context.Context, id string) error {
	if err := DeleteTheater(ctx, s.DB, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &ServiceError{Status: http.StatusNotFound, Message: "Theater not found", Err: err}
		}
		return &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to delete theater", Err: err}
	}
	return nil
}

func (s *VenueService) GetScreens(ctx context.Context, theatreID string) ([]Screen, error) {
	screens, err := GetScreensbyTheater(ctx, s.DB, theatreID)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch screens", Err: err}
	}
	return screens, nil
}

func (s *VenueService) CreateScreen(ctx context.Context, theaterID string, req CreateScreenRequest) (*Screen, error) {
	screen := Screen{
		TheaterID: theaterID,
		Name:      strings.TrimSpace(req.Name),
	}

	if err := CreateScreenWithSeats(ctx, s.DB, &screen, req.RowsCount, req.SeatsPerRow, req.Tiers); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid theater_id: theater does not exist", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: err.Error(), Err: err}
	}

	return &screen, nil
}

func (s *VenueService) CreateBulkTheaterJob(ctx context.Context, adminEmail, filePath string) (string, error) {
	jobID, err := CreateBulkTheaterJob(ctx, s.DB, strings.TrimSpace(adminEmail), filePath)
	if err != nil {
		return "", &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to create bulk upload job", Err: err}
	}
	return jobID, nil
	// so thats how bulktheater is created
}
