package response

import (
	"bufio"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/gin-gonic/gin/render"
)

// # 오류 HTTP 상태 코드 변환 기능
func StatusFor(err error) int {
	switch {
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrCode):
		return http.StatusBadRequest
	case errors.Is(err, ErrConflict):
		return http.StatusConflict
	case errors.Is(err, ErrTerms):
		return http.StatusUnprocessableEntity
	case errors.Is(err, ErrState):
		return http.StatusGone
	case errors.Is(err, ErrRateLimit):
		return http.StatusTooManyRequests
	case errors.Is(err, ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

// MaxJSONBodyBytes는 JSON 요청 본문의 상한입니다. 가장 긴 입력(팀 가이드라인 8000자 등)도
// 수십 KB 수준이므로 1MB면 충분하며, json.Decoder가 거대한 본문을 통째로 메모리에 올리는 것을 막습니다.
const MaxJSONBodyBytes = 1 << 20

// # 요청 JSON 바인딩 기능
func BindJSON(c *gin.Context, destination any) bool {
	return BindJSONWithLimit(c, destination, MaxJSONBodyBytes)
}

// BindJSONWithLimit는 분석 결과처럼 일반 상한보다 큰 본문을 받는 요청에 씁니다.
func BindJSONWithLimit(c *gin.Context, destination any, limit int64) bool {
	if c.Request.ContentLength > limit {
		RespondError(c, http.StatusRequestEntityTooLarge, ErrInvalid)
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	// 첫 값 뒤의 공백까지 읽어 길이 미지정 본문에도 같은 상한을 적용합니다.
	err := jsonv2.UnmarshalRead(c.Request.Body, destination, json.DefaultOptionsV1(), jsontext.AllowDuplicateNames(false))
	if err != nil {
		status := http.StatusBadRequest
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			status = http.StatusRequestEntityTooLarge
		}
		RespondError(c, status, ErrInvalid)
		return false
	}
	if binding.Validator != nil && binding.Validator.ValidateStruct(destination) != nil {
		RespondError(c, http.StatusBadRequest, ErrInvalid)
		return false
	}
	return true
}

// StreamJSON은 큰 목록 응답을 인코딩하면서 써서 응답 전체 크기의 별도 버퍼를 피합니다.
func StreamJSON(c *gin.Context, status int, value any) {
	c.Render(status, streamingJSON{value: value})
}

type streamingJSON struct{ value any }

var jsonWriters = sync.Pool{New: func() any { return bufio.NewWriterSize(nil, 32<<10) }}

func (r streamingJSON) Render(w http.ResponseWriter) error {
	r.WriteContentType(w)
	writer := jsonWriters.Get().(*bufio.Writer)
	writer.Reset(w)
	defer func() {
		// 인코딩이나 전송에 실패해도 요청 참조와 미전송 데이터는 다음 응답으로 넘기지 않습니다.
		writer.Reset(nil)
		jsonWriters.Put(writer)
	}()
	if err := jsonv2.MarshalWrite(writer, r.value, json.DefaultOptionsV1()); err != nil {
		return err
	}
	return writer.Flush()
}

func (streamingJSON) WriteContentType(w http.ResponseWriter) {
	render.JSON{}.WriteContentType(w)
}

// # 오류 응답 반환 기능
func RespondError(c *gin.Context, status int, err error) {
	message := err.Error()
	if status >= http.StatusInternalServerError {
		message = "서버 오류가 발생했습니다"
	}
	c.JSON(status, gin.H{"error": message})
}

// # 인증 오류 응답 기능
func Unauthorized(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": ErrUnauthorized.Error()})
}

// # 권한 오류 응답 기능
func Forbidden(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "접근 권한이 없습니다"})
}
