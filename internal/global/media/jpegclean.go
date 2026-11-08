package media

import "bytes"

// # JPEG 메타데이터 무손실 제거 기능
//
// 이전에는 EXIF(촬영 위치 등)를 지우려고 JPEG를 디코딩한 뒤 품질 90으로 다시 인코딩했습니다.
// 1200만 화소 사진 한 장에 CPU 약 1초, 디코딩 메모리 36MB가 들고 화질도 한 번 더 손실됩니다.
// JPEG는 마커로 구분된 세그먼트의 나열이므로, 메타데이터 세그먼트만 빼고 나머지 바이트를 그대로
// 이어 붙이면 화소는 원본과 완전히 같고 처리 비용은 파일을 한 번 훑는 수준입니다.
//
// 남기는 것: 화소 복원에 필요한 세그먼트(SOF·DHT·DQT·SOS·DRI 등과 압축 데이터), 썸네일 없는 JFIF(APP0),
// 색 프로필 ICC(APP2), CMYK 색 변환 정보 Adobe(APP14).
// 지우는 것: EXIF·XMP(APP1), IPTC(APP13), MPF·FlashPix 등 나머지 APPn, 주석(COM),
// 그리고 EOI 뒤에 덧붙은 데이터(보조 이미지, 다른 파일을 숨겨 넣은 폴리글롯 등).
//
// 구조가 맞지 않으면(SOI로 시작하지 않음, 길이가 범위를 벗어남, SOF 없이 SOS, EOI 없음) 거부합니다.

const (
	jpegSOI = 0xD8
	jpegEOI = 0xD9
	jpegSOS = 0xDA
	jpegDHT = 0xC4
	jpegJPG = 0xC8
	jpegDAC = 0xCC
	jpegCOM = 0xFE
)

// jpegSegments는 제거 후 남길 바이트 구간을 원본 슬라이스로 돌려줍니다(복사하지 않습니다).
func jpegSegments(input []byte) ([][]byte, bool) {
	if len(input) < 4 || input[0] != 0xFF || input[1] != jpegSOI {
		return nil, false
	}
	kept := [][]byte{input[:2]}
	sawFrame := false
	for position := 2; ; {
		if position >= len(input) || input[position] != 0xFF {
			return nil, false
		}
		// 마커 앞의 0xFF 채움 바이트는 건너뜁니다.
		for position < len(input) && input[position] == 0xFF {
			position++
		}
		if position >= len(input) {
			return nil, false
		}
		marker := input[position]
		start := position - 1 // 마지막 0xFF부터 마커까지
		position++
		switch {
		case marker == jpegEOI:
			return append(kept, input[start:position]), sawFrame
		case marker == 0x00 || marker == jpegSOI || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7):
			// 스캔 밖의 RST·TEM·중첩 SOI는 올바른 JPEG에 나오지 않습니다.
			return nil, false
		}
		if position+2 > len(input) {
			return nil, false
		}
		length := int(input[position])<<8 | int(input[position+1])
		end := position + length
		if length < 2 || end > len(input) {
			return nil, false
		}
		if keepJPEGSegment(marker, input[position+2:end]) {
			kept = append(kept, input[start:end])
		}
		position = end
		if isJPEGFrameMarker(marker) {
			sawFrame = true
		}
		if marker == jpegSOS {
			if !sawFrame {
				return nil, false
			}
			scanEnd, ok := jpegScanEnd(input, position)
			if !ok {
				return nil, false
			}
			kept = append(kept, input[position:scanEnd])
			position = scanEnd
		}
	}
}

// jpegScanEnd는 압축 데이터 뒤의 다음 마커 위치를 찾습니다. 데이터 안의 0xFF00(바이트 스터핑)과
// RST 마커는 압축 데이터의 일부입니다.
func jpegScanEnd(input []byte, position int) (int, bool) {
	for {
		index := bytes.IndexByte(input[position:], 0xFF)
		if index < 0 || position+index+1 >= len(input) {
			return 0, false
		}
		position += index
		next := input[position+1]
		if next == 0x00 || (next >= 0xD0 && next <= 0xD7) {
			position += 2
			continue
		}
		return position, true
	}
}

func isJPEGFrameMarker(marker byte) bool {
	return marker >= 0xC0 && marker <= 0xCF && marker != jpegDHT && marker != jpegJPG && marker != jpegDAC
}

func keepJPEGSegment(marker byte, data []byte) bool {
	switch {
	case marker == 0xE0:
		// JFIF 썸네일은 원본(자르기 전) 모습을 담을 수 있으므로 썸네일이 없는 기본 형태(14바이트)만 남깁니다.
		return len(data) == 14 && bytes.HasPrefix(data, []byte("JFIF\x00"))
	case marker == 0xE2:
		return bytes.HasPrefix(data, []byte("ICC_PROFILE\x00"))
	case marker == 0xEE:
		return bytes.HasPrefix(data, []byte("Adobe"))
	case marker >= 0xE0 && marker <= 0xEF, marker == jpegCOM:
		return false
	}
	return true
}
