package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

const (
	fusionRequestTimeout = 15 * time.Second
	fusionSmallResponse  = 64 << 10
	fusionResultLimit    = 16 << 20
	fusionAnalysesPath   = "/v1/analyses"
)

var fusionJobID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type fusionClient struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

type fusionJobResponse struct {
	ID         string  `json:"analysis_id"`
	Status     string  `json:"status"`
	ErrorCode  *string `json:"error_code"`
	ExternalID string  `json:"external_id"`
}

func (j fusionJobResponse) valid() bool {
	switch j.Status {
	case "queued", "running", "succeeded", "failed":
		return fusionJobID.MatchString(j.ID)
	default:
		return false
	}
}

func (j fusionJobResponse) publicJob() model.FusionJob {
	return model.FusionJob{ID: j.ID, Status: j.Status, ErrorCode: j.ErrorCode}
}

func (c *fusionClient) ready(ctx context.Context) error {
	return c.get(ctx, "/ready", 0, nil)
}

func (c *fusionClient) maxUploadBytes(ctx context.Context) (int64, error) {
	var capabilities struct {
		MaxUploadBytes int64 `json:"max_upload_bytes"`
	}
	err := c.get(ctx, "/v1/capabilities", fusionSmallResponse, &capabilities)
	if err != nil {
		return 0, err
	}
	if capabilities.MaxUploadBytes <= 0 {
		return 0, model.ErrFusionResponse
	}
	return capabilities.MaxUploadBytes, nil
}

func (c *fusionClient) submit(ctx context.Context, video *os.File, size int64, externalID string) (fusionJobResponse, error) {
	var job fusionJobResponse
	var framing bytes.Buffer
	form := multipart.NewWriter(&framing)
	if err := form.WriteField("external_id", externalID); err != nil {
		return job, err
	}
	// 원본 파일명은 전송하지 않습니다. 저장소에 보관된 영상은 MP4입니다.
	if _, err := form.CreateFormFile("video", "video.mp4"); err != nil {
		return job, err
	}
	prefixLength := framing.Len()
	if err := form.Close(); err != nil {
		return job, err
	}
	data := framing.Bytes()
	body := io.MultiReader(bytes.NewReader(data[:prefixLength]), io.NewSectionReader(video, 0, size), bytes.NewReader(data[prefixLength:]))
	ctx, cancel := context.WithTimeout(ctx, model.FusionUploadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+fusionAnalysesPath, body)
	if err != nil {
		return job, model.ErrFusionResponse
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.ContentLength = size + int64(len(data))
	err = c.send(req, http.StatusAccepted, fusionSmallResponse, &job)
	return job, err
}

func (c *fusionClient) job(ctx context.Context, id string) (fusionJobResponse, error) {
	var job fusionJobResponse
	err := c.get(ctx, fusionAnalysesPath+"/"+id, fusionSmallResponse, &job)
	return job, err
}

func (c *fusionClient) result(ctx context.Context, id string) (fusionResultResponse, error) {
	var result fusionResultResponse
	err := c.get(ctx, fusionAnalysesPath+"/"+id+"/result", fusionResultLimit, &result)
	return result, err
}

func (c *fusionClient) get(ctx context.Context, path string, limit int64, dest any) error {
	ctx, cancel := context.WithTimeout(ctx, fusionRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return model.ErrFusionResponse
	}
	return c.send(req, http.StatusOK, limit, dest)
}

func (c *fusionClient) send(req *http.Request, expected int, limit int64, dest any) error {
	if req.URL.Path != "/ready" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fusionRequestError(err)
	}
	defer res.Body.Close()
	if res.StatusCode != expected {
		return fusionStatusError(req.Method, req.URL.Path, res.StatusCode)
	}
	if dest == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return fusionRequestError(err)
	}
	if int64(len(raw)) > limit || json.Unmarshal(raw, dest) != nil {
		return model.ErrFusionResponse
	}
	return nil
}

func fusionRequestError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return model.ErrFusionTimeout
	}
	return model.ErrFusionUnavailable
}

func fusionStatusError(method, path string, status int) error {
	isAnalysis := method == http.MethodGet && strings.HasPrefix(path, fusionAnalysesPath+"/")
	switch {
	case status == http.StatusServiceUnavailable:
		return model.ErrFusionUnavailable
	case method == http.MethodPost && status == http.StatusBadRequest:
		return model.ErrInvalid
	case method == http.MethodPost && status == http.StatusRequestEntityTooLarge:
		return model.ErrFusionVideoLimit
	case method == http.MethodPost && status == http.StatusUnsupportedMediaType:
		return model.ErrFusionVideoFormat
	case status == http.StatusTooManyRequests:
		return model.ErrFusionQueueFull
	case isAnalysis && status == http.StatusNotFound:
		return model.ErrNotFound
	case isAnalysis && status == http.StatusConflict:
		return model.ErrFusionNotFinished
	default:
		return model.ErrFusionResponse
	}
}
