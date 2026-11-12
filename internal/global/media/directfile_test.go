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
		writer := &directFile{file: file}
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

// 정렬된 입력은 복사 없이 바로 쓰고, 정렬되지 않은 앞뒤 자투리와 섞여도 내용이 같아야 합니다.
// 자투리를 다 쓰고 나면 공용 버퍼를 돌려줘 업로드마다 버퍼를 붙잡지 않아야 합니다.
func TestDirectFileMixesAlignedAndUnalignedWrites(t *testing.T) {
	source := directBuffers.Get().(*alignedBuffer) // 정렬된 원본 데이터
	defer directBuffers.Put(source)
	if uintptr(unsafe.Pointer(&source.bytes[0]))%directBlockSize != 0 {
		t.Fatal("pool buffer is not block aligned")
	}
	for i := range source.bytes {
		source.bytes[i] = byte(i*17 + 5)
	}
	aligned := source.bytes[:256<<10]
	pieces := [][]byte{
		source.bytes[3 : 3+8192],           // 정렬 안 됨(헤더 뒤 첫 조각)
		source.bytes[:directBlockSize*3-3], // 길이가 블록 배수가 아님
		aligned,                            // 앞 자투리가 블록 배수가 아니라 복사
		aligned,
		source.bytes[:100], // 마지막 자투리
	}
	path := filepath.Join(t.TempDir(), "video.tmp")
	file, _, err := openVideoFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := &directFile{file: file}
	var want []byte
	for i, piece := range pieces {
		if _, err := writer.Write(piece); err != nil {
			t.Fatalf("piece %d: %v", i, err)
		}
		want = append(want, piece...)
	}
	if err := writer.finish(); err != nil {
		t.Fatal(err)
	}
	if writer.buffer != nil {
		t.Fatal("buffer was not returned to the pool")
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("content differs (got %d bytes, want %d)", len(got), len(want))
	}

	// 처음부터 정렬된 조각만 오면 정렬 버퍼를 빌리지 않습니다.
	file, _, err = openVideoFile(filepath.Join(t.TempDir(), "aligned.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer = &directFile{file: file}
	if _, err := writer.Write(aligned); err != nil {
		t.Fatal(err)
	}
	if writer.buffer != nil {
		t.Fatal("aligned write borrowed a buffer")
	}
}
