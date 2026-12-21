package movie

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type MovieHandler struct {
	Service *MovieService
}

func NewMovieHandler(db *pgxpool.Pool) *MovieHandler {
	return &MovieHandler{Service: NewMovieService(db)}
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

func writeServiceError(c *gin.Context, err error, fallbackMessage string) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		c.JSON(svcErr.Status, gin.H{"error": svcErr.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": fallbackMessage})
}

func (mc *MovieHandler) GetMovies(c *gin.Context) {
	res, err := mc.Service.GetMovies(
		c.Request.Context(),
		c.Query("section"),
		c.Query("language"),
		c.Query("genre"),
		c.Query("search"),
		c.Query("sort"),
		c.Query("limit"),
		c.Query("page"),
	)
	if err != nil {
		writeServiceError(c, err, "Failed to fetch movies")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"movies": res.Movies,
		"total":  res.Total,
		"page":   res.Page,
		"limit":  res.Limit,
	})
}

func (mc *MovieHandler) GetMoviesbyID(c *gin.Context) {
	movie, err := mc.Service.GetMoviesbyID(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err, "Failed to fetch movie")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"movie": movie,
	})
}

func (mc *MovieHandler) CreateMovie(c *gin.Context) {
	var req movieRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	movie, err := mc.Service.CreateMovie(c.Request.Context(), req)
	if err != nil {
		writeServiceError(c, err, "Failed to create movie")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"movie": movie,
	})
}

func (mc *MovieHandler) UpdateMovie(c *gin.Context) {
	id := c.Param("id")

	var req movieRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	updated, err := mc.Service.UpdateMovie(c.Request.Context(), id, req)
	if err != nil {
		writeServiceError(c, err, "Failed to update the movie")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"movie": updated,
	})
}

func (mc *MovieHandler) DeleteMovie(c *gin.Context) {
	if err := mc.Service.DeleteMovie(c.Request.Context(), c.Param("id")); err != nil {
		writeServiceError(c, err, "Failed to delete the movie")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Movie deleted successfully",
	})
}

func (mc *MovieHandler) GetMovieReviews(c *gin.Context) {
	reviews, err := mc.Service.GetMovieReviews(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err, "Failed to fetch reviews")
		return
	}
	c.JSON(http.StatusOK, gin.H{"reviews": reviews})
}

func (mc *MovieHandler) SubmitMovieReview(c *gin.Context) {
	val, exists := c.Get("userID")
	userID, ok := val.(string)
	if !exists || !ok || strings.TrimSpace(userID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var req struct {
		Rating     int    `json:"rating" binding:"required,min=1,max=5"`
		ReviewText string `json:"review_text"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Please select between 1 and 5 stars"})
		return
	}

	avgUserRating, err := mc.Service.SubmitMovieReview(c.Request.Context(), userID, c.Param("id"), req.Rating, req.ReviewText)
	if err != nil {
		writeServiceError(c, err, "Failed to submit review")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"user_ratings": avgUserRating,
		"message":      "Review submitted successfully",
	})
}

func (mc *MovieHandler) SetFeaturedMovie(c *gin.Context) {
	if err := mc.Service.SetFeaturedMovie(c.Request.Context(), c.Param("id")); err != nil {
		writeServiceError(c, err, "Failed to set featured movie")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Front page movie updated"})
}
