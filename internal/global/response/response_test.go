package response

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func bindRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/", func(c *gin.Context) {
		var input struct {
			Name string `json:"name"`
		}
		if BindJSON(c, &input) {
			c.String(http.StatusOK, input.Name)
		}
	})
	return router
}

func TestBindJSONAcceptsNormalBody(t *testing.T) {
	recorder := httptest.NewRecorder()
	bindRouter().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ok"}`)))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "ok" {
		t.Fatalf("status=%d body=%q", recorder.Code, recorder.Body.String())
	}
}

func TestBindJSONRejectsOversizedBody(t *testing.T) {
	huge := `{"name":"` + strings.Repeat("a", MaxJSONBodyBytes) + `"}`
	// Content-Length로 미리 거부되는 경우
	recorder := httptest.NewRecorder()
	bindRouter().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(huge)))
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("content-length status=%d", recorder.Code)
	}
	// 길이를 모르는(chunked) 본문은 읽는 도중 상한에서 중단되는 경우
	request := httptest.NewRequest(http.MethodPost, "/", struct{ *bytes.Reader }{bytes.NewReader([]byte(huge))})
	request.ContentLength = -1
	recorder = httptest.NewRecorder()
	bindRouter().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("streamed status=%d", recorder.Code)
	}
}

func TestStreamJSONMatchesStandardJSON(t *testing.T) {
	value := gin.H{
		"issues":   []string{strings.Repeat("<장면> & 테스트\u2028\u2029", 4096)},
		"comments": []string{},
		"missing":  []string(nil),
	}
	router := gin.New()
	router.GET("/standard", func(c *gin.Context) {
		c.JSON(http.StatusOK, value)
	})
	router.GET("/stream", func(c *gin.Context) {
		StreamJSON(c, http.StatusOK, value)
	})

	standard := httptest.NewRecorder()
	router.ServeHTTP(standard, httptest.NewRequest(http.MethodGet, "/standard", nil))
	stream := httptest.NewRecorder()
	router.ServeHTTP(stream, httptest.NewRequest(http.MethodGet, "/stream", nil))

	if stream.Code != standard.Code || stream.Header().Get("Content-Type") != standard.Header().Get("Content-Type") {
		t.Fatalf("response metadata = (%d, %q), want (%d, %q)", stream.Code,
			stream.Header().Get("Content-Type"), standard.Code, standard.Header().Get("Content-Type"))
	}
	if !bytes.Equal(stream.Body.Bytes(), standard.Body.Bytes()) {
		t.Fatalf("JSON differs from standard output (stream %d bytes, standard %d bytes)", stream.Body.Len(), standard.Body.Len())
	}
}
