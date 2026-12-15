package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/tcpconn"
)

// 작은 조각으로 천천히 보내도 본문 끝까지 받고, 같은 연결의 다음 요청이 멈추지 않는지 확인합니다.
// (Linux에서는 실제로 SO_RCVLOWAT이 켜집니다.)
func TestVideoUploadWithLowWaterCompletesAndConnectionStaysUsable(t *testing.T) {
	server := httptest.NewUnstartedServer(newMediaTestRouter(t, 1<<20))
	server.Config.ConnContext = tcpconn.WithConn
	server.Start()
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1}, Timeout: 10 * time.Second}

	video := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, make([]byte, 900_001)...)
	for i := 12; i < len(video); i++ {
		video[i] = byte(i * 11)
	}
	body, contentType := multipartBody(t, false, "a.mp4", video)
	payload := body.Bytes()
	reader, writer := io.Pipe()
	go func() {
		for rest := payload; len(rest) > 0; {
			n := min(len(rest), 3000)
			if _, err := writer.Write(rest[:n]); err != nil {
				return
			}
			rest = rest[n:]
			if len(rest)%30 == 0 {
				time.Sleep(time.Millisecond)
			}
		}
		_ = writer.Close()
	}()
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/media/videos?teamId="+testUploadTeam, reader)
	request.ContentLength = int64(len(payload))
	request.Header.Set("Content-Type", contentType)
	response, err := client.Do(request)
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
		t.Fatalf("upload status=%d size=%d", response.StatusCode, uploaded.SizeBytes)
	}

	// 같은 연결(MaxConnsPerHost 1, keep-alive)로 작은 요청을 보냅니다. 기준이 복구되지 않았다면 멈춥니다.
	response, err = client.Get(server.URL + uploaded.URL)
	if err != nil {
		t.Fatal(err)
	}
	served, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if !bytes.Equal(served, video) {
		t.Fatal("served video differs")
	}
}
