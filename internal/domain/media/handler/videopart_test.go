package handler

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
)

const testBoundary = "XyZboundary"

// referenceVideoPart는 기존 구현(mime/multipart)과 같은 규칙으로 결과를 만듭니다:
// 첫 파트가 "file" 파일 파트여야 하고, 뒤에 다른 파트가 없어야 합니다.
func referenceVideoPart(body []byte) (string, []byte, bool) {
	reader := multipart.NewReader(bytes.NewReader(body), testBoundary)
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		return "", nil, false
	}
	content, err := io.ReadAll(part)
	if err != nil {
		return "", nil, false
	}
	if _, err := reader.NextPart(); !errors.Is(err, io.EOF) {
		return "", nil, false
	}
	return filepath.Base(part.FileName()), content, true
}

func parseVideoPart(body []byte, bufferSize int) (string, []byte, error) {
	reader := bufio.NewReaderSize(bytes.NewReader(body), bufferSize)
	part, err := readVideoPart(reader, testBoundary)
	if err != nil {
		return "", nil, err
	}
	var content bytes.Buffer
	if _, err := part.WriteTo(&content); err != nil {
		return "", nil, err
	}
	return part.fileName, content.Bytes(), nil
}

func filePartBody(prefix, content, suffix string) []byte {
	return []byte(prefix + "--" + testBoundary + "\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"dir/a.mp4\"\r\n" +
		"Content-Type: video/mp4\r\n\r\n" + content + "\r\n--" + testBoundary + "--" + suffix)
}

func TestVideoPartMatchesMimeMultipart(t *testing.T) {
	delimiter := "\r\n--" + testBoundary
	cases := map[string][]byte{
		"plain":                   filePartBody("", "hello video", "\r\n"),
		"preamble and epilogue":   filePartBody("ignored preamble\r\n", "data", "\r\nepilogue"),
		"no trailing newline":     filePartBody("", "data", ""),
		"boundary-like content":   filePartBody("", "a"+delimiter+"X b"+delimiter+"-c"+"\r\n--"+testBoundary[:4], "\r\n"),
		"empty content":           filePartBody("", "", "\r\n"),
		"truncated":               filePartBody("", "data", "")[:60],
		"truncated in content":    []byte("--" + testBoundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.mp4\"\r\n\r\npartial data"),
		"wrong field":             []byte("--" + testBoundary + "\r\nContent-Disposition: form-data; name=\"note\"\r\n\r\nv\r\n--" + testBoundary + "--\r\n"),
		"no filename":             []byte("--" + testBoundary + "\r\nContent-Disposition: form-data; name=\"file\"\r\n\r\nv\r\n--" + testBoundary + "--\r\n"),
		"only close delimiter":    []byte("--" + testBoundary + "--\r\n"),
		"LF line endings":         []byte("--" + testBoundary + "\nContent-Disposition: form-data; name=\"file\"; filename=\"a.mp4\"\n\nlf data\n--" + testBoundary + "--\n"),
		"whitespace after bounds": []byte("--" + testBoundary + " \t\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.mp4\"\r\n\r\nws\r\n--" + testBoundary + "--  \r\n"),
		"file then another part": []byte("--" + testBoundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.mp4\"\r\n\r\nv\r\n--" + testBoundary +
			"\r\nContent-Disposition: form-data; name=\"x\"\r\n\r\ny\r\n--" + testBoundary + "--\r\n"),
		"empty body": {},
	}
	for name, body := range cases {
		for _, size := range []int{128, 129, 150, 200, 256 << 10} {
			wantName, wantContent, wantOK := referenceVideoPart(body)
			gotName, gotContent, err := parseVideoPart(body, size)
			if wantOK != (err == nil) || gotName != wantName || !bytes.Equal(gotContent, wantContent) {
				t.Errorf("%s (buffer %d): got (%q, %q, %v), want (%q, %q, ok=%v)", name, size, gotName, gotContent, err, wantName, wantContent, wantOK)
			}
		}
	}
}

