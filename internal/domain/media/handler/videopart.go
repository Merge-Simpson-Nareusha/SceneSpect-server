package handler

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime"
	"path/filepath"
	"strings"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
)

var (
	errMalformedMultipart = errors.New("malformed multipart body")
	errNoVideoFilePart    = errors.New("multipart body has no file part")
)

const (
	maxMultipartPreambleBytes = 64 << 10
	maxPartHeaderBytes        = 64 << 10
)

// # 영상 multipart 본문 스트리밍 해석 기능
//
// mime/multipart.Reader는 내부 버퍼가 4KB로 고정되어, 1GB 영상이면 경계 검색·함수 호출·복사가
// 26만 번씩 반복되고 bufio.Writer로 한 번 더 복사됩니다. 영상 업로드는 "file" 파트 하나만 받으므로
// 1MB 읽기 버퍼에서 경계를 직접 찾고, 버퍼 내용을 복사 없이 그대로 파일에 씁니다.
// 큰 메모리 할당은 페이지 단위로 시작하므로 읽기 버퍼 맨 앞은 4KB 정렬되어 있고, O_DIRECT 저장소가
// 이 버퍼에서 바로 디스크로 씁니다(media.directFile).
// 경계 판정 규칙(공백·CR·LF 또는 "--"가 뒤따라야 경계로 인정, 첫 경계가 LF로 끝나면 LF 모드)은
// mime/multipart와 같습니다.
type videoPart struct {
	reader    *bufio.Reader
	delimiter []byte // "\r\n--boundary" (LF 모드면 "\n--boundary")
	fileName  string
}

// readVideoPart는 프리앰블과 첫 파트 헤더를 읽고, 그 파트가 "file" 파일 파트인지 확인합니다.
// 반환된 videoPart의 WriteTo가 파일 내용을 쓰고, 그 뒤에 다른 파트가 없는지까지 검증합니다.
func readVideoPart(reader *bufio.Reader, boundary string) (*videoPart, error) {
	dashBoundary := "--" + boundary
	newline := "\r\n"
	for consumed := 0; ; {
		line, err := reader.ReadSlice('\n')
		consumed += len(line)
		if consumed > maxMultipartPreambleBytes {
			return nil, errMalformedMultipart
		}
		rest, isBoundary := bytes.CutPrefix(line, []byte(dashBoundary))
		if isBoundary {
			if final, ok := bytes.CutPrefix(rest, []byte("--")); ok {
				if final = skipLinearWhitespace(final); len(final) == 0 || string(final) == "\r\n" || string(final) == "\n" {
					return nil, errNoVideoFilePart
				}
			}
			switch string(skipLinearWhitespace(rest)) {
			case "\n":
				newline = "\n"
				fallthrough
			case "\r\n":
				return readVideoPartHeader(reader, newline+dashBoundary)
			}
		}
		if err != nil {
			return nil, multipartReadError(err)
		}
	}
}

func readVideoPartHeader(reader *bufio.Reader, delimiter string) (*videoPart, error) {
	var disposition string
	for consumed := 0; ; {
		line, err := reader.ReadSlice('\n')
		if err != nil {
			return nil, multipartReadError(err)
		}
		if consumed += len(line); consumed > maxPartHeaderBytes {
			return nil, errMalformedMultipart
		}
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 {
			break
		}
		key, value, ok := bytes.Cut(line, []byte(":"))
		// 접힌(이어지는) 헤더 줄과 이름 없는 헤더는 거부합니다.
		if !ok || len(key) == 0 || key[0] == ' ' || key[0] == '\t' {
			return nil, errMalformedMultipart
		}
		switch strings.ToLower(string(bytes.TrimSpace(key))) {
		case "content-disposition":
			disposition = string(bytes.TrimSpace(value))
		case "content-transfer-encoding":
			// mime/multipart는 quoted-printable 본문을 디코딩해 주지만, 영상 업로드에는 쓰이지 않습니다.
			if !strings.EqualFold(string(bytes.TrimSpace(value)), "binary") {
				return nil, errMalformedMultipart
			}
		}
	}
	kind, params, err := mime.ParseMediaType(disposition)
	if err != nil || kind != "form-data" || params["name"] != "file" || params["filename"] == "" {
		return nil, errNoVideoFilePart
	}
	return &videoPart{reader: reader, delimiter: []byte(delimiter), fileName: filepath.Base(params["filename"])}, nil
}

