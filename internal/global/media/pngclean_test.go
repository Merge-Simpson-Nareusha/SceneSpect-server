package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func pngChunk(chunkType, data string) []byte {
	out := make([]byte, 8, 12+len(data))
	binary.BigEndian.PutUint32(out, uint32(len(data)))
	copy(out[4:], chunkType)
	out = append(out, data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
}

// withPNGMetadata는 IHDR 뒤에 메타데이터 청크를 넣고 IEND 뒤에 다른 데이터를 덧붙입니다.
func withPNGMetadata(original []byte) []byte {
	const headerEnd = 8 + 12 + 13
	var out []byte
	out = append(out, original[:headerEnd]...)
	out = append(out, pngChunk("tEXt", "Comment\x00taken at home")...)
	out = append(out, pngChunk("iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00<x:xmpmeta>GPS 37.5665</x:xmpmeta>")...)
	out = append(out, pngChunk("zTXt", "Author\x00\x00compressed")...)
	out = append(out, pngChunk("eXIf", "MM\x00*Exif-GPS")...)
	out = append(out, pngChunk("tIME", "\x07\xea\x0b\x09\x01\x02\x03")...)
	out = append(out, pngChunk("iDOT", "apple-private")...)
	out = append(out, pngChunk("sRGB", "\x00")...)
	out = append(out, original[headerEnd:]...)
	return append(out, []byte("PK\x03\x04appended zip <script>")...)
}

func TestPNGChunksRemoveMetadataLosslessly(t *testing.T) {
	images := map[string]image.Image{}
	rgba := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	gray16 := image.NewGray16(image.Rect(0, 0, 40, 30))
	paletted := image.NewPaletted(image.Rect(0, 0, 40, 30), color.Palette{color.Black, color.White, color.Transparent})
	for i := range rgba.Pix {
		rgba.Pix[i] = byte(i * 13)
	}
	for i := range gray16.Pix {
		gray16.Pix[i] = byte(i * 7)
	}
	for i := range paletted.Pix {
		paletted.Pix[i] = byte(i % 3)
	}
	images["nrgba"], images["gray16"], images["paletted"] = rgba, gray16, paletted
	for name, img := range images {
		original := testPNG(t, img)
		chunks, ok := pngChunks(withPNGMetadata(original))
		if !ok {
			t.Fatalf("%s: valid PNG rejected", name)
		}
		cleaned := bytes.Join(chunks, nil)
		for _, secret := range []string{"Comment", "xmpmeta", "GPS", "Author", "eXIf", "tIME", "iDOT", "PK\x03\x04", "script"} {
			if bytes.Contains(cleaned, []byte(secret)) {
				t.Errorf("%s: cleaned PNG still contains %q", name, secret)
			}
		}
		if !bytes.Contains(cleaned, []byte("sRGB")) {
			t.Errorf("%s: color space chunk must be kept", name)
		}
		want, _ := png.Decode(bytes.NewReader(original))
		got, err := png.Decode(bytes.NewReader(cleaned))
		if err != nil {
			t.Fatalf("%s: cleaned PNG does not decode: %v", name, err)
		}
		if !samePixels(want, got) {
			t.Errorf("%s: pixels changed", name)
		}
	}
}

func samePixels(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			r1, g1, b1, a1 := a.At(x, y).RGBA()
			r2, g2, b2, a2 := b.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false
			}
		}
	}
	return true
}

func TestPNGChunksRejectMalformed(t *testing.T) {
	valid := testPNG(t, image.NewGray(image.Rect(0, 0, 4, 4)))
	badCRC := bytes.Clone(valid)
	badCRC[8+12+13-1] ^= 0xFF // IHDR CRC
	noIDAT := append(bytes.Clone(valid[:8+12+13]), pngChunk("IEND", "")...)
	cases := map[string][]byte{
		"empty":               {},
		"jpeg":                {0xFF, 0xD8, 0xFF, 0xD9},
		"truncated":           valid[:len(valid)-6],
		"no IEND":             valid[:len(valid)-12],
		"bad CRC":             badCRC,
		"no IDAT":             noIDAT,
		"text before IHDR":    append(append(bytes.Clone(pngSignature), pngChunk("tEXt", "a\x00b")...), valid[8:]...),
		"unknown critical":    append(bytes.Clone(valid[:8+12+13]), append(pngChunk("ZZZZ", "x"), valid[8+12+13:]...)...),
		"invalid chunk type":  append(bytes.Clone(valid[:8+12+13]), append(pngChunk("a1b2", "x"), valid[8+12+13:]...)...),
		"length beyond input": append(bytes.Clone(valid[:8+12+13]), 0x7F, 0xFF, 0xFF, 0xFF, 't', 'E', 'X', 't'),
		"duplicate IHDR":      append(bytes.Clone(valid[:8+12+13]), valid[8:]...),
	}
	for name, input := range cases {
		if _, ok := pngChunks(input); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSavePNGStoresCleanedFileWithoutReencoding(t *testing.T) {
	directory := t.TempDir()
	store, err := NewStore(directory, 1<<20, 1<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.Set(1, 1, color.NRGBA{R: 200, A: 128})
	original := testPNG(t, img)
	url, err := store.Save(context.Background(), "test-user", withPNGMetadata(original))
	if err != nil || !strings.HasSuffix(url, ".png") {
		t.Fatalf("url=%q err=%v", url, err)
	}
	saved, err := os.ReadFile(filepath.Join(directory, strings.TrimPrefix(url, "/media/")))
	if err != nil {
		t.Fatal(err)
	}
	const headerEnd = 8 + 12 + 13
	want := append(append(bytes.Clone(original[:headerEnd]), pngChunk("sRGB", "\x00")...), original[headerEnd:]...)
	if !bytes.Equal(saved, want) {
		t.Fatal("saved PNG is not the original minus metadata")
	}
}