// 경계와 비슷한 바이트열을 무작위로 섞은 본문으로, 버퍼 경계 위치가 달라도 결과가 같은지 확인합니다.
// 버퍼는 헤더 한 줄(약 80바이트)보다 커야 합니다. 실제 버퍼는 256KB입니다.
func TestVideoPartMatchesMimeMultipartRandomized(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	fragments := []string{"\r", "\n", "-", "--", "\r\n--", "\r\n--" + testBoundary, testBoundary, " ", "\t", "data", "\x00\xff"}
	for i := 0; i < 30000; i++ {
		var content strings.Builder
		for range random.IntN(60) {
			content.WriteString(fragments[random.IntN(len(fragments))])
		}
		body := filePartBody("", content.String(), []string{"", "\r\n", "  \r\n", "x"}[random.IntN(4)])
		size := 128 + random.IntN(80)
		wantName, wantContent, wantOK := referenceVideoPart(body)
		gotName, gotContent, err := parseVideoPart(body, size)
		if wantOK != (err == nil) || (wantOK && (gotName != wantName || !bytes.Equal(gotContent, wantContent))) {
			t.Fatalf("buffer %d body %q: got (%q, %q, %v), want (%q, %q, ok=%v)", size, body, gotName, gotContent, err, wantName, wantContent, wantOK)
		}
	}
}

func TestVideoPartWritesLargeChunks(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcdef"), 100_000)
	body := filePartBody("", string(content), "\r\n")
	reader := bufio.NewReaderSize(bytes.NewReader(body), 256<<10)
	part, err := readVideoPart(reader, testBoundary)
	if err != nil {
		t.Fatal(err)
	}
	writer := &countingWriter{}
	if _, err := part.WriteTo(writer); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(writer.data.Bytes(), content) {
		t.Fatal("content differs")
	}
	// 1.6MB를 256KB 버퍼로 쓰면 7~8번이면 충분합니다(기존 4KB 방식은 약 400번).
	if writer.writes > 10 {
		t.Fatalf("writes = %d, want <= 10", writer.writes)
	}
}

type countingWriter struct {
	data   bytes.Buffer
	writes int
}

func (w *countingWriter) Write(p []byte) (int, error) {
	w.writes++
	return w.data.Write(p)
}

// alignmentRecorder는 WriteTo가 넘기는 조각이 4KB 주소·길이로 정렬됐는지 셉니다.
type alignmentRecorder struct {
	content         bytes.Buffer
	aligned, writes int
}

func (r *alignmentRecorder) Write(p []byte) (int, error) {
	r.writes++
	if len(p)%media.VideoWriteAlignment == 0 && uintptr(unsafe.Pointer(unsafe.SliceData(p)))%media.VideoWriteAlignment == 0 {
		r.aligned++
	}
	return r.content.Write(p)
}

// 영상 저장소(O_DIRECT)가 읽기 버퍼에서 복사 없이 쓰려면, 첫 조각(헤더 바로 뒤라 정렬되지 않음)과
// 마지막 조각을 빼고는 주소와 길이가 4KB 단위로 맞아야 합니다.
func TestVideoPartHandsOverBlockAlignedChunks(t *testing.T) {
	content := make([]byte, 8<<20+12345)
	for i := range content {
		content[i] = byte(i*13 + 1)
	}
	body := filePartBody("", string(content), "\r\n")
	reader := bufio.NewReaderSize(bytes.NewReader(body), 1<<20)
	part, err := readVideoPart(reader, testBoundary)
	if err != nil {
		t.Fatal(err)
	}
	var recorder alignmentRecorder
	if _, err := part.WriteTo(&recorder); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(recorder.content.Bytes(), content) {
		t.Fatal("content differs")
	}
	if recorder.writes < 8 || recorder.aligned < recorder.writes-2 {
		t.Fatalf("aligned %d of %d writes; want all but the first and last", recorder.aligned, recorder.writes)
	}
}
