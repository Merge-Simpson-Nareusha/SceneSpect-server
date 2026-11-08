package media

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteBehindFileKeepsContentIntact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "video.tmp")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]byte, writeBehindChunk*5+12345)
	for i := range want {
		want[i] = byte(i * 31)
	}
	writer := &writeBehindFile{file: file}
	// 청크 경계와 어긋나는 크기로 나눠 써서 구간 계산을 함께 검증합니다.
	for rest := want; len(rest) > 0; {
		n := min(len(rest), 300_001)
		if _, err := writer.Write(rest[:n]); err != nil {
			t.Fatal(err)
		}
		rest = rest[n:]
	}
	writer.finish()
	if writer.dropped != int64(len(want)) || writer.started != writer.dropped {
		t.Fatalf("dropped=%d started=%d want %d", writer.dropped, writer.started, len(want))
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("written content differs")
	}
}
