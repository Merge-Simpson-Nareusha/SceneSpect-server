package response

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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

type failedWriter struct{ *httptest.ResponseRecorder }

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestStreamJSONIsolatesResponsesAfterFailure(t *testing.T) {
	for i := range 16 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			value := fmt.Sprintf("response-%d", i)
			for range 50 {
				failed := streamingJSON{value: []string{value, strings.Repeat("x", 40000)}}
				if err := failed.Render(failedWriter{httptest.NewRecorder()}); !errors.Is(err, io.ErrClosedPipe) {
					t.Fatalf("write error = %v", err)
				}
				next := httptest.NewRecorder()
				if err := (streamingJSON{value: value}).Render(next); err != nil {
					t.Fatal(err)
				}
				if next.Body.String() != fmt.Sprintf("%q", value) {
					t.Fatal("response contains data from another request")
				}
			}
		})
	}
}

type countWriter struct {
	header http.Header
	writes int
	bytes  int
}

func (w *countWriter) Header() http.Header { return w.header }
func (w *countWriter) WriteHeader(int)     {}
func (w *countWriter) Write(p []byte) (int, error) {
	w.writes++
	w.bytes += len(p)
	return len(p), nil
}

func BenchmarkStreamJSON(b *testing.B) {
	for _, n := range []int{0, 10, 1000} {
		b.Run(fmt.Sprintf("issues-%d", n), func(b *testing.B) {
			type issue struct {
				Title       string `json:"title"`
				Description string `json:"description"`
				StartMS     int    `json:"startMs"`
			}
			items := make([]issue, n)
			for i := range items {
				items[i] = issue{"영상 검토", strings.Repeat("자막 확인 <&> ", 8), i * 1000}
			}
			r := streamingJSON{gin.H{"issues": items}}
			w := &countWriter{header: make(http.Header)}
			b.ReportAllocs()
			for b.Loop() {
				if err := r.Render(w); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(w.writes)/float64(b.N), "writes/op")
			b.ReportMetric(float64(w.bytes)/float64(b.N), "body-B/op")
		})
	}
}

func TestBindJSONValidatesEntireStream(t *testing.T) {
	router := gin.New()
	router.POST("/", func(c *gin.Context) {
		var body struct {
			Name string `json:"name" binding:"required"`
		}
		if BindJSONWithLimit(c, &body, 32) {
			c.Status(http.StatusNoContent)
		}
	})
	const valid = `{"name":"ok"}`
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"exact limit", valid + strings.Repeat(" ", 32-len(valid)), 204},
		{"extra whitespace", valid + strings.Repeat(" ", 33-len(valid)), 413},
		{"second document", valid + "{}", 400},
		{"duplicate name", `{"name":"a","n\u0061me":"b"}`, 400},
		{"required field", "{}", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			req.ContentLength = -1
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("got %d, want %d", w.Code, tc.status)
			}
		})
	}
}
