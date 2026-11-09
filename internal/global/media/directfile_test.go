package media

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestDirectFileWritesExactContentAndLength(t *testing.T) {
	for _, size := range []int{0, 1, directBlockSize - 1, directBlockSize, directChunkSize, directChunkSize + 1, 3*directChunkSize + 12345} {
		path := filepath.Join(t.TempDir(), "video.tmp")
		// Linux에서는 실제 O_DIRECT로 열어 정렬 조건까지 검증합니다(지원하지 않으면 일반 모드).
		file, _, err := openVideoFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := make([]byte, size)
		for i := range want {
			want[i] = byte(i*31 + 7)
		}
		writer := &directFile{file: file, buffer: directBuffers.Get().(*alignedBuffer)}
		if uintptr(unsafe.Pointer(&writer.buffer.bytes[0]))%directBlockSize != 0 {
			t.Fatal("buffer is not block aligned")
		}
		// 청크·블록 경계와 어긋나는 크기로 나눠 씁니다.
		for rest := want; len(rest) > 0; {
			n := min(len(rest), 100_003)
			if _, err := writer.Write(rest[:n]); err != nil {
				t.Fatalf("size %d: %v", size, err)
			}
			rest = rest[n:]
		}
		if err := writer.finish(); err != nil {
			t.Fatalf("size %d: finish: %v", size, err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("size %d: content differs (got %d bytes)", size, len(got))
		}
	}
}
