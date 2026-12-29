package venue

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"movie-booking-backend/internal/jobs"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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

func (vc *VenueHandler) BulkUploadTheaters(c *gin.Context) {
	adminEmail := strings.TrimSpace(c.PostForm("email"))
	if adminEmail == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "admin email is required"})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CSV file is required"})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to open CSV file"})
		return
	}
	defer file.Close()

	if err := os.MkdirAll("./uploads", 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to prepare upload directory"})
		return
	}
	filePath := filepath.Join("./uploads", uuid.NewString()+".csv")

	dst, err := os.Create(filePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create temp file"})
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		dst.Close()
		os.Remove(filePath)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save uploaded file"})
		return
	}
	dst.Close()

	jobID, err := vc.Service.CreateBulkTheaterJob(c.Request.Context(), adminEmail, filePath)
	if err != nil {
		os.Remove(filePath)
		writeServiceError(c, err, "Failed to create bulk upload job")
		return
	}

	if err := jobs.Enqueue(c.Request.Context(), vc.Service.RDB, jobs.QueueBulkTheaters, jobID); err != nil {
		os.Remove(filePath)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to enqueue bulk job"})
		return
	}

	c.JSON(http.StatusAccepted, gin.H{
		"job_id":  jobID,
		"status":  "PENDING",
		"message": "Bulk theater import queued. You will receive an email once processing completes.",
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
