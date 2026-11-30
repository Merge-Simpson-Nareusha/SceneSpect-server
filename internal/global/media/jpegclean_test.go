package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewYCbCr(image.Rect(0, 0, 64, 48), image.YCbCrSubsampleRatio420)
	for i := range img.Y {
		img.Y[i] = byte(i * 7)
	}
	for i := range img.Cb {
		img.Cb[i], img.Cr[i] = byte(i*3), byte(255-i)
	}
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func segment(marker byte, data string) []byte {
	out := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(out[2:], uint16(len(data)+2))
	return append(out, data...)
}

// withMetadata는 SOI 바로 뒤에 메타데이터 세그먼트를 넣고, EOI 뒤에 다른 데이터를 덧붙입니다.
func withMetadata(original []byte) []byte {
	var out []byte
	out = append(out, original[:2]...)
	out = append(out, segment(0xE1, "Exif\x00\x00GPS-LATITUDE-37.5665")...)
	out = append(out, segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta>secret</x:xmpmeta>")...)
	out = append(out, segment(0xED, "Photoshop 3.0\x00IPTC-city")...)
	out = append(out, segment(0xE2, "MPF\x00second-image")...)
	out = append(out, segment(0xE0, "JFXX\x00thumbnail-bytes")...)
	out = append(out, segment(0xE2, "ICC_PROFILE\x00\x01\x01display-p3")...)
	out = append(out, segment(0xFE, "comment: taken at home")...)
	out = append(out, 0xFF, 0xFF) // 마커 앞 채움 바이트
	out = append(out, original[2:]...)
	return append(out, []byte("PK\x03\x04appended zip <script>")...)
}

func TestJPEGSegmentsRemoveMetadataLosslessly(t *testing.T) {
	original := testJPEG(t)
	dirty := withMetadata(original)
	segments, ok := jpegSegments(dirty)
	if !ok {
		t.Fatal("valid JPEG rejected")
	}
	cleaned := bytes.Join(segments, nil)
	for _, secret := range []string{"Exif", "GPS", "xmpmeta", "IPTC", "MPF", "JFXX", "comment", "PK\x03\x04", "script"} {
		if bytes.Contains(cleaned, []byte(secret)) {
			t.Errorf("cleaned JPEG still contains %q", secret)
		}
	}
	if !bytes.Contains(cleaned, []byte("ICC_PROFILE")) {
		t.Error("ICC profile must be kept for correct colors")
	}
	if !bytes.HasSuffix(cleaned, []byte{0xFF, jpegEOI}) {
		t.Error("cleaned JPEG must end at EOI")
	}
	want, err := jpeg.Decode(bytes.NewReader(original))
	if err != nil {
		t.Fatal(err)
	}
	got, err := jpeg.Decode(bytes.NewReader(cleaned))
	if err != nil {
		t.Fatalf("cleaned JPEG does not decode: %v", err)
	}
	if !sameYCbCr(want.(*image.YCbCr), got.(*image.YCbCr)) {
		t.Fatal("pixels changed")
	}
}

func sameYCbCr(a, b *image.YCbCr) bool {
	return a.Rect == b.Rect && bytes.Equal(a.Y, b.Y) && bytes.Equal(a.Cb, b.Cb) && bytes.Equal(a.Cr, b.Cr)
}

func TestJPEGSegmentsKeepScanDataWithStuffingAndRestarts(t *testing.T) {
	// SOI, 최소 SOF0, SOS 뒤 압축 데이터에 0xFF00(스터핑)과 RST0이 섞인 경우 그대로 보존해야 합니다.
	var input []byte
	input = append(input, 0xFF, jpegSOI)
	input = append(input, segment(0xC0, "\x08\x00\x01\x00\x01\x01\x01\x11\x00")...)
	input = append(input, segment(jpegSOS, "\x01\x01\x00\x00\x3F\x00")...)
	scan := []byte{0x12, 0xFF, 0x00, 0x34, 0xFF, 0xD0, 0x56}
	input = append(input, scan...)
	input = append(input, 0xFF, jpegEOI)
	segments, ok := jpegSegments(input)
	if !ok || !bytes.Equal(bytes.Join(segments, nil), input) {
		t.Fatalf("ok=%v cleaned=% x", ok, bytes.Join(segments, nil))
	}
}

func TestJPEGSegmentsRejectMalformed(t *testing.T) {
	valid := testJPEG(t)
	cases := map[string][]byte{
		"empty":             {},
		"not jpeg":          []byte("\x89PNG\r\n\x1a\n"),
		"truncated":         valid[:len(valid)/2],
		"no EOI":            valid[:len(valid)-2],
		"segment too long":  append([]byte{0xFF, jpegSOI, 0xFF, 0xE1, 0xFF, 0xFF}, valid[2:]...),
		"segment too short": append([]byte{0xFF, jpegSOI, 0xFF, 0xE1, 0x00, 0x01}, valid[2:]...),
		"SOS before SOF":    append(append([]byte{0xFF, jpegSOI}, segment(jpegSOS, "\x01\x01\x00\x00\x3F\x00")...), 0x00, 0xFF, jpegEOI),
		"garbage between":   append([]byte{0xFF, jpegSOI, 0x00}, valid[2:]...),
	}
	for name, input := range cases {
		if _, ok := jpegSegments(input); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSaveJPEGStoresCleanedFileWithoutReencoding(t *testing.T) {
	directory := t.TempDir()
	store, err := NewStore(directory, 1<<20, 1<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	original := testJPEG(t)
	url, err := store.Save(context.Background(), "test-user", withMetadata(original))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(url, ".jpg") {
		t.Fatalf("url = %q", url)
	}
	saved, err := os.ReadFile(filepath.Join(directory, strings.TrimPrefix(url, "/media/")))
	if err != nil {
		t.Fatal(err)
	}
	// 재인코딩하지 않으므로 메타데이터 세그먼트(ICC 제외)만 빠진 원본 바이트와 같아야 합니다.
	want := append(append([]byte{}, original[:2]...), segment(0xE2, "ICC_PROFILE\x00\x01\x01display-p3")...)
	want = append(want, original[2:]...)
	if !bytes.Equal(saved, want) {
		t.Fatal("saved JPEG is not the original minus metadata")
	}
}
