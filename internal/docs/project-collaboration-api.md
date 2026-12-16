# SceneSpect 영상 버전·이슈·댓글 API

2026년 12월 4일(KST). 운영 Swagger와 main의 ef60064 구현을 기준으로 작성했습니다.

## 기본 주소와 인증

문서의 기본 주소는 https://sspect.jylabs.dev 입니다. 프론트에서 프록시 주소와 접두사를 사용하는 경우 기존 API 기본 주소 뒤에 아래 경로를 연결합니다. 모든 요청에는 로그인으로 발급받은 Authorization Bearer 액세스 토큰이 필요합니다. 식별자는 UUID입니다.

미디어 업로드 응답의 url은 프로젝트·버전 저장 요청에 그대로 전달합니다. 재생용 절대 주소 변환은 화면 표시 시 적용합니다. 서명 쿼리를 보존해야 하며 만료된 재생 URL은 프로젝트·영상 버전을 다시 조회해 갱신합니다.

## 1. 영상 버전 목록과 이전 영상 보기

| 메서드 | 경로 | 성공 응답 |
| --- | --- | --- |
| GET | /api/v1/projects/{projectId}/versions | 200, versions 배열 |
| GET | /api/v1/projects/{projectId}/versions/{versionId} | 200, version 객체 |
| POST | /api/v1/projects/{projectId}/versions | 201, 새 version 객체 |
| PUT | /api/v1/projects/{projectId}/versions/current | 204, 본문 없음 |

### 목록·단건 조회

요청 본문 없이 GET합니다. 목록은 버전 번호 내림차순입니다.

단건 응답 예시는 다음과 같습니다.

```json
{
  "version": {
    "id": "550e8400-e29b-41d4-a716-446655440030",
    "projectId": "550e8400-e29b-41d4-a716-446655440020",
    "versionNumber": 1,
    "fileName": "first.mp4",
    "videoUrl": "/media/550e8400-e29b-41d4-a716-446655440032.mp4?expires=1799999999&signature=example",
    "isCurrent": false,
    "analysisStatus": "NOT_CONFIGURED",
    "createdBy": "550e8400-e29b-41d4-a716-446655440000",
    "createdAt": "2026-12-04T00:00:00Z"
  }
}
```

목록은 같은 구조의 객체들을 versions 배열에 담습니다. videoUrl 예시의 서명은 설명용이며 실행 가능한 값은 실제 응답을 사용합니다.

### 팀원별 버전 열람

`TEAM` 프로젝트에서는 모든 팀원이, `SELECTED` 프로젝트에서는 팀장·부팀장과 접근 권한을 받은 팀원이 버전 목록과 상세 정보를 조회할 수 있습니다. `VIEWER`도 열람할 수 있습니다. 프로젝트 접근 권한을 잃으면 이후 목록·상세 요청은 `404`를 반환합니다.

1. 목록에서 보고 싶은 버전의 `id`를 선택하고 `GET /api/v1/projects/{projectId}/versions/{versionId}`를 호출합니다.
2. 응답의 `version.videoUrl`로 영상을 재생하고, 같은 `version.id`로 이슈·체크리스트·AI 분석 결과를 조회합니다.
3. 선택한 버전은 화면에서만 관리합니다. 예를 들어 팀 대표 영상이 2번일 때 한 팀원이 1번을 열어도 2번의 `isCurrent`는 계속 `true`입니다.

개인별 열람 시에는 `PUT /api/v1/projects/{projectId}/versions/current`를 호출하지 않습니다. 이 요청은 팀 전체의 대표 영상을 변경합니다.

### 새 버전 추가

먼저 `POST /api/v1/media/videos?projectId={projectId}`에 multipart/form-data의 file로 MP4를 업로드합니다. 분할 업로드는 시작 요청의 JSON 본문에 `projectId`를 보냅니다. 응답의 url과 fileName을 아래 요청에 전달합니다.

