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
	//reads the email and validates it
	adminEmail := strings.TrimSpace(c.PostForm("email"))
	if adminEmail == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "admin email is required"})
		return
	}
	//Gets the metadata/handle for the uploaded file under the form key "file"
	//if file is not sent we send error
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CSV file is required"})
		return
	}

	//Opens the uploaded file as a readable stream
	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to open CSV file"})
		return
	}
	//ensures it's closed when the handler exits
	defer file.Close()

	//os.MkdirAll creates the ./uploads folder if it doesn't exist yet
	//0o755 is an octal (base-8) Unix file permission.
	//In Go, the 0o prefix just tells the compiler "this number is octal"
	//read = 4, write = 2, execute = 1
	// 7(4 + 2 + 1): Owner (your Go server process)
	//can read, write, and enter/search the ./uploads directory
	// 5 (4 + 0 + 1): Group can read and enter the directory, but not write/delete.
	// 5 (4 + 0 + 1): Others can read and enter the directory, but not write/delete.
	//It's the standard default permission for creating a normal folder in Go with os.MkdirAll
	if err := os.MkdirAll("./uploads", 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to prepare upload directory"})
		return
	}
	//filepath.Join safely builds ./uploads/<random-uuid>.csv
	//Using a UUID prevents filename collisions
	//when two admins upload theaters.csv at the same time
	filePath := filepath.Join("./uploads", uuid.NewString()+".csv")

	//Creates an empty file on disk at filePath and opens it for writing
	dst, err := os.Create(filePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create temp file"})
		return
	}

	//io.Copy(dst, file) streams bytes
	//from the upload directly to
	//disk using a small fixed buffer (~32 KB)
	//instead of loading the entire CSV into RAM
	//If copying fails, it closes dst first,
	//deletes the partial file (os.Remove), and returns 500
	if _, err := io.Copy(dst, file); err != nil {
		dst.Close()
		os.Remove(filePath)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save uploaded file"})
		return
	}
	//dst.Close() is called immediately (not defer)
	//so the file is flushed and unlocked on
	//disk before the background worker tries to open it
	dst.Close()

	//Inserts a PENDING row into bulk_jobs storing only adminEmail and filePath
	//If the DB insert fails,
	//it deletes the CSV from disk so you don't leave
	//orphan files behind, then returns the error
	jobID, err := vc.Service.CreateBulkTheaterJob(c.Request.Context(), adminEmail, filePath)
	if err != nil {
		os.Remove(filePath)
		writeServiceError(c, err, "Failed to create bulk upload job")
		return
	}
	//Pushes jobID onto the Redis list
	//queue:bulk_theaters. If Redis fails,
	//it cleans up the file on disk and returns 500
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
