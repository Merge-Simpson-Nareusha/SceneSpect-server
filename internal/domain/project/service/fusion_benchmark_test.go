package service

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 네트워크 편차를 줄이기 위해 동일한 1,000개 장면 응답을 로컬에서 반복 처리합니다.
func BenchmarkFusionResult(b *testing.B) {
	benchmarkFusionResult(b, 0)
}

func BenchmarkFusionSubtitles(b *testing.B) {
	for _, count := range []int{100, 1000, maxAnalysisEvents} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			benchmarkFusionResult(b, count)
		})
	}
}

func benchmarkFusionResult(b *testing.B, count int) {
	var data bytes.Buffer
	data.WriteString(`{"shots":[`)
	for i := range 1000 {
		if i > 0 {
			data.WriteByte(',')
		}
		fmt.Fprintf(&data, `{"shot_id":"s%d","start_ms":%d,"end_ms":%d}`, i, i*100, i*100+100)
	}
	data.WriteString(`],"events":[],"suppressed_events":[],"decode_failed_windows":[],
		"settings":{"analysis_unit":"shot","speech_unit":"shot","threshold":0.5,"yamnet":true}`)
	if count > 0 {
		data.WriteString(`,"subtitle_proofread":{"status":"succeeded","suggestions":[`)
		for i := range count {
			if i > 0 {
				data.WriteByte(',')
			}
			fmt.Fprintf(&data, `{"start":%d,"end":%d,"text":"오늘은\n날씨가 조아요","suggested_text":"오늘은\n날씨가 좋아요"}`, i, i+1)
		}
		data.WriteString(`]}`)
	}
	data.WriteByte('}')
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(data.Bytes())
	}))
	defer server.Close()
	client := fusionClient{baseURL: server.URL, http: server.Client()}
	b.ReportAllocs()
	b.SetBytes(int64(data.Len()))
	for b.Loop() {
		result, err := client.result(b.Context(), "test")
		if err != nil {
			b.Fatal(err)
		}
		if _, err := result.toSceneSpect(); err != nil {
			b.Fatal(err)
		}
	}
}