```json
{
  "videoUrl": "/media/550e8400-e29b-41d4-a716-446655440033.mp4?expires=1799999999&signature=example&subject=550e8400-e29b-41d4-a716-446655440000",
  "fileName": "second.mp4"
}
```

201 응답은 위 단건 응답과 같은 version 객체입니다. 새 UUID와 증가한 versionNumber가 발급되고 isCurrent는 true입니다. 이전 영상 버전과 이슈·댓글·체크리스트는 보존됩니다. 프로젝트 videoUrl도 새 버전으로 바뀝니다. 작성 권한은 팀장·부팀장 또는 프로젝트 EDITOR에게 있습니다.

### 대표 영상 버전 변경

PUT /api/v1/projects/{projectId}/versions/current에 다음 본문을 보냅니다.

```json
{
  "versionId": "550e8400-e29b-41d4-a716-446655440030"
}
```

성공하면 204입니다. 목록과 프로젝트를 다시 조회해 isCurrent와 videoUrl을 갱신합니다. 다른 프로젝트의 버전은 지정할 수 없습니다. 이 요청에도 프로젝트 편집 권한이 필요합니다.

## 2. 이슈

| 메서드 | 경로 | 요청·응답 |
| --- | --- | --- |
| GET | /api/v1/projects/{projectId}/issues | 200, issues 배열. versionId와 status 쿼리로 필터링 |
| GET | /api/v1/projects/{projectId}/versions/{versionId}/issues | 200, 해당 버전의 issues 배열 |
| POST | /api/v1/projects/{projectId}/versions/{versionId}/issues | 아래 생성 본문, 201 및 issue 객체 |
| GET | /api/v1/projects/{projectId}/issues/{issueId} | 200 및 issue 객체 |
| PATCH | /api/v1/projects/{projectId}/issues/{issueId} | 변경할 필드만 전송, 200 및 issue 객체 |
| DELETE | /api/v1/projects/{projectId}/issues/{issueId} | 204, 본문 없음 |

### 생성 요청

```json
{
  "title": "효과음 크기 조정",
  "description": "이 구간의 효과음을 줄여 주세요.",
  "startMs": 1000,
  "endMs": 2500,
  "position": { "x": 0.25, "y": 0.6 }
}
```

title은 필수이며 1~200자입니다. description은 최대 8000자입니다. 시각은 밀리초 단위이며 startMs와 endMs는 선택입니다. 한 시점만 표시하려면 startMs만 보냅니다. 구간 끝은 시작 이상이어야 합니다. 현재 구현은 시각을 최대 7일 범위까지 받습니다.

`position`은 실제 영상 영역 기준의 상대 좌표입니다. 왼쪽 위가 `(0, 0)`, 오른쪽 아래가 `(1, 1)`이며, 지정할 때는 두 축을 모두 0 이상 1 이하의 숫자로 보내야 합니다. 등록, 목록, 개별 조회와 수정 응답에 `position`을 포함합니다. 일반 이슈는 등록 시 `position`을 생략할 수 있으며 응답은 `position: null`입니다.

### 생성·단건·수정 응답

```json
{
  "issue": {
    "id": "550e8400-e29b-41d4-a716-446655440040",
    "projectId": "550e8400-e29b-41d4-a716-446655440020",
    "versionId": "550e8400-e29b-41d4-a716-446655440030",
    "title": "효과음 크기 조정",
    "description": "이 구간의 효과음을 줄여 주세요.",
    "status": "OPEN",
    "startMs": 1000,
    "endMs": 2500,
    "position": { "x": 0.25, "y": 0.6 },
    "createdBy": "550e8400-e29b-41d4-a716-446655440000",
    "authorNickname": "테스트 작성자",
    "resolvedBy": null,
    "resolvedAt": null,
    "commentCount": 0,
    "createdAt": "2026-12-04T00:00:00Z",
    "updatedAt": "2026-12-04T00:00:00Z"
  }
}
```

