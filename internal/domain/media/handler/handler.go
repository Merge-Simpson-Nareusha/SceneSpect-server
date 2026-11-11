package handler

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

type Handler struct{ store *media.Store }

const videoTransferTimeout = 10 * time.Minute

func NewHandler(store *media.Store) *Handler { return &Handler{store: store} }

func (h *Handler) Register(router *gin.Engine, api *gin.RouterGroup, auth gin.HandlerFunc) {
	api.POST("/media/images", auth, h.Upload)
	api.POST("/media/videos", auth, h.UploadVideo)
	router.GET("/media/:filename", h.Serve)
}

func (h *Handler) Upload(c *gin.Context) {
	const multipartOverhead = 512 << 10
	maxBody := h.store.MaxBytes() + multipartOverhead
	if c.Request.ContentLength > maxBody {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	defer file.Close()
	imageBytes, err := io.ReadAll(io.LimitReader(file, h.store.MaxBytes()+1))
	if err != nil || int64(len(imageBytes)) > h.store.MaxBytes() {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	imageURL, err := h.store.Save(imageBytes)
	if err != nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"url": imageURL})
}

func (h *Handler) UploadVideo(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	if !setVideoTransferDeadlines(c, true) {
		return
	}
	const multipartOverhead = 512 << 10
	maxBody := h.store.MaxVideoBytes() + multipartOverhead
	if c.Request.ContentLength > maxBody {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	multipartReader, err := c.Request.MultipartReader()
	if err != nil {
		respondVideoRequestError(c, err)
		return
	}
	part, err := multipartReader.NextPart()
	if err != nil {
		respondVideoRequestError(c, err)
		return
	}
	if part.FormName() != "file" || part.FileName() == "" {
		_ = part.Close()
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	videoURL, size, err := h.store.SaveVideo(part)
	closeErr := part.Close()
	if err != nil {
		respondVideoStoreError(c, err)
		return
	}
	if closeErr != nil {
		_ = h.store.RemoveURL(videoURL)
		respondVideoRequestError(c, closeErr)
		return
	}
	if extraPart, err := multipartReader.NextPart(); err == nil {
		_ = extraPart.Close()
		_ = h.store.RemoveURL(videoURL)
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	} else if !errors.Is(err, io.EOF) {
		_ = h.store.RemoveURL(videoURL)
		respondVideoRequestError(c, err)
		return
	}
	uploadURL, err := h.store.SignUploadURL(videoURL, user.ID)
	if err != nil {
		_ = h.store.RemoveURL(videoURL)
		response.RespondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"url":         uploadURL,
		"fileName":    filepath.Base(part.FileName()),
		"sizeBytes":   size,
		"contentType": "video/mp4",
	})
}

func (h *Handler) Serve(c *gin.Context) {
	filename := c.Param("filename")
	isVideo := strings.HasSuffix(filename, ".mp4")
	if isVideo && !h.store.VerifyVideoURL(filename, c.Request.URL.Query()) {
		response.Forbidden(c)
		return
	}
	path, err := h.store.Path(filename)
	if err != nil {
		http.NotFound(c.Writer, c.Request)
		return
	}
	if _, err = os.Stat(path); err != nil {
		http.NotFound(c.Writer, c.Request)
		return
	}
	if isVideo {
		if !setVideoTransferDeadlines(c, false) {
			return
		}
		c.Header("Content-Type", "video/mp4")
		c.Header("Accept-Ranges", "bytes")
	} else if strings.HasSuffix(filename, ".png") {
		c.Header("Content-Type", "image/png")
	} else {
		c.Header("Content-Type", "image/jpeg")
	}
	if isVideo {
		c.Header("Cache-Control", "private, no-store")
	} else {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	}
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeFile(c.Writer, c.Request, path)
}

func setVideoTransferDeadlines(c *gin.Context, read bool) bool {
	controller := http.NewResponseController(c.Writer)
	deadline := time.Now().Add(videoTransferTimeout)
	if read {
		if err := controller.SetReadDeadline(deadline); err != nil {
			response.RespondError(c, http.StatusInternalServerError, err)
			return false
		}
		deadline = deadline.Add(videoTransferTimeout)
	}
	if err := controller.SetWriteDeadline(deadline); err != nil {
		response.RespondError(c, http.StatusInternalServerError, err)
		return false
	}
	return true
}

func respondVideoRequestError(c *gin.Context, err error) {
	var maxBytesError *http.MaxBytesError
	if errors.As(err, &maxBytesError) {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
}

func respondVideoStoreError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, media.ErrVideoTooLarge):
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
	case errors.Is(err, media.ErrInvalidVideo):
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
	default:
		response.RespondError(c, http.StatusInternalServerError, err)
	}
}
