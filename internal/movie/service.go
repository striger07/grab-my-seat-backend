package movie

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

type MovieService struct {
	DB *pgxpool.Pool
}

func NewMovieService(db *pgxpool.Pool) *MovieService {
	return &MovieService{DB: db}
}

type MovieListResult struct {
	Movies []Movie
	Total  int
	Page   int
	Limit  int
}

func parseReleaseDate(datestr string) (time.Time, error) {
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(datestr)); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(datestr))
}

func (s *MovieService) GetMovies(ctx context.Context, section, language,
	genre, search, sortBy, limitStr, pageStr string) (*MovieListResult, error) {
	section = strings.TrimSpace(section)
	language = strings.TrimSpace(language)
	genre = strings.TrimSpace(genre)
	search = strings.TrimSpace(search)
	sortBy = strings.TrimSpace(sortBy)

	//here we do pagination
	//limit = 0 means "return all matching movies"
	//Only parses limitStr and pageStr into integers
	//  if they are non-empty, valid numbers, and strictly positive
	//If someone passes ?limit=-5 or ?page=abc,
	//  it safely ignores them and sticks to the defaults
	//  instead of crashing PostgreSQL with a negative LIMIT/OFFSET error.
	limit := 0
	offset := 0
	page := 1

	if trimmed := strings.TrimSpace(limitStr); trimmed != "" {
		if parsedLimit, err := strconv.Atoi(trimmed); err == nil && parsedLimit > 0 {
			limit = parsedLimit
		}
	}
	if trimmed := strings.TrimSpace(pageStr); trimmed != "" {
		if parsedPage, err := strconv.Atoi(trimmed); err == nil && parsedPage > 0 {
			page = parsedPage
		}
	}
	if limit > 0 {
		offset = (page - 1) * limit
	}

	movies, total, err := GetMovies(ctx, s.DB, section, language, genre, search, sortBy, limit, offset)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch movies", Err: err}
	}

	return &MovieListResult{
		Movies: movies,
		Total:  total,
		Page:   page,
		Limit:  limit,
	}, nil
}

func (s *MovieService) GetMoviesbyID(ctx context.Context, id string) (*Movie, error) {
	movie, err := GetMoviesbyID(ctx, s.DB, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ServiceError{Status: http.StatusNotFound, Message: "Movie not found", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch movie", Err: err}
	}
	return movie, nil
}

func (s *MovieService) CreateMovie(ctx context.Context, req movieRequest) (*Movie, error) {
	releaseDate, err := parseReleaseDate(req.ReleaseDate)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid release_date format. Use YYYY-MM-DD", Err: err}
	}

	movie := Movie{
		Title:        strings.TrimSpace(req.Title),
		Description:  req.Description,
		Certificates: req.Certificates,
		PosterURL:    strings.TrimSpace(req.PosterURL),
		Rating:       req.Rating,
		DurationMins: req.DurationMins,
		Genres:       req.Genres,
		Languages:    req.Languages,
		Formats:      req.Formats,
		SectionTag:   strings.TrimSpace(req.SectionTag),
		ReleaseDate:  releaseDate,
	}

	if err := CreateMovie(ctx, s.DB, &movie); err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to create movie", Err: err}
	}

	return &movie, nil
}

func (s *MovieService) UpdateMovie(ctx context.Context, id string, req movieRequest) (*Movie, error) {
	releaseDate, err := parseReleaseDate(req.ReleaseDate)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid release_date format. Use YYYY-MM-DD", Err: err}
	}

	movie := Movie{
		ID:           id,
		Title:        strings.TrimSpace(req.Title),
		Description:  req.Description,
		Certificates: req.Certificates,
		PosterURL:    strings.TrimSpace(req.PosterURL),
		Rating:       req.Rating,
		DurationMins: req.DurationMins,
		Genres:       req.Genres,
		Languages:    req.Languages,
		Formats:      req.Formats,
		SectionTag:   strings.TrimSpace(req.SectionTag),
		ReleaseDate:  releaseDate,
	}

	updated, err := UpdateMovie(ctx, s.DB, &movie)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ServiceError{Status: http.StatusNotFound, Message: "Movie not found", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to update the movie", Err: err}
	}

	return updated, nil
}

func (s *MovieService) DeleteMovie(ctx context.Context, id string) error {
	if err := DeleteMovie(ctx, s.DB, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &ServiceError{Status: http.StatusNotFound, Message: "Movie not found", Err: err}
		}
		return &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to delete the movie", Err: err}
	}
	return nil
}

func (s *MovieService) GetMovieReviews(ctx context.Context, rawMovieID string) ([]MovieReview, error) {
	movieID := strings.TrimSpace(rawMovieID)
	reviews, err := GetMovieReviews(ctx, s.DB, movieID)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch reviews", Err: err}
	}
	return reviews, nil
}

func (s *MovieService) SubmitMovieReview(ctx context.Context, userID,
	rawMovieID string, rating int, rawReviewText string) (float64, error) {
	movieID := strings.TrimSpace(rawMovieID)
	cleanReview := strings.TrimSpace(rawReviewText)
	avgUserRating, err := UpsertMovieReview(ctx, s.DB, userID, movieID, rating, cleanReview)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, &ServiceError{Status: http.StatusNotFound, Message: "Movie not found", Err: err}
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "22P02" || pgErr.Code == "23503") {
			return 0, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid movie ID", Err: err}
		}
		return 0, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to submit review", Err: err}
	}
	return avgUserRating, nil
}

func (s *MovieService) SetFeaturedMovie(ctx context.Context, id string) error {
	if err := SetFeaturedMovie(ctx, s.DB, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &ServiceError{Status: http.StatusNotFound, Message: "Movie not found", Err: err}
		}
		return &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to set featured movie", Err: err}
	}
	return nil
}
