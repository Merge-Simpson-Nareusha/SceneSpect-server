package handler

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/tcpconn"
)

// chunkIdleTimeout 동안 조각 데이터가 전혀 오지 않으면 요청을 끊습니다. 연결이 멈춰도 서버가 읽기 버퍼를
// 오래 붙잡지 않게 하고, 클라이언트는 그 조각만 새 연결로 다시 보냅니다.
const chunkIdleTimeout = time.Minute

var (
	errVideoUploadIncomplete = errors.New("아직 받지 못한 영상 조각이 있습니다")
	errVideoChunkSuperseded  = errors.New("같은 영상 조각을 다시 보내는 요청이 있어 이 요청은 중단되었습니다")
)

type startVideoUploadRequest struct {
	FileName  string `json:"fileName" binding:"required"`
	SizeBytes int64  `json:"sizeBytes" binding:"required,gt=0"`
}

type videoUploadStatusResponse struct {
	UploadID       string    `json:"uploadId"`
	FileName       string    `json:"fileName"`
	SizeBytes      int64     `json:"sizeBytes"`
	ChunkSizeBytes int64     `json:"chunkSizeBytes"`
	ChunkCount     int       `json:"chunkCount"`
	MissingChunks  []int     `json:"missingChunks"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

// StartVideoUpload는 분할 업로드를 시작합니다(media/videoupload.go). 응답의 chunkSizeBytes 단위로
// 영상을 나눠 PUT .../chunks/{index}로 보내고(순서·동시 전송 자유), 다 보내면 .../complete를 호출합니다.
func (h *Handler) StartVideoUpload(c *gin.Context) {
	var request startVideoUploadRequest
	if !response.BindJSON(c, &request) {
		return
	}
	status, err := h.uploads.Start(uploadOwner(c), request.FileName, request.SizeBytes)
	if err != nil {
		respondChunkedUploadError(c, err)
		return
	}
	c.JSON(http.StatusCreated, statusResponse(status))
}

func (h *Handler) VideoUploadStatus(c *gin.Context) {
	status, err := h.uploads.Status(uploadOwner(c), c.Param("uploadId"))
	if err != nil {
		respondChunkedUploadError(c, err)
		return
	}
	c.JSON(http.StatusOK, statusResponse(status))
}

// PutVideoChunk는 조각 하나를 본문 그대로(application/octet-stream) 받습니다. Content-Length는 조각
// 길이와 정확히 같아야 합니다. 같은 조각을 다시 보내면 덮어씁니다.
func (h *Handler) PutVideoChunk(c *gin.Context) {
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	if c.Request.ContentLength < 0 {
		response.RespondError(c, http.StatusLengthRequired, response.ErrInvalid)
		return
	}
	controller := http.NewResponseController(c.Writer)
	if err := controller.SetWriteDeadline(time.Now().Add(videoTransferTimeout)); err != nil {
		response.RespondError(c, http.StatusInternalServerError, err)
		return
	}
	// 서버 기본 ReadTimeout(15초) 대신, 데이터가 오는 동안 계속 늘어나는 읽기 기한을 씁니다.
	var body io.Reader = &idleDeadlineReader{reader: c.Request.Body, controller: controller}
	if batched := newLowWaterReader(body, tcpconn.FromContext(c.Request.Context()), c.Request.ContentLength); batched != nil {
		defer batched.reset()
		body = batched
	}
	if err := h.uploads.WriteChunk(uploadOwner(c), c.Param("uploadId"), index, body, c.Request.ContentLength); err != nil {
		respondChunkedUploadError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) CompleteVideoUpload(c *gin.Context) {
	saved, err := h.uploads.Complete(uploadOwner(c), c.Param("uploadId"))
	if err != nil {
		respondChunkedUploadError(c, err)
		return
	}
	uploadURL, err := h.store.SignUploadURL(saved.URL, uploadOwner(c))
	if err != nil {
		_ = h.store.RemoveURL(saved.URL)
		response.RespondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"url":         uploadURL,
		"fileName":    saved.FileName,
		"sizeBytes":   saved.Size,
		"contentType": "video/mp4",
	})
}

func (h *Handler) AbortVideoUpload(c *gin.Context) {
	if err := h.uploads.Abort(uploadOwner(c), c.Param("uploadId")); err != nil {
		respondChunkedUploadError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// uploadOwner는 업로드를 시작한 사용자입니다. 다른 사용자는 그 업로드에 조각을 보내거나 완료할 수 없습니다.
// 라우트는 항상 인증 미들웨어 뒤에 있으며, 인증 없이 핸들러만 쓰는 테스트에서는 빈 문자열입니다.
func uploadOwner(c *gin.Context) string {
	user, _ := middleware.CurrentUser(c)
	return user.ID
}

func statusResponse(status media.VideoUploadStatus) videoUploadStatusResponse {
	return videoUploadStatusResponse{
		UploadID: status.ID, FileName: status.FileName, SizeBytes: status.Size,
		ChunkSizeBytes: status.ChunkSize, ChunkCount: status.ChunkCount,
		MissingChunks: status.MissingChunks, ExpiresAt: status.ExpiresAt,
	}
}

func respondChunkedUploadError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, media.ErrVideoUploadNotFound):
		response.RespondError(c, http.StatusNotFound, response.ErrNotFound)
	case errors.Is(err, media.ErrVideoUploadIncomplete):
		response.RespondError(c, http.StatusConflict, errVideoUploadIncomplete)
	case errors.Is(err, media.ErrVideoChunkSuperseded):
		response.RespondError(c, http.StatusConflict, errVideoChunkSuperseded)
	case errors.Is(err, media.ErrTooManyVideoUploads):
		response.RespondError(c, http.StatusTooManyRequests, response.ErrRateLimit)
	case errors.Is(err, media.ErrVideoStorageFull):
		// 디스크 여유가 모자라 시작하지 않았습니다. 업로드가 끝나 공간이 생기면 다시 시도할 수 있습니다.
		response.RespondError(c, http.StatusInsufficientStorage, err)
	case errors.Is(err, os.ErrDeadlineExceeded):
		response.RespondError(c, http.StatusRequestTimeout, response.ErrInvalid)
	case errors.Is(err, media.ErrInvalidVideoChunk):
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
	default:
		respondVideoUploadError(c, err)
	}
}

// idleDeadlineReader는 데이터가 올 때마다 읽기 기한을 chunkIdleTimeout 뒤로 미룹니다.
// 기한 변경은 1초에 한 번만 해 읽기마다 드는 비용을 없앱니다.
type idleDeadlineReader struct {
	reader     io.Reader
	controller *http.ResponseController
	extended   time.Time
}

func (r *idleDeadlineReader) Read(p []byte) (int, error) {
	if now := time.Now(); now.Sub(r.extended) >= time.Second {
		if err := r.controller.SetReadDeadline(now.Add(chunkIdleTimeout)); err != nil {
			return 0, err
		}
		r.extended = now
	}
	return r.reader.Read(p)
}
