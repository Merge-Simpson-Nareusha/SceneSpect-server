package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

type fusionProjectRepository interface {
	Get(context.Context, string, string) (model.Project, error)
	Version(context.Context, string, string) (model.ProjectVersion, error)
}

type FusionAnalysisService struct {
	repository fusionProjectRepository
	openVideo  func(string) (*os.File, error)
	client     fusionClient
}

func NewFusionAnalysisService(repository fusionProjectRepository, openVideo func(string) (*os.File, error),
	baseURL, apiKey string, uploadTimeout time.Duration, preflight FusionPreflight) *FusionAnalysisService {
	return &FusionAnalysisService{
		repository: repository,
		openVideo:  openVideo,
		client: fusionClient{
			baseURL:       baseURL,
			apiKey:        apiKey,
			uploadTimeout: uploadTimeout,
			preflight:     preflight,
			http: &http.Client{
				// 인증 정보와 영상 파일을 설정한 Fusion 주소에만 전송합니다.
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			},
		},
	}
}

func (s *FusionAnalysisService) StartTimeout() time.Duration {
	// 준비 상태와 용량 확인은 각각 독립적인 재시도 예산을 사용합니다.
	return s.client.uploadTimeout + 2*s.client.preflight.budget()
}

func (s *FusionAnalysisService) Start(ctx context.Context, userID, projectID, versionID string, options model.FusionOptions) (model.FusionJob, error) {
	version, err := s.videoVersion(ctx, userID, projectID, versionID, true)
	if err != nil {
		return model.FusionJob{}, err
	}
	file, err := s.openVideo(version.VideoURL)
	if errors.Is(err, os.ErrNotExist) {
		return model.FusionJob{}, model.ErrNotFound
	}
	if err != nil {
		return model.FusionJob{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return model.FusionJob{}, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return model.FusionJob{}, model.ErrInvalid
	}
	transferID := uuid.NewString()
	if err := s.client.ready(ctx, transferID); err != nil {
		return model.FusionJob{}, &model.FusionStartError{Stage: model.FusionStageReady, Err: err}
	}
	maxUploadBytes, err := s.client.maxUploadBytes(ctx, transferID)
	if err != nil {
		return model.FusionJob{}, &model.FusionStartError{Stage: model.FusionStageCapabilities, Err: err}
	}
	if info.Size() > maxUploadBytes {
		return model.FusionJob{}, model.ErrFusionVideoLimit
	}
	externalID := fusionExternalID(version)
	job, err := s.client.submit(ctx, file, info.Size(), externalID, options, transferID)
	if err != nil {
		return model.FusionJob{}, &model.FusionStartError{Stage: model.FusionStageUpload, Err: err}
	}
	if !job.valid() || job.ExternalID != externalID {
		return model.FusionJob{}, &model.FusionStartError{Stage: model.FusionStageUpload, Err: model.ErrFusionResponse}
	}
	return job.publicJob(), nil
}

func (s *FusionAnalysisService) Status(ctx context.Context, userID, projectID, versionID, id string) (model.FusionJob, error) {
	job, err := s.versionJob(ctx, userID, projectID, versionID, id)
	return job.publicJob(), err
}

func (s *FusionAnalysisService) Result(ctx context.Context, userID, projectID, versionID, id string) (model.FusionResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	job, err := s.versionJob(ctx, userID, projectID, versionID, id)
	if err != nil {
		return model.FusionResult{}, err
	}
	if job.Status != "succeeded" {
		return model.FusionResult{}, model.ErrFusionNotFinished
	}
	result, err := s.client.result(ctx, job.ID)
	if err != nil {
		return model.FusionResult{}, err
	}
	return result.toSceneSpect()
}

func (s *FusionAnalysisService) versionJob(ctx context.Context, userID, projectID, versionID, id string) (fusionJobResponse, error) {
	if !fusionJobID.MatchString(id) {
		return fusionJobResponse{}, model.ErrNotFound
	}
	version, err := s.videoVersion(ctx, userID, projectID, versionID, false)
	if err != nil {
		return fusionJobResponse{}, err
	}
	job, err := s.client.job(ctx, id)
	if err != nil {
		return fusionJobResponse{}, err
	}
	if !job.valid() || job.ID != id {
		return fusionJobResponse{}, model.ErrFusionResponse
	}
	if job.ExternalID != fusionExternalID(version) {
		return fusionJobResponse{}, model.ErrNotFound
	}
	return job, nil
}

func (s *FusionAnalysisService) videoVersion(ctx context.Context, userID, projectID, versionID string, edit bool) (model.ProjectVersion, error) {
	if !validUUID(projectID) || !validUUID(versionID) {
		return model.ProjectVersion{}, model.ErrNotFound
	}
	project, err := s.repository.Get(ctx, userID, projectID)
	if err != nil {
		return model.ProjectVersion{}, err
	}
	if edit && project.AccessLevel != model.EditorAccess && project.AccessLevel != model.ManagerAccess {
		return model.ProjectVersion{}, model.ErrForbidden
	}
	return s.repository.Version(ctx, projectID, versionID)
}

func fusionExternalID(version model.ProjectVersion) string {
	return version.ProjectID + ":" + version.ID
}
