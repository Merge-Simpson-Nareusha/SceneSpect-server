package handler

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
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
	buffer.Grow(int(min(max(c.Request.ContentLength, 0), h.store.MaxBytes()+1)) + bytes.MinRead)
	if _, err = buffer.ReadFrom(io.LimitReader(part, h.store.MaxBytes()+1)); err != nil {
		respondMultipartError(c, err)
		return
	}
	if int64(buffer.Len()) > h.store.MaxBytes() {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	imageURL, err := h.store.Save(c.Request.Context(), buffer.Bytes())
	if err != nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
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

func (h *Handler) UploadVideo(c *gin.Context) {
	if !setVideoTransferDeadlines(c, true) {
		return
	}
	const multipartOverhead = 512 << 10
	maxBody := h.store.MaxVideoBytes() + multipartOverhead
	if c.Request.ContentLength > maxBody {
		response.RespondError(c, http.StatusRequestEntityTooLarge, response.ErrInvalid)
		return
	}
	boundary, ok := multipartBoundary(c.Request)
	if !ok {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	// multipart.Reader는 내부 버퍼가 4KB라서 소켓에서 직접 읽으면 1GB 영상에 read 시스템 콜이
	// 26만 번 일어납니다. 그 아래에 256KB 버퍼를 두어 소켓은 큰 단위로 읽고, 4KB 단위 읽기는
	// 메모리 복사로 처리합니다.
	bodyReader := videoBodyReaders.Get().(*bufio.Reader)
	bodyReader.Reset(http.MaxBytesReader(c.Writer, c.Request.Body, maxBody))
	defer func() {
		bodyReader.Reset(nil)
		videoBodyReaders.Put(bodyReader)
	}()
	multipartReader := multipart.NewReader(bodyReader, boundary)
	part, err := multipartReader.NextPart()
	if err != nil {
		respondMultipartError(c, err)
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
		respondMultipartError(c, closeErr)
		return
	}
	if extraPart, err := multipartReader.NextPart(); err == nil {
		_ = extraPart.Close()
		_ = h.store.RemoveURL(videoURL)
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	} else if !errors.Is(err, io.EOF) {
		_ = h.store.RemoveURL(videoURL)
		respondMultipartError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"url":         videoURL,
		"fileName":    filepath.Base(part.FileName()),
		"sizeBytes":   size,
		"contentType": "video/mp4",
	})
}

var videoBodyReaders = sync.Pool{New: func() any { return bufio.NewReaderSize(nil, 256<<10) }}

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
	if strings.HasSuffix(filename, ".mp4") {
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
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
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
