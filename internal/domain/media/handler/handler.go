package handler

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/tcpconn"
)

type VideoUploadCheck func(ctx context.Context, userID, teamID, projectID string) (bool, error)

type Handler struct {
	store          *media.Store
	uploads        *media.VideoUploads
	canUploadVideo VideoUploadCheck
}

const (
	multipartOverheadBytes = 512 << 10
	videoTransferTimeout   = 10 * time.Minute
)

func NewHandler(store *media.Store, check VideoUploadCheck) *Handler {
	if check == nil {
		panic("영상 업로드 권한 검사기가 필요합니다")
	}
	uploads, err := media.NewVideoUploads(store, media.DefaultVideoChunkBytes)
	if err != nil {
		panic(err) // 조각 크기 상수가 4KB 배수가 아닐 때만 실패합니다.
	}
	return &Handler{store: store, uploads: uploads, canUploadVideo: check}
}

func (h *Handler) Register(router *gin.Engine, api *gin.RouterGroup, auth gin.HandlerFunc) {
	api.POST("/media/images", auth, h.Upload)
	api.POST("/media/videos", auth, h.UploadVideo)
	// 분할 업로드: 큰 영상을 조각으로 나눠 보내고, 멈추거나 끊긴 조각만 다시 보냅니다(videoupload.go).
	api.POST("/media/videos/uploads", auth, h.StartVideoUpload)
	api.GET("/media/videos/uploads/:uploadId", auth, h.VideoUploadStatus)
	api.PUT("/media/videos/uploads/:uploadId/chunks/:index", auth, h.PutVideoChunk)
	api.POST("/media/videos/uploads/:uploadId/complete", auth, h.CompleteVideoUpload)
	api.DELETE("/media/videos/uploads/:uploadId", auth, h.AbortVideoUpload)
	router.GET("/media/:filename", h.Serve)
}

func (h *Handler) Upload(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	maxFileBytes := h.store.MaxBytes()
	maxBodyBytes := maxFileBytes + multipartOverheadBytes
	if c.Request.ContentLength > maxBodyBytes {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	// FormFile은 multipart 전체를 메모리(최대 32MB)에 파싱한 뒤 다시 복사해야 하므로,
	// 스트리밍 리더로 "file" 파트만 한 번에 미리 할당한 버퍼에 읽습니다.
	multipartReader, err := c.Request.MultipartReader()
	if err != nil {
		respondMultipartError(c, err)
		return
	}
	part, err := nextFilePart(multipartReader)
	if err != nil {
		respondMultipartError(c, err)
		return
	}
	defer part.Close()
	// Content-Length(멀티파트 오버헤드 포함)는 파일 크기의 상한이므로 재할당 없이 한 번에 담깁니다.
	// bytes.MinRead만큼 여유를 둬야 ReadFrom이 마지막 읽기에서 버퍼를 두 배로 키우지 않습니다.
	// 업로드마다 최대 수 MB를 새로 할당하지 않도록 버퍼를 풀에서 재사용합니다.
	buffer := uploadBuffers.Get().(*bytes.Buffer)
	defer h.releaseUploadBuffer(buffer)
	// 상한을 넘는 파일은 한 바이트 더 읽어서 구분합니다.
	fileReadLimit := maxFileBytes + 1
	buffer.Grow(int(min(max(c.Request.ContentLength, 0), fileReadLimit)) + bytes.MinRead)
	if _, err = buffer.ReadFrom(io.LimitReader(part, fileReadLimit)); err != nil {
		respondMultipartError(c, err)
		return
	}
	if int64(buffer.Len()) > maxFileBytes {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	imageURL, err := h.store.Save(c.Request.Context(), user.ID, buffer.Bytes())
	switch {
	case errors.Is(err, media.ErrImageQuotaExceeded), errors.Is(err, media.ErrVideoStorageFull):
		response.RespondError(c, http.StatusInsufficientStorage, err)
		return
	case errors.Is(err, media.ErrInvalidImage):
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	case err != nil:
		response.RespondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"url": imageURL})
}

// uploadBuffers는 이미지 업로드 본문 버퍼를 요청 간에 재사용합니다.
// Store.Save는 입력 슬라이스를 보관하지 않으므로 응답 후 바로 반환해도 안전합니다.
var uploadBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// releaseUploadBuffer는 길이를 모르는 요청 등으로 비정상적으로 커진 버퍼는 풀에 남기지 않아
// 큰 메모리가 계속 붙잡히지 않게 합니다.
func (h *Handler) releaseUploadBuffer(buffer *bytes.Buffer) {
	if int64(buffer.Cap()) > 2*(h.store.MaxBytes()+bytes.MinRead) {
		return
	}
	buffer.Reset()
	uploadBuffers.Put(buffer)
}

func (h *Handler) allowVideoUpload(c *gin.Context, owner, teamID, projectID string) bool {
	if owner == "" {
		response.Unauthorized(c)
		return false
	}
	target := teamID
	if target == "" {
		target = projectID
	}
	if (teamID != "" && projectID != "") || len(target) != 36 || uuid.Validate(target) != nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return false
	}
	allowed, err := h.canUploadVideo(c.Request.Context(), owner, teamID, projectID)
	if err != nil {
		response.RespondError(c, http.StatusInternalServerError, err)
		return false
	}
	if !allowed {
		response.Forbidden(c)
	}
	return allowed
}

