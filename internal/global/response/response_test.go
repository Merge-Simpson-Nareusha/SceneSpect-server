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
