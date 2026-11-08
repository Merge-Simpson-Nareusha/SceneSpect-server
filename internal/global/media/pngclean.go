package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
)

// # PNG 메타데이터 무손실 제거 기능
//
// 이전에는 PNG를 디코딩해 다시 인코딩했습니다. 1200만 화소 PNG 한 장에 CPU 약 2초(디코딩 0.8초,
// 인코딩 1.4초)와 디코딩 메모리 최대 96MB가 들었습니다. PNG는 "길이·종류·데이터·CRC" 청크의
// 나열이므로, 메타데이터 청크만 빼고 나머지 청크를 그대로 이어 붙이면 화소는 원본과 같습니다.
//
// 남기는 것: 필수 청크(IHDR·PLTE·IDAT·IEND)와 화면 표시에 쓰이는 청크(투명도 tRNS, 감마·색 공간
// gAMA·cHRM·sRGB·iCCP·cICP·mDCV·cLLI, sBIT, 배경색 bKGD, 해상도 pHYs).
// 지우는 것: 텍스트(tEXt·zTXt·iTXt, XMP 포함), EXIF(eXIf), 수정 시각(tIME), 애니메이션 프레임
// (acTL·fcTL·fdAT, 이전처럼 첫 이미지만 남음), 그 밖의 비공개·알 수 없는 보조 청크,
// IEND 뒤에 덧붙은 데이터.
//
// 남기는 청크는 CRC를 검증하고, 구조가 맞지 않으면(서명 불일치, IHDR로 시작하지 않음, 길이가 범위를
// 벗어남, 알 수 없는 필수 청크, IDAT 없음, IEND 없음) 거부합니다.

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// pngChunks는 제거 후 남길 바이트 구간을 원본 슬라이스로 돌려줍니다(복사하지 않습니다).
func pngChunks(input []byte) ([][]byte, bool) {
	if !bytes.HasPrefix(input, pngSignature) {
		return nil, false
	}
	kept := [][]byte{input[:len(pngSignature)]}
	sawHeader, sawData := false, false
	for position := len(pngSignature); ; {
		if position+12 > len(input) {
			return nil, false
		}
		length := int64(binary.BigEndian.Uint32(input[position:]))
		if length > 1<<31-1 || int64(position)+12+length > int64(len(input)) {
			return nil, false
		}
		end := position + 12 + int(length)
		chunkType := input[position+4 : position+8]
		if !validPNGChunkType(chunkType) || (!sawHeader && string(chunkType) != "IHDR") {
			return nil, false
		}
		keep, known := keepPNGChunk(string(chunkType))
		if !known {
			return nil, false
		}
		if keep {
			if crc32.ChecksumIEEE(input[position+4:end-4]) != binary.BigEndian.Uint32(input[end-4:]) {
				return nil, false
			}
			kept = append(kept, input[position:end])
		}
		switch string(chunkType) {
		case "IHDR":
			if sawHeader || length != 13 {
				return nil, false
			}
			sawHeader = true
		case "IDAT":
			sawData = true
		case "IEND":
			return kept, sawData
		}
		position = end
	}
}

func validPNGChunkType(chunkType []byte) bool {
	for _, c := range chunkType {
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}

// keepPNGChunk는 청크를 남길지 알려 줍니다. known이 false면 해석할 수 없는 필수 청크입니다.
func keepPNGChunk(chunkType string) (keep, known bool) {
	switch chunkType {
	case "IHDR", "PLTE", "IDAT", "IEND",
		"tRNS", "gAMA", "cHRM", "sRGB", "iCCP", "cICP", "mDCV", "cLLI", "sBIT", "bKGD", "pHYs":
		return true, true
	}
	// 첫 글자가 대문자인 청크는 필수 청크라서, 모르는 청크를 빼면 이미지가 깨질 수 있습니다.
	if chunkType[0] >= 'A' && chunkType[0] <= 'Z' {
		return false, false
	}
	return false, true
}