// WriteTo는 파일 파트 내용을 writer에 쓰고, 닫는 경계("--boundary--")까지 확인합니다.
// writer에 넘기는 슬라이스는 읽기 버퍼를 그대로 가리키므로 writer는 이를 보관하면 안 됩니다.
func (p *videoPart) WriteTo(writer io.Writer) (int64, error) {
	var total int64
	emit := func(data []byte) error {
		if len(data) == 0 {
			return nil
		}
		n, err := writer.Write(data)
		total += int64(n)
		_, _ = p.reader.Discard(n)
		return err
	}
	// mime/multipart와 같이 본문이 줄바꿈 없이 "--boundary"로 바로 시작하면 빈 파트로 봅니다.
	dashBoundary := p.delimiter[len(p.newline()):]
	if buffer, readErr := p.reader.Peek(p.reader.Size()); bytes.HasPrefix(buffer, dashBoundary) &&
		matchAfterDelimiter(buffer[len(dashBoundary):], readErr != nil) == 1 {
		_, _ = p.reader.Discard(len(dashBoundary))
		return 0, p.expectClose()
	}
	for {
		// 버퍼가 가득 찰 때까지 읽어 한 번에 크게 처리합니다.
		buffer, readErr := p.reader.Peek(p.reader.Size())
		end, found := p.findDelimiter(buffer, readErr != nil)
		if !found && readErr == nil {
			// 끝이 아니면 4KB 배수만 넘깁니다. 남은 자투리는 다음 Peek 때 버퍼 맨 앞(4KB 정렬된 주소)으로
			// 옮겨지므로, 다음 조각도 주소·길이가 정렬된 채로 넘어가 저장소가 복사 없이 디스크에 씁니다.
			if aligned := end &^ (media.VideoWriteAlignment - 1); aligned > 0 {
				end = aligned
			}
		}
		if err := emit(buffer[:end]); err != nil {
			return total, err
		}
		if found {
			_, _ = p.reader.Discard(len(p.delimiter))
			return total, p.expectClose()
		}
		if readErr != nil {
			return total, multipartReadError(readErr)
		}
	}
}

// findDelimiter는 경계 위치를 찾습니다. 찾지 못하면 경계 일부일 수 있는 끝부분을 남기고
// 안전하게 쓸 수 있는 길이를 돌려줍니다.
func (p *videoPart) findDelimiter(buffer []byte, atEOF bool) (int, bool) {
	for from := 0; ; {
		index := bytes.Index(buffer[from:], p.delimiter)
		if index < 0 {
			if atEOF {
				return len(buffer), false
			}
			return max(from, len(buffer)-len(p.delimiter)+1), false
		}
		index += from
		switch matchAfterDelimiter(buffer[index+len(p.delimiter):], atEOF) {
		case 1:
			return index, true
		case 0:
			// 경계인지 판단하려면 데이터가 더 필요합니다. 그 앞까지만 씁니다.
			return index, false
		}
		from = index + 1
	}
}

// matchAfterDelimiter는 mime/multipart의 matchAfterPrefix와 같은 규칙입니다.
// 1이면 경계, -1이면 본문 데이터, 0이면 판단할 데이터가 부족합니다.
func matchAfterDelimiter(rest []byte, atEOF bool) int {
	if len(rest) == 0 {
		if atEOF {
			return 1
		}
		return 0
	}
	switch rest[0] {
	case ' ', '\t', '\r', '\n':
		return 1
	case '-':
		if len(rest) == 1 {
			if atEOF {
				return -1
			}
			return 0
		}
		if rest[1] == '-' {
			return 1
		}
	}
	return -1
}

// expectClose는 파일 파트 뒤가 닫는 경계("--")인지 확인합니다. 다른 파트가 이어지면 거부합니다.
// 기존 구현(mime/multipart + errors.Is(err, io.EOF))과 같이, 줄바꿈 없이 본문이 끝나면 받아들입니다.
func (p *videoPart) expectClose() error {
	line, err := p.reader.ReadSlice('\n')
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return multipartReadError(err)
	}
	rest, ok := bytes.CutPrefix(line, []byte("--"))
	if !ok || string(skipLinearWhitespace(rest)) != p.newline() {
		return errMalformedMultipart
	}
	return nil
}

// newline은 첫 경계 줄에서 정한 줄바꿈("\r\n" 또는 LF 모드의 "\n")입니다.
func (p *videoPart) newline() string {
	if p.delimiter[0] == '\n' {
		return "\n"
	}
	return "\r\n"
}

func skipLinearWhitespace(value []byte) []byte {
	return bytes.TrimLeft(value, " \t")
}

func multipartReadError(err error) error {
	switch {
	case errors.Is(err, io.EOF):
		return io.ErrUnexpectedEOF
	case errors.Is(err, bufio.ErrBufferFull):
		return errMalformedMultipart
	}
	return err
}