func (h *Handler) UploadVideo(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	if !h.allowVideoUpload(c, user.ID, c.Query("teamId"), c.Query("projectId")) {
		return
	}
	if !setVideoTransferDeadlines(c, true) {
		return
	}
	maxBodyBytes := h.store.MaxVideoBytes() + multipartOverheadBytes
	if c.Request.ContentLength > maxBodyBytes {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	boundary, ok := multipartBoundary(c.Request)
	if !ok {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	// 소켓은 1MB 읽기 버퍼로 읽고, 파일 내용은 이 버퍼에서 복사 없이 바로 디스크에 씁니다(O_DIRECT).
	var body io.Reader = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	if batched := newLowWaterReader(body, tcpconn.FromContext(c.Request.Context()), c.Request.ContentLength); batched != nil {
		defer batched.reset()
		body = batched
	}
	bodyReader := videoBodyReaders.Get().(*bufio.Reader)
	bodyReader.Reset(body)
	defer func() {
		bodyReader.Reset(nil)
		videoBodyReaders.Put(bodyReader)
	}()
	part, err := readVideoPart(bodyReader, boundary)
	if err != nil {
		respondVideoUploadError(c, err)
		return
	}
	// 파트 뒤에 다른 파트가 있거나 본문이 잘리면 WriteTo가 오류를 돌려주고, SaveVideo는 파일을 남기지 않습니다.
	videoURL, size, err := h.store.SaveVideo(c.Request.Context(), user.ID, c.Request.ContentLength, part)
	if err != nil {
		respondVideoUploadError(c, err)
		return
	}
	h.respondSavedVideo(c, user.ID, media.SavedVideo{URL: videoURL, FileName: part.fileName, Size: size})
}

func (h *Handler) respondSavedVideo(c *gin.Context, owner string, saved media.SavedVideo) {
	uploadURL, err := h.store.SignUploadURL(saved.URL, owner)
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

// videoBodyReaders는 영상 본문 읽기 버퍼(1MB)를 재사용합니다. 크게 읽을수록 읽기 시스템 콜과
// 경계 검색 호출이 줄어 CPU를 덜 씁니다(256KB 대비 컨테이너 간 측정에서 1GiB당 CPU 약 20% 감소, 업로드당 메모리 +0.75MB).
var videoBodyReaders = sync.Pool{New: func() any { return bufio.NewReaderSize(nil, 1<<20) }}

// multipartBoundary는 http.Request.MultipartReader와 같은 조건으로 multipart/form-data 경계를 꺼냅니다.
func multipartBoundary(request *http.Request) (string, bool) {
	mediaType, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return "", false
	}
	return params["boundary"], true
}

// nextFilePart는 FormFile과 같이 다른 필드는 건너뛰고 첫 번째 "file" 파일 파트를 반환합니다.
func nextFilePart(reader *multipart.Reader) (*multipart.Part, error) {
	for {
		part, err := reader.NextPart()
		if err != nil {
			return nil, err
		}
		if part.FormName() == "file" && part.FileName() != "" {
			return part, nil
		}
		_ = part.Close()
	}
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
	// os.Stat 후 http.ServeFile을 호출하면 open/stat이 중복되므로 파일을 한 번만 열어 재사용합니다.
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(c.Writer, c.Request)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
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
	http.ServeContent(sendfileWriter{c.Writer}, c.Request, filename, info.ModTime(), file)
}

// sendfileWriter는 gin.ResponseWriter에 없는 io.ReaderFrom을 net/http 원본 writer로 연결합니다.
// gin writer를 그대로 넘기면 ServeContent가 요청마다 32KB 버퍼를 할당해 파일을 사용자 공간으로
// 복사하지만, ReadFrom을 노출하면 *os.File → TCP 구간에서 커널 sendfile(zero-copy)을 사용합니다.
type sendfileWriter struct{ gin.ResponseWriter }

func (w sendfileWriter) ReadFrom(source io.Reader) (int64, error) {
	w.ResponseWriter.WriteHeaderNow()
	if unwrapper, ok := w.ResponseWriter.(interface{ Unwrap() http.ResponseWriter }); ok {
		if readerFrom, ok := unwrapper.Unwrap().(io.ReaderFrom); ok {
			return readerFrom.ReadFrom(source)
		}
	}
	return io.Copy(struct{ io.Writer }{w.ResponseWriter}, source)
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

func respondMultipartError(c *gin.Context, err error) {
	var maxBytesError *http.MaxBytesError
	if errors.As(err, &maxBytesError) {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
}

func respondVideoUploadError(c *gin.Context, err error) {
	var maxBytesError *http.MaxBytesError
	switch {
	case errors.Is(err, media.ErrVideoTooLarge), errors.As(err, &maxBytesError):
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
	case errors.Is(err, media.ErrVideoQuotaExceeded), errors.Is(err, media.ErrVideoStorageFull):
		response.RespondError(c, http.StatusInsufficientStorage, err)
	case errors.Is(err, media.ErrInvalidVideo), errors.Is(err, errMalformedMultipart),
		errors.Is(err, errNoVideoFilePart), errors.Is(err, io.ErrUnexpectedEOF):
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
	default:
		response.RespondError(c, http.StatusInternalServerError, err)
	}
}
