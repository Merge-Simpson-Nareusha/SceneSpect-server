package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

const testVideoChunkSize = 64 << 10
const testUploadTeam = "7ba75c59-27cc-4c16-ae21-48103dcbc394"

func allowTestVideo(_ context.Context, user, team, project string) (bool, error) {
	return user == "test-user" && team == testUploadTeam && project == "", nil
}

func TestRejectVideoBeforeStorage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		name, team, project string
		want                int
	}{
		{"missing", "", "", 400},
		{"invalid", "bad", "", 400},
		{"ambiguous", testUploadTeam, testUploadTeam, 400},
		{"team", testUploadTeam, "", 403},
		{"project", "", testUploadTeam, 403},
		{"lookup-error", "", testUploadTeam, 500},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, chunked := range []bool{false, true} {
				called := false
				// 저장소가 없는 상태에서도 거절 경로는 파일이나 세션을 만들지 않아야 합니다.
				h := Handler{canUploadVideo: func(_ context.Context, owner, team, project string) (bool, error) {
					called = true
					if owner != "test-user" || team != tt.team || project != tt.project {
						t.Fatal("권한 검사 대상 불일치")
					}
					if tt.want == 500 {
						return false, errors.New("database error")
					}
					return false, nil
				}}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Set(middleware.UserKey, security.Principal{ID: "test-user"})
				if chunked {
					body := fmt.Sprintf(`{"fileName":"clip.mp4","sizeBytes":1024,"teamId":"%s","projectId":"%s"}`, tt.team, tt.project)
					c.Request = httptest.NewRequest("POST", "/uploads", strings.NewReader(body))
					h.StartVideoUpload(c)
				} else {
					buf := bytes.NewBufferString("video")
					c.Request = httptest.NewRequest("POST", "/videos?teamId="+tt.team+"&projectId="+tt.project, buf)
					h.UploadVideo(c)
					if buf.Len() != 5 {
						t.Fatal("권한 확인 전에 영상 본문을 읽었습니다")
					}
				}
				if rec.Code != tt.want || called != (tt.want != 400) {
					t.Fatalf("chunked=%v status=%d checked=%v", chunked, rec.Code, called)
				}
			}
		})
	}
}

func newChunkedUploadServer(t *testing.T) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store, err := media.NewStore(t.TempDir(), 1<<20, 4<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(store, allowTestVideo)
	if handler.uploads, err = media.NewVideoUploads(store, testVideoChunkSize); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	testUser := func(c *gin.Context) {
		c.Set(middleware.UserKey, security.Principal{ID: "test-user"})
		c.Next()
	}
	handler.Register(router, router.Group("/api/v1"), testUser)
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
	body := fmt.Sprintf(`{"teamId":"%s","fileName":"clip.mp4","sizeBytes":%d}`, testUploadTeam, size)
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
	tooLarge := `{"teamId":"` + testUploadTeam + `","fileName":"a.mp4","sizeBytes":4194305}`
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

func newVideoTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store, err := media.NewStore(t.TempDir(), 1<<20, 1<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	testUser := func(c *gin.Context) {
		c.Set(middleware.UserKey, security.Principal{ID: "test-user"})
		c.Next()
	}
	NewHandler(store, allowTestVideo).Register(router, router.Group("/api/v1"), testUser)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func makeVideoMultipart(t *testing.T, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, writer.FormDataContentType()
}

func TestUploadVideoReturnsPlayableRangeURL(t *testing.T) {
	server := newVideoTestServer(t)
	video := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte{7}, 100)...)
	body, contentType := makeVideoMultipart(t, video)
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/media/videos?teamId="+testUploadTeam, body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var uploaded struct {
		URL         string `json:"url"`
		SizeBytes   int64  `json:"sizeBytes"`
		ContentType string `json:"contentType"`
	}
	if err := json.NewDecoder(response.Body).Decode(&uploaded); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusCreated || uploaded.SizeBytes != int64(len(video)) || uploaded.ContentType != "video/mp4" {
		t.Fatalf("upload status = %d, response = %+v", response.StatusCode, uploaded)
	}

	request, err = http.NewRequest(http.MethodGet, server.URL+uploaded.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Range", "bytes=4-7")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	partial, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusPartialContent || string(partial) != "ftyp" || response.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("range status = %d, body = %q, headers = %v", response.StatusCode, partial, response.Header)
	}
}

func TestUploadVideoRejectsInvalidAndOversizedFiles(t *testing.T) {
	server := newVideoTestServer(t)
	for _, test := range []struct {
		name   string
		data   []byte
		status int
	}{
		{name: "invalid MP4", data: []byte("not an mp4"), status: http.StatusBadRequest},
		{name: "too large", data: append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte{1}, 1<<20)...), status: http.StatusRequestEntityTooLarge},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, contentType := makeVideoMultipart(t, test.data)
			request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/media/videos?teamId="+testUploadTeam, body)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Content-Type", contentType)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
			if response.StatusCode != test.status {
				t.Fatalf("status = %d, want %d", response.StatusCode, test.status)
			}
		})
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
