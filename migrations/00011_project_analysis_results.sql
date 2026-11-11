-- +goose Up
-- Fusion payload v1.0을 영상 버전별 분석 결과와 검토 대상 이벤트로 나눠 저장합니다.
-- payload의 event_id(E0001 등)는 재분석마다 다시 매겨지므로 서비스가 부여한 id로 관리합니다.
-- 이전 형식(project_versions.analysis_result)은 필드가 달라 옮기지 않고 컬럼도 남겨 둡니다.
CREATE TABLE project_analysis_results (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version_id UUID NOT NULL REFERENCES project_versions(id) ON DELETE CASCADE,
    schema_version VARCHAR(10) NOT NULL,
    settings JSONB NOT NULL CHECK (jsonb_typeof(settings) = 'object'),
    shots JSONB NOT NULL CHECK (jsonb_typeof(shots) = 'array'),
    is_current BOOLEAN NOT NULL DEFAULT true,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX project_analysis_results_one_current_idx
    ON project_analysis_results(version_id) WHERE is_current;
CREATE INDEX project_analysis_results_version_created_idx
    ON project_analysis_results(version_id, created_at DESC);
CREATE INDEX project_analysis_results_project_current_idx
    ON project_analysis_results(project_id) WHERE is_current;

CREATE TABLE project_analysis_events (
    id UUID PRIMARY KEY,
    analysis_id UUID NOT NULL REFERENCES project_analysis_results(id) ON DELETE CASCADE,
    source_event_id VARCHAR(100) NOT NULL,
    shot_id VARCHAR(100) NOT NULL,
    label VARCHAR(100) NOT NULL,
    start_ms BIGINT NOT NULL CHECK (start_ms >= 0),
    end_ms BIGINT NOT NULL CHECK (end_ms > start_ms),
    visual_score DOUBLE PRECISION CHECK (visual_score BETWEEN 0 AND 1),
    threshold DOUBLE PRECISION NOT NULL CHECK (threshold BETWEEN 0 AND 1),
    evidence_status VARCHAR(40) NOT NULL,
    audio_events JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(audio_events) = 'array'),
    transcript JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(transcript) = 'array'),
    review_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (review_status IN ('pending', 'confirmed', 'dismissed')),
    review_note TEXT NOT NULL DEFAULT '',
    reviewed_by UUID REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (analysis_id, source_event_id)
);
CREATE INDEX project_analysis_events_analysis_start_idx
    ON project_analysis_events(analysis_id, start_ms);

-- +goose Down
DROP TABLE project_analysis_events;
DROP TABLE project_analysis_results;
