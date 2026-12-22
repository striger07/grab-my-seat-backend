package venue

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type VenueHandler struct {
	Service *VenueService
}

func NewVenueHandler(db *pgxpool.Pool, rdb *redis.Client) *VenueHandler {
	return &VenueHandler{
		Service: NewVenueService(db, rdb),
	}
}
func writeServiceError(c *gin.Context, err error, fallbackMessage string) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		c.JSON(svcErr.Status, gin.H{"error": svcErr.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": fallbackMessage})
}

func (vc *VenueHandler) GetCities(c *gin.Context) {
	cities, err := vc.Service.GetCities(c.Request.Context())
	if err != nil {
		writeServiceError(c, err, "Failed to fetch cities")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"cities": cities,
	})
}

func (vc *VenueHandler) CreateCity(c *gin.Context) {
	var req CreateCityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	city, err := vc.Service.CreateCity(c.Request.Context(), req)
	if err != nil {
		writeServiceError(c, err, "Failed to create city")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"city": city,
	})
}

func (vc *VenueHandler) UpdateCityPopular(c *gin.Context) {
	var req struct {
		IsPopular bool `json:"is_popular"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	city, err := vc.Service.UpdateCityPopular(c.Request.Context(), c.Param("id"), req.IsPopular)
	if err != nil {
		writeServiceError(c, err, "Failed to update city")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"city": city,
	})
}

func (vc *VenueHandler) GetTheaters(c *gin.Context) {
	res, err := vc.Service.GetTheaters(
		c.Request.Context(),
		c.Query("city_id"),
		c.Query("state"),
		c.Query("city_search"),
		c.Query("search"),
		c.Query("sort"),
		c.Query("limit"),
		c.Query("page"),
	)
	if err != nil {
		writeServiceError(c, err, "Failed to fetch theaters")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"theaters": res.Theaters,
		"total":    res.Total,
		"page":     res.Page,
		"limit":    res.Limit,
	})
}

func (vc *VenueHandler) CreateTheater(c *gin.Context) {
	var req TheaterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	theater, err := vc.Service.CreateTheater(c.Request.Context(), req)
	if err != nil {
		writeServiceError(c, err, "Failed to create theater")
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"theater": theater,
	})
}

func (vc *VenueHandler) UpdateTheater(c *gin.Context) {
	var req TheaterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	theater, err := vc.Service.UpdateTheater(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		writeServiceError(c, err, "Failed to update theater")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"theater": theater,
	})
}

func (vc *VenueHandler) DeleteTheater(c *gin.Context) {
	if err := vc.Service.DeleteTheater(c.Request.Context(), c.Param("id")); err != nil {
		writeServiceError(c, err, "Failed to delete theater")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Theater deleted successfully",
	})
}

func (vc *VenueHandler) GetScreens(c *gin.Context) {
	screens, err := vc.Service.GetScreens(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err, "Failed to fetch screens")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"screens": screens,
	})
}

func (vc *VenueHandler) CreateScreen(c *gin.Context) {
	var req CreateScreenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	screen, err := vc.Service.CreateScreen(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		writeServiceError(c, err, "Failed to create screen")
		return
	}

	c.JSON(http.StatusCreated, gin.H{"screen": screen})
}
