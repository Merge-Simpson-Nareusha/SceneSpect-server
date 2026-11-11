package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
)

const testVideoChunkSize = 64 << 10

func newChunkedUploadServer(t *testing.T) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store, err := media.NewStore(t.TempDir(), 1<<20, 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(store)
	if handler.uploads, err = media.NewVideoUploads(store, testVideoChunkSize); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	handler.Register(router, router.Group("/api/v1"), func(c *gin.Context) { c.Next() })
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func doRequest(t *testing.T, method, url string, body io.Reader) (*http.Response, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response, data
}

func startChunkedUpload(t *testing.T, server *httptest.Server, size int) videoUploadStatusResponse {
	t.Helper()
	body := fmt.Sprintf(`{"fileName":"clip.mp4","sizeBytes":%d}`, size)
	response, err := http.Post(server.URL+"/api/v1/media/videos/uploads", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var status videoUploadStatusResponse
	_ = json.NewDecoder(response.Body).Decode(&status)
	if response.StatusCode != http.StatusCreated || status.UploadID == "" {
		t.Fatalf("start status = %d body = %+v", response.StatusCode, status)
	}
	return status
}

func TestChunkedVideoUploadReassemblesAndServesVideo(t *testing.T) {
	server := newChunkedUploadServer(t)
	video := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, make([]byte, 4*testVideoChunkSize+777)...)
	for i := 12; i < len(video); i++ {
		video[i] = byte(i * 7)
	}
	status := startChunkedUpload(t, server, len(video))
	if status.ChunkSizeBytes != testVideoChunkSize || status.ChunkCount != 5 || len(status.MissingChunks) != 5 {
		t.Fatalf("status = %+v", status)
	}
	base := server.URL + "/api/v1/media/videos/uploads/" + status.UploadID
	var wait sync.WaitGroup
	for index := range status.ChunkCount {
		wait.Add(1)
		go func() {
			defer wait.Done()
			start := index * testVideoChunkSize
			chunk := video[start:min(start+testVideoChunkSize, len(video))]
			response, body := doRequest(t, http.MethodPut, fmt.Sprintf("%s/chunks/%d", base, index), bytes.NewReader(chunk))
			if response.StatusCode != http.StatusNoContent {
				t.Errorf("chunk %d status = %d body = %s", index, response.StatusCode, body)
			}
		}()
	}
	wait.Wait()
	response, body := doRequest(t, http.MethodGet, base, nil)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"missingChunks":[]`) {
		t.Fatalf("status = %d body = %s", response.StatusCode, body)
	}
	response, body = doRequest(t, http.MethodPost, base+"/complete", nil)
	var saved struct {
		URL       string
		FileName  string
		SizeBytes int64
	}
	_ = json.Unmarshal(body, &saved)
	if response.StatusCode != http.StatusCreated || saved.SizeBytes != int64(len(video)) || saved.FileName != "clip.mp4" {
		t.Fatalf("complete status = %d body = %s", response.StatusCode, body)
	}
	response, served := doRequest(t, http.MethodGet, server.URL+saved.URL, nil)
	if response.StatusCode != http.StatusOK || !bytes.Equal(served, video) {
		t.Fatalf("served status = %d, equal = %v", response.StatusCode, bytes.Equal(served, video))
	}
}

func TestChunkedVideoUploadErrors(t *testing.T) {
	server := newChunkedUploadServer(t)
	status := startChunkedUpload(t, server, 2*testVideoChunkSize)
	base := server.URL + "/api/v1/media/videos/uploads/" + status.UploadID

	if response, _ := doRequest(t, http.MethodPost, base+"/complete", nil); response.StatusCode != http.StatusConflict {
		t.Fatalf("incomplete complete status = %d", response.StatusCode)
	}
	if response, _ := doRequest(t, http.MethodPut, base+"/chunks/0", bytes.NewReader(make([]byte, 10))); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("short chunk status = %d", response.StatusCode)
	}
	if response, _ := doRequest(t, http.MethodPut, base+"/chunks/x", bytes.NewReader(make([]byte, 10))); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad index status = %d", response.StatusCode)
	}
	// 길이를 알 수 없는 본문(Transfer-Encoding: chunked)은 받지 않습니다.
	unknownLength := io.MultiReader(bytes.NewReader(make([]byte, testVideoChunkSize)))
	if response, _ := doRequest(t, http.MethodPut, base+"/chunks/0", unknownLength); response.StatusCode != http.StatusLengthRequired {
		t.Fatalf("unknown length status = %d", response.StatusCode)
	}
	if response, _ := doRequest(t, http.MethodPut, server.URL+"/api/v1/media/videos/uploads/missing/chunks/0", bytes.NewReader(make([]byte, 10))); response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown upload status = %d", response.StatusCode)
	}
	tooLarge := `{"fileName":"a.mp4","sizeBytes":4194305}`
	response, err := http.Post(server.URL+"/api/v1/media/videos/uploads", "application/json", strings.NewReader(tooLarge))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large start status = %d", response.StatusCode)
	}
	if response, _ := doRequest(t, http.MethodDelete, base, nil); response.StatusCode != http.StatusNoContent {
		t.Fatalf("abort status = %d", response.StatusCode)
	}
	if response, _ := doRequest(t, http.MethodGet, base, nil); response.StatusCode != http.StatusNotFound {
		t.Fatalf("aborted status = %d", response.StatusCode)
	}
}

func TestChunkedVideoUploadStorageFullIsInsufficientStorage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	respondChunkedUploadError(c, fmt.Errorf("start: %w", media.ErrVideoStorageFull))
	if recorder.Code != http.StatusInsufficientStorage {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInsufficientStorage)
	}
}
