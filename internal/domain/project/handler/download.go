package handler

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

const versionDownloadTimeout = 10 * time.Minute

func (h *ProjectHandler) DownloadVersion(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	projectID, versionID := c.Param("projectId"), c.Param("versionId")
	if len(projectID) != 36 || len(versionID) != 36 || uuid.Validate(projectID) != nil || uuid.Validate(versionID) != nil {
		respondError(c, model.ErrNotFound)
		return
	}
	version, err := h.service.Version(c.Request.Context(), user.ID, projectID, versionID)
	if err != nil {
		respondError(c, err)
		return
	}
	file, err := h.videos.OpenVideo(version.VideoURL)
	if errors.Is(err, fs.ErrNotExist) {
		respondError(c, model.ErrNotFound)
		return
	}
	if err != nil {
		respondError(c, err)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		respondError(c, err)
		return
	}
	if !info.Mode().IsRegular() {
		respondError(c, model.ErrNotFound)
		return
	}
	if err := http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(versionDownloadTimeout)); err != nil {
		respondError(c, err)
		return
	}

	filename := safeDownloadFilename(version.FileName)
	c.Header("Content-Type", "video/mp4")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Access-Control-Expose-Headers", "Content-Disposition, Accept-Ranges, Content-Range")
	http.ServeContent(c.Writer, c.Request, filename, info.ModTime(), file)
}

func safeDownloadFilename(value string) string {
	value = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, value))
	if value == "" || value == "." || value == ".." {
		return "video.mp4"
	}
	return value
}
