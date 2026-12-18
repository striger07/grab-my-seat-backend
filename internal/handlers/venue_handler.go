package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"movie-booking-backend/internal/models"
	"movie-booking-backend/internal/repository"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type VenueHandler struct {
	DB *pgxpool.Pool
}

func NewVenueHandler(db *pgxpool.Pool) *VenueHandler {
	return &VenueHandler{DB: db}
}

func (vc *VenueHandler) GetCities(c *gin.Context) {
	cities, err := repository.GetCities(c.Request.Context(), vc.DB)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch cities",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"cities": cities,
	})
}

func (vc *VenueHandler) CreateCity(c *gin.Context) {
	var req struct {
		Name      string  `json:"name" binding:"required"`
		State     string  `json:"state" binding:"required"`
		IconURL   *string `json:"icon_url"`
		IsPopular bool    `json:"is_popular"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	city := models.City{
		Name:      strings.TrimSpace(req.Name),
		State:     strings.TrimSpace(req.State),
		IconURL:   req.IconURL,
		IsPopular: req.IsPopular,
	}

	if err := repository.CreateCity(c.Request.Context(), vc.DB, &city); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { //23505 is the code for duplicates in ps
			c.JSON(http.StatusConflict, gin.H{
				"error": "City already exists",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to create city",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"city": city,
	})
}

func (vc *VenueHandler) UpdateCityPopular(c *gin.Context) {
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id < 1 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid city id",
		})
		return
	}

	var req struct {
		IsPopular bool `json:"is_popular"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	city, err := repository.UpdateCityPopular(c.Request.Context(), vc.DB, id, req.IsPopular)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "City not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to update city",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"city": city,
	})
}

func (vc *VenueHandler) GetTheaters(c *gin.Context) {
	cityID := 0
	if cityIDStr := strings.TrimSpace(c.Query("city_id")); cityIDStr != "" && !strings.EqualFold(cityIDStr, "ALL") {
		parsed, err := strconv.Atoi(cityIDStr)
		if err != nil || parsed < 1 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid city_id query parameter",
			})
			return
		}
		cityID = parsed
	}

	state := strings.TrimSpace(c.Query("state"))
	if strings.EqualFold(state, "ALL") {
		state = ""
	}
	citySearch := strings.TrimSpace(c.Query("city_search"))
	theaterSearch := strings.TrimSpace(c.Query("search"))
	sortBy := strings.TrimSpace(c.Query("sort"))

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

	theaters, total, err := repository.GetTheatersbyCity(c.Request.Context(), vc.DB, cityID, state, citySearch, theaterSearch, sortBy, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch theaters",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"theaters": theaters,
		"total":    total,
		"page":     page,
		"limit":    limit,
	})
}

func (vc *VenueHandler) CreateTheater(c *gin.Context) {
	var req struct {
		CityID  int     `json:"city_id" binding:"required,min=1"`
		Name    string  `json:"name" binding:"required"`
		Address string  `json:"address" binding:"required"`
		LogoURL *string `json:"logo_url"`
		Status  string  `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	theater := models.Theater{
		CityID:  req.CityID,
		Name:    strings.TrimSpace(req.Name),
		Address: strings.TrimSpace(req.Address),
		LogoURL: req.LogoURL,
		Status:  strings.TrimSpace(req.Status),
	}

	if err := repository.CreateTheater(c.Request.Context(), vc.DB, &theater); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{
				"error": "This theatre already exists",
			})
			return
		}
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid city_id: city does not exist",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to create theater",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"theater": theater,
	})
}

func (vc *VenueHandler) UpdateTheater(c *gin.Context) {
	id := c.Param("id")

	var req struct {
		CityID  int     `json:"city_id" binding:"required,min=1"`
		Name    string  `json:"name" binding:"required"`
		Address string  `json:"address" binding:"required"`
		LogoURL *string `json:"logo_url"`
		Status  string  `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	theater := models.Theater{
		ID:      id,
		CityID:  req.CityID,
		Name:    strings.TrimSpace(req.Name),
		Address: strings.TrimSpace(req.Address),
		LogoURL: req.LogoURL,
		Status:  strings.TrimSpace(req.Status),
	}

	if err := repository.UpdateTheater(c.Request.Context(), vc.DB, &theater); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Theater not found",
			})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{
				"error": "This theatre already exists",
			})
			return
		}
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid city_id: city does not exist",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to update theater",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"theater": theater,
	})
}

func (vc *VenueHandler) DeleteTheater(c *gin.Context) {
	id := c.Param("id")

	if err := repository.DeleteTheater(c.Request.Context(), vc.DB, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Theater not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to delete theater",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Theater deleted successfully",
	})
}

func (vc *VenueHandler) GetScreens(c *gin.Context) {
	theatreID := c.Param("id")
	screens, err := repository.GetScreensbyTheater(c.Request.Context(), vc.DB, theatreID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch screens",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"screens": screens,
	})
}

func (vc *VenueHandler) CreateScreen(c *gin.Context) {
	theaterID := c.Param("id")

	var req struct {
		Name        string                  `json:"name" binding:"required"`
		RowsCount   int                     `json:"rows_count"`
		SeatsPerRow int                     `json:"seats_per_row"`
		Tiers       []models.SeatTierConfig `json:"tiers"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	screen := models.Screen{
		TheaterID: theaterID,
		Name:      strings.TrimSpace(req.Name),
	}

	if err := repository.CreateScreenWithSeats(c.Request.Context(), vc.DB, &screen, req.RowsCount, req.SeatsPerRow, req.Tiers); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid theater_id: theater does not exist"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"screen": screen})
}
