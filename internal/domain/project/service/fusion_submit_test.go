package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

// 영상 파일과 로컬 수신기를 한 번만 준비해 HTTP 전송 비용을 측정합니다.
func BenchmarkFusionSubmit(b *testing.B) {
	const size = 16 << 20
	video, err := os.CreateTemp(b.TempDir(), "fixture-*.mp4")
	if err != nil {
		b.Fatal(err)
	}
	defer video.Close()
	if err := video.Truncate(size); err != nil {
		b.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil || n != r.ContentLength || n <= size {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, `{"analysis_id":"8a9bd5d4e92347e994d3c714e9e917d4","status":"queued","external_id":"test"}`)
	}))
	defer server.Close()
	client := NewFusionAnalysisService(nil, nil, server.URL, "fixture", 2*time.Hour, FusionPreflight{Timeout: 15 * time.Second, Retries: 2}).client
	for _, name := range []string{"off", "on"} {
		b.Run(name, func(b *testing.B) {
			options := model.FusionOptions{SubtitleProofread: name == "on"}
			b.SetBytes(size)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := client.submit(b.Context(), video, size, "test", options, "test-transfer"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
