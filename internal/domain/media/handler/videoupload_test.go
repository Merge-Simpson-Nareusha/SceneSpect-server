package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
)

func newVideoTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store, err := media.NewStore(t.TempDir(), 1<<20, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	NewHandler(store).Register(router, router.Group("/api/v1"), func(c *gin.Context) { c.Next() })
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
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/media/videos", body)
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
			request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/media/videos", body)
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