목록은 같은 객체들을 issues 배열에 담고 결과가 없으면 빈 배열입니다. 댓글 본문은 별도 댓글 조회 API를 사용합니다.

### 수정 요청 예시

```json
{
  "title": "효과음 수정 완료",
  "status": "RESOLVED"
}
```

상태는 OPEN 또는 RESOLVED입니다. 해결 처리하면 resolvedBy와 resolvedAt이 기록되고 OPEN으로 되돌리면 초기화됩니다. 구간을 지우려면 startMs와 endMs에 null을 보냅니다. `position`을 생략하면 기존 좌표를 유지하며, `"position": null`을 보내면 좌표를 지웁니다.

## 3. 댓글

| 메서드 | 경로 | 요청·응답 |
| --- | --- | --- |
| GET | /api/v1/projects/{projectId}/issues/{issueId}/comments | 200, comments 배열 |
| POST | /api/v1/projects/{projectId}/issues/{issueId}/comments | body 필수, 201 및 comment 객체 |
| PATCH | /api/v1/projects/{projectId}/issues/{issueId}/comments/{commentId} | body 필수, 200 및 comment 객체 |
| DELETE | /api/v1/projects/{projectId}/issues/{issueId}/comments/{commentId} | 204, 본문 없음 |

작성·수정 요청은 다음과 같습니다.

```json
{
  "body": "수정본에서 확인했습니다."
}
```

body는 1~4000자이며 앞뒤 공백을 제거합니다. 성공 응답은 다음과 같습니다.

```json
{
  "comment": {
    "id": "550e8400-e29b-41d4-a716-446655440050",
    "issueId": "550e8400-e29b-41d4-a716-446655440040",
    "body": "수정본에서 확인했습니다.",
    "createdBy": "550e8400-e29b-41d4-a716-446655440000",
    "authorNickname": "테스트 작성자",
    "createdAt": "2026-12-04T00:00:00Z",
    "updatedAt": "2026-12-04T00:00:00Z"
  }
}
```

목록은 같은 객체들을 `comments` 배열에 담으며 작성 시각 오름차순입니다. 댓글이 없는 이슈의 응답은 `{"comments":[]}`입니다.

이슈·댓글 목록은 각각 하나의 `application/json` 문서로 응답합니다. 서버는 JSON을 인코딩하면서 전송하므로 큰 응답에는 `Content-Length` 헤더가 생략될 수 있습니다. 클라이언트에서 `response.json()`처럼 응답 본문을 JSON으로 읽습니다.

## 4. 권한과 오류

프로젝트 조회 권한이 있는 팀원은 이슈·댓글을 조회하고 작성할 수 있습니다. 이슈 수정은 작성자·EDITOR·MANAGER, 이슈 삭제는 작성자·MANAGER가 할 수 있습니다. 댓글 수정은 작성자만, 삭제는 작성자·MANAGER가 할 수 있습니다. 팀장과 부팀장은 MANAGER로 처리됩니다.

일반적인 오류는 400 입력 오류, 401 로그인 필요, 403 작업 권한 부족, 404 대상 없음 또는 접근 불가입니다. 이슈 삭제 시 하위 댓글도 함께 삭제됩니다.

## 5. 프론트 연동 순서

1. 버전 목록을 조회하고 선택한 versionId의 영상과 이슈를 불러옵니다.
2. 화면의 초 단위 재생 시각에 1000을 곱해 startMs로 전달합니다.
3. 새 버전을 추가하면 새 versionId로 영상·이슈·체크리스트를 조회합니다.
4. 이전 버전을 선택하면 이전 versionId의 데이터를 조회합니다. 현재 버전을 바꿀 목적일 때만 PUT versions/current를 호출합니다.
5. 서버가 반환한 UUID를 화면 식별자로 사용하고 댓글은 comments API로 불러옵니다.
6. 이슈·댓글 저장 요청이 성공한 뒤 화면 상태를 갱신합니다. 새로고침 시 서버에서 다시 조회합니다.
