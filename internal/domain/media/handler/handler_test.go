package handler

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
)

func newMediaTestRouter(t *testing.T, maxImageBytes int64) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store, err := media.NewStore(t.TempDir(), maxImageBytes, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	noAuth := func(c *gin.Context) { c.Next() }
	NewHandler(store).Register(router, router.Group("/api/v1"), noAuth)
	return router
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func multipartBody(t *testing.T, extraField bool, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if extraField {
		if err := writer.WriteField("note", "ignored"); err != nil {
			t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, writer.FormDataContentType()
}

func TestImageUploadStreamsFilePartAndServesIt(t *testing.T) {
	router := newMediaTestRouter(t, 1<<20)
	body, contentType := multipartBody(t, true, "a.png", pngBytes(t))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/media/images", body)
	request.Header.Set("Content-Type", contentType)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("upload status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var uploaded struct{ URL string }
	if err := json.Unmarshal(recorder.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, uploaded.URL, nil))
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("serve status = %d type=%q", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	if _, err := png.Decode(recorder.Body); err != nil {
		t.Fatalf("served file is not a PNG: %v", err)
	}
}

func TestImageUploadRejectsOversizedAndMissingFile(t *testing.T) {
	router := newMediaTestRouter(t, 1024)
	body, contentType := multipartBody(t, false, "a.png", bytes.Repeat([]byte{1}, 4096))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/media/images", body)
	request.Header.Set("Content-Type", contentType)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d", recorder.Code)
	}

	var empty bytes.Buffer
	writer := multipart.NewWriter(&empty)
	_ = writer.WriteField("note", "no file")
	_ = writer.Close()
	request = httptest.NewRequest(http.MethodPost, "/api/v1/media/images", &empty)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("missing file status = %d", recorder.Code)
	}
}

func TestServeMissingFileReturnsNotFound(t *testing.T) {
	router := newMediaTestRouter(t, 1<<20)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/media/550e8400-e29b-41d4-a716-446655440000.png", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d", recorder.Code)
	}
}

// 영상 핸들러는 ResponseController로 deadline을 설정하므로 실제 HTTP 서버로 검증합니다.
func TestVideoServeSupportsRangeRequests(t *testing.T) {
	server := httptest.NewServer(newMediaTestRouter(t, 1<<20))
	defer server.Close()
	video := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte{7}, 100)...)
	body, contentType := multipartBody(t, false, "a.mp4", video)
	response, err := http.Post(server.URL+"/api/v1/media/videos", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	var uploaded struct{ URL string }
	_ = json.NewDecoder(response.Body).Decode(&uploaded)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d", response.StatusCode)
	}

	request, _ := http.NewRequest(http.MethodGet, server.URL+uploaded.URL, nil)
	request.Header.Set("Range", "bytes=4-7")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	partial, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusPartialContent || string(partial) != "ftyp" || response.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("range status = %d body=%q type=%q", response.StatusCode, partial, response.Header.Get("Content-Type"))
	}
}

func TestVideoUploadRejectsNonMultipartBody(t *testing.T) {
	server := httptest.NewServer(newMediaTestRouter(t, 1<<20))
	defer server.Close()
	for _, contentType := range []string{"application/octet-stream", "multipart/form-data", "multipart/mixed; boundary=x"} {
		response, err := http.Post(server.URL+"/api/v1/media/videos", contentType, bytes.NewReader([]byte("ftyp")))
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("%q status = %d", contentType, response.StatusCode)
		}
	}
}

func TestVideoUploadStoresLargeBodyExactly(t *testing.T) {
	server := httptest.NewServer(newMediaTestRouter(t, 1<<20))
	defer server.Close()
	// 256KB 읽기 버퍼와 4KB multipart 버퍼 경계를 여러 번 넘는 크기입니다.
	video := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, make([]byte, 700_001)...)
	for i := 12; i < len(video); i++ {
		video[i] = byte(i * 13)
	}
	body, contentType := multipartBody(t, false, "a.mp4", video)
	response, err := http.Post(server.URL+"/api/v1/media/videos", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	var uploaded struct {
		URL       string
		SizeBytes int64
	}
	_ = json.NewDecoder(response.Body).Decode(&uploaded)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusCreated || uploaded.SizeBytes != int64(len(video)) {
		t.Fatalf("upload status = %d size = %d", response.StatusCode, uploaded.SizeBytes)
	}
	response, err = http.Get(server.URL + uploaded.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	served, _ := io.ReadAll(response.Body)
	if !bytes.Equal(served, video) {
		t.Fatal("served video differs from upload")
	}
}
