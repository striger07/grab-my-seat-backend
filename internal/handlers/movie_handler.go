package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"movie-booking-backend/internal/models"
	"movie-booking-backend/internal/repository"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type MovieController struct {
	DB *pgxpool.Pool
}

func NewMovieController(db *pgxpool.Pool) *MovieController {
	return &MovieController{DB: db}
}

type movieRequest struct {
	Title        string   `json:"title" binding:"required"`
	Description  *string  `json:"description"`
	Certificates *string  `json:"certificate"`
	PosterURL    string   `json:"poster_url" binding:"required"`
	Rating       float64  `json:"rating"`
	DurationMins int      `json:"duration_mins" binding:"required,min=1"`
	Genres       []string `json:"genres"`
	Languages    []string `json:"languages" binding:"required,min=1"`
	Formats      []string `json:"formats" binding:"required,min=1"`
	SectionTag   string   `json:"section_tag" binding:"required"`
	ReleaseDate  string   `json:"release_date" binding:"required"`
}

func parseReleaseDate(datestr string) (time.Time, error) {
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(datestr)); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(datestr))
}

func (mc *MovieController) GetMovies(c *gin.Context) {
	section := strings.TrimSpace(c.Query("section"))
	language := strings.TrimSpace(c.Query("language"))
	genre := strings.TrimSpace(c.Query("genre"))
	search := strings.TrimSpace(c.Query("search"))
	sortBy := strings.TrimSpace(c.Query("sort"))

	//Defaults to limit = 0 (no limit, used by Home page carousels) and page = 1.
	//Only accepts positive integers (parsedLimit > 0, parsedPage > 0)
	// to prevent negative LIMIT/OFFSET SQL errors.
	//Computes offset = (page - 1) * limit when pagination is active.
	limit := 0
	offset := 0
	page := 1

	if limitStr := strings.TrimSpace(c.Query("limit")); limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err == nil && parsedLimit > 0 {
			limit = parsedLimit
		}
	}
	if pageStr := strings.TrimSpace(c.Query("page")); pageStr != "" {
		if parsedPage, err := strconv.Atoi(pageStr); err == nil && parsedPage > 0 {
			page = parsedPage
		}
	}
	if limit > 0 {
		offset = (page - 1) * limit
	}

	movies, total, err := repository.GetMovies(c.Request.Context(), mc.DB, section, language, genre, search, sortBy, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch movies",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"movies": movies,
		"total":  total,
		"page":   page,
		"limit":  limit,
	})
}

func (mc *MovieController) GetMoviesbyID(c *gin.Context) {
	id := c.Param("id")

	movie, err := repository.GetMoviesbyID(c.Request.Context(), mc.DB, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Movie not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch movie",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"movie": movie,
	})
}

func (mc *MovieController) CreateMovie(c *gin.Context) {
	var req movieRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	releaseDate, err := parseReleaseDate(req.ReleaseDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid release_date format. Use YYYY-MM-DD",
		})
		return
	}

	movie := models.Movie{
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

	if err := repository.CreateMovie(c.Request.Context(), mc.DB, &movie); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to create movie",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"movie": movie,
	})
}

func (mc *MovieController) UpdateMovie(c *gin.Context) {
	id := c.Param("id")

	var req movieRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	releaseDate, err := parseReleaseDate(req.ReleaseDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid release_date format. Use YYYY-MM-DD",
		})
		return
	}

	movie := models.Movie{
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

	updated, err := repository.UpdateMovie(c.Request.Context(), mc.DB, &movie)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Movie not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to update the movie",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"movie": updated,
	})
}

func (mc *MovieController) DeleteMovie(c *gin.Context) {
	id := c.Param("id")

	if err := repository.DeleteMovie(c.Request.Context(), mc.DB, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Movie not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to delete the movie",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Movie deleted successfully",
	})
}

func (mc *MovieController) GetMovieReviews(c *gin.Context) {
	movieID := strings.TrimSpace(c.Param("id"))
	reviews, err := repository.GetMovieReviews(c.Request.Context(), mc.DB, movieID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch reviews"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"reviews": reviews})
}

func (mc *MovieController) SubmitMovieReview(c *gin.Context) {
	val, exists := c.Get("userID")
	userID, ok := val.(string)
	if !exists || !ok || strings.TrimSpace(userID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	movieID := strings.TrimSpace(c.Param("id"))
	var req struct {
		Rating     int    `json:"rating" binding:"required,min=1,max=5"`
		ReviewText string `json:"review_text"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Please select between 1 and 5 stars"})
		return
	}

	cleanReview := strings.TrimSpace(req.ReviewText)
	avgUserRating, err := repository.UpsertMovieReview(c.Request.Context(), mc.DB, userID, movieID, req.Rating, cleanReview)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Movie not found"})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "22P02" || pgErr.Code == "23503") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid movie ID"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to submit review"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"user_ratings": avgUserRating,
		"message":      "Review submitted successfully",
	})
}
func (mc *MovieController) SetFeaturedMovie(c *gin.Context) {
	id := c.Param("id")
	if err := repository.SetFeaturedMovie(c.Request.Context(), mc.DB, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Movie not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to set featured movie"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Front page movie updated"})
}
