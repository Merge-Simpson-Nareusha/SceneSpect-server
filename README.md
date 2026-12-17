# SceneSpect API 서버

영상 검수 협업 서비스 SceneSpect의 Go·Gin 기반 API 서버입니다. 계정과 팀, 프로젝트와 영상 버전을 관리하고, 영상 분석 및 검수 결과를 제공합니다. PostgreSQL은 영속 데이터를, Redis는 가입·인증·OAuth의 임시 상태를 저장합니다.

## 목차

- [주요 기능](#주요-기능)
- [로컬 실행](#로컬-실행)
- [주요 API](#주요-api)
- [계정 및 OAuth 설정](#계정-및-oauth-설정)
- [이미지·영상 저장](#이미지영상-저장)
- [영상 분석 결과](#영상-분석-결과)
- [패키지 구조](#패키지-구조)
- [운영 점검](#운영-점검)
- [검증](#검증)

## 주요 기능

- **계정과 인증**: 이메일 가입·로그인, 비밀번호 재설정, 계정 탈퇴, Google·Kakao·X·Apple OAuth 및 세션 관리
- **팀과 프로젝트**: 팀 초대·가입 요청, 멤버와 권한 관리, 프로젝트 공개 범위와 진행 상태 관리
- **영상과 협업**: 이미지 및 MP4 업로드, 분할 업로드와 서명 재생 URL, 영상 버전 조회·전환·다운로드, 버전별 체크리스트와 이슈·댓글
- **영상 분석**: Fusion 분석 작업 요청과 결과 저장·이력, 이벤트 검토, 선택적 자막 오탈자 검수

## 로컬 실행

### 준비 사항

- Docker와 Docker Compose. Compose는 PostgreSQL 17, Redis 7과 API 서버를 실행합니다.
- 비밀 값 생성을 위한 `openssl`. 로컬에서 Go 명령을 실행하려면 `go.mod`에 지정된 Go 1.27.5가 필요합니다.
- 기본 포트: API `8080`, PostgreSQL `5432`, Redis `6379`. 충돌 시 `.env`의 `APP_PORT`, `POSTGRES_PORT`, `REDIS_PORT`를 변경합니다.

### 설정 및 시작

1. 저장소를 내려받고 설정 파일을 만듭니다.

   ```sh
   git clone https://github.com/Merge-Simpson-Nareusha/SceneSpect-server.git
   cd SceneSpect-server
   cp .env.example .env
   ```

2. `.env`에서 `POSTGRES_PASSWORD`를 영문과 숫자로 된 새 비밀번호로 변경하고, 아래 명령을 두 번 실행해 얻은 서로 다른 값을 각각 `JWT_SECRET`, `CODE_SECRET`에 설정합니다.

   ```sh
   openssl rand -base64 32
   ```

   Compose는 이 비밀번호로 PostgreSQL 연결 URL도 구성하므로 URL에서 특별한 의미가 있는 문자는 피합니다. 기존 `postgres-data` 볼륨이 있는 경우 `.env`의 값만 변경해도 데이터베이스의 기존 비밀번호가 바뀌지는 않습니다. `.env`에는 비밀 값이 들어가므로 저장소에 커밋하지 마세요. OAuth, SMTP, Discord와 Fusion 설정은 사용하는 기능에 맞게 추가합니다.

3. 컨테이너를 빌드하고 실행합니다.

   ```sh
   docker compose up --build -d --wait
   docker compose ps
   curl -fsS http://localhost:8080/healthz
   ```

   Compose는 PostgreSQL과 Redis의 준비를 기다린 뒤 마이그레이션을 적용하고 서버를 시작합니다. `APP_PORT`를 변경했다면 `curl` 주소에도 해당 포트를 사용합니다. `APP_PORT`를 바꾸어 API를 다른 포트에서 사용한다면 `.env`의 `API_BASE_URL`도 실제 API 주소에 맞춥니다. 기본 `SMTP_HOST=console`은 개발용이며 팀 초대에는 실제 SMTP 설정이 필요합니다.

4. 종료할 때는 `docker compose down`을 실행합니다. PostgreSQL, Redis와 업로드 파일은 Docker 볼륨에 보존됩니다.

기본 주소는 다음과 같습니다.

| 항목 | 주소 |
| --- | --- |
| 상태 확인 | http://localhost:8080/healthz |
| Swagger UI | http://localhost:8080/swagger |
| OpenAPI YAML | http://localhost:8080/openapi.yaml |
| OpenAPI JSON | http://localhost:8080/v3/api-docs |

Swagger UI는 `/swagger-ui/index.html`에서도 사용할 수 있습니다. UI 정적 리소스는 CDN에서 가져오므로 브라우저의 인터넷 연결이 필요합니다. 호스트에서 PostgreSQL과 Redis에 직접 연결할 때는 `127.0.0.1`과 설정한 포트를 사용합니다. 두 포트는 Docker 호스트의 루프백에만 바인딩됩니다.

### 주요 환경 변수

전체 항목과 기본값은 [.env.example](.env.example)을 참고하세요.

| 변수 | 용도 |
| --- | --- |
| `POSTGRES_PASSWORD`, `JWT_SECRET`, `CODE_SECRET` | 로컬 DB 비밀번호와 서로 다른 인증 비밀 값 |
| `APP_PORT`, `POSTGRES_PORT`, `REDIS_PORT` | 호스트에 노출할 포트 |
| `WEB_ORIGIN`, `CORS_ORIGINS`, `API_BASE_URL` | 웹 주소, 쉼표로 구분한 허용 origin, API 주소 |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `MAIL_FROM` | 가입·재설정 및 팀 초대 메일 발송 |
| `OAUTH_*`, `DISCORD_*` | 선택적 OAuth 공급자 및 개발용 Discord 전달 |
| `MEDIA_*` | 업로드 저장 위치와 용량·속도 제한 |
| `FUSION_API_BASE_URL`, `FUSION_API_KEY` | 선택적 Fusion 분석 서버 주소와 전용 키. 함께 설정 |

`WEB_ORIGIN`은 OAuth 이동에 사용할 기본 origin이고 `CORS_ORIGINS`는 정확히 일치하는 origin 목록입니다. 운영에서는 SMTP, `COOKIE_SECURE=true`, HTTPS `WEB_ORIGIN`, `CORS_ORIGINS`, `API_BASE_URL`을 사용해야 합니다.

가입 인증 코드와 비밀번호 재설정 메일은 `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `MAIL_FROM`으로 발송합니다. SceneSpect 발신 주소는 `noreply@sspect.live`이며, 메일 서비스에 등록한 발신 주소와 SMTP 로그인은 각각 `MAIL_FROM`과 `SMTP_USER`에 설정합니다. 개발 환경에서 실제 SMTP와 Discord 봇을 함께 구성하면 같은 코드 또는 링크를 양쪽에 전달합니다. 두 채널 중 하나로 전달하면 요청이 성공하며, 실패한 채널 이름만 서버 로그에 남습니다. `SMTP_HOST=console`에서는 Discord 채널이 설정된 흐름을 해당 채널로 전달합니다.

Discord에는 `DISCORD_BOT_TOKEN`, 가입 코드용 `DISCORD_CHANNEL_ID`, 재설정용 `DISCORD_PASSWORD_RESET_CHANNEL_ID`를 설정합니다. 개발팀 전용 비공개 채널을 사용하고 가입과 재설정 채널을 분리하세요. 봇에는 각 채널의 `View Channel`과 `Send Messages` 권한을 부여합니다. 봇 토큰과 SMTP 비밀번호는 서버의 비공개 환경변수로 전달합니다. `PASSWORD_RESET_PAGE_URL` 기본값은 `WEB_ORIGIN/password/reset`이며, 토큰은 15분 동안 유효합니다.

팀 초대 메일은 SMTP 설정이 필요합니다. 초대받은 이메일로 가입 또는 로그인하고 수락하면 팀에 일반 팀원으로 바로 가입됩니다. 초대 링크는 24시간 유효하며, 재발송하면 이전 링크가 만료됩니다. 기존 팀 코드 가입에는 승인 절차가 적용됩니다.

## 주요 API

인증이 필요한 요청은 `Authorization: Bearer <accessToken>` 헤더를 사용합니다. Refresh Token은 `HttpOnly` 쿠키로만 전달됩니다. 다음은 기능별 대표 경로이며, 전체 요청·응답과 상태 코드는 Swagger UI에서 확인할 수 있습니다.

| 기능 | 메서드 | 경로 |
| --- | --- | --- |
| 이메일 가입·로그인 | POST | `/api/v1/auth/signup/start`, `/api/v1/auth/login` |
| 토큰 갱신·로그아웃 | POST | `/api/v1/auth/token/refresh`, `/api/v1/auth/logout` |
| 계정 조회·탈퇴 | GET, DELETE | `/api/v1/auth/me` |
| OAuth 로그인 시작 | GET | `/api/v1/auth/oauth/{provider}/start` |
| 팀 목록·생성 | GET, POST | `/api/v1/teams` |
| 팀 초대·수락 | POST | `/api/v1/teams/{teamId}/invitations`, `/api/v1/teams/invitations/accept` |
| 팀 프로젝트 목록·생성 | GET, POST | `/api/v1/teams/{teamId}/projects` |
| 프로젝트 조회·수정·삭제 | GET, PATCH, DELETE | `/api/v1/projects/{projectId}` |
| 영상 버전 목록·추가 | GET, POST | `/api/v1/projects/{projectId}/versions` |
| 영상 버전 조회·다운로드 | GET | `/api/v1/projects/{projectId}/versions/{versionId}`, `/api/v1/projects/{projectId}/versions/{versionId}/download` |
| 대표 영상 버전 전환 | PUT | `/api/v1/projects/{projectId}/versions/current` |
| 버전별 체크리스트 | GET, PUT | `/api/v1/projects/{projectId}/versions/{versionId}/checklist` |
| 버전별 이슈·댓글 | GET, POST | `/api/v1/projects/{projectId}/versions/{versionId}/issues`, `/api/v1/projects/{projectId}/issues/{issueId}/comments` |
| 이미지·영상 업로드 | POST | `/api/v1/media/images`, `/api/v1/media/videos` |
| 영상 분할 업로드 시작 | POST | `/api/v1/media/videos/uploads` |
| 영상 분할 업로드 상태·취소 | GET, DELETE | `/api/v1/media/videos/uploads/{uploadId}` |
| Fusion 분석 작업 요청 | POST | `/api/v1/projects/{projectId}/versions/{versionId}/analysis-jobs` |
| Fusion 분석 작업 상태·결과 조회 | GET | `/api/v1/projects/{projectId}/versions/{versionId}/analysis-jobs/{jobId}`, `/api/v1/projects/{projectId}/versions/{versionId}/analysis-jobs/{jobId}/result` |
| 영상 분석 결과 저장·조회 | PUT, GET | `/api/v1/projects/{projectId}/versions/{versionId}/analysis` |
| 분석 검토 목록 | GET | `/api/v1/projects/{projectId}/analysis-reviews` |
| 분석 이벤트 검토 | PATCH | `/api/v1/projects/{projectId}/versions/{versionId}/analysis/events/{eventId}` |

영상 버전과 이슈·댓글의 상세 요청·응답은 [협업 API 연동 문서](internal/docs/project-collaboration-api.md)를 참고하세요.

프로젝트 공개 범위는 `TEAM`(팀원 전체 읽기) 또는 `SELECTED`(선택된 팀원만 접근)로 설정합니다. 프로젝트 작성자와 팀장·부팀장은 프로젝트 관리 권한을 가집니다. `TEAM` 프로젝트에서 편집 권한이 필요한 팀원은 `EDITOR` 접근 신청을 제출할 수 있습니다.

팀 프로젝트 목록과 상세 조회는 `status`를 반환합니다. 기존·신규 프로젝트는 `IN_PROGRESS`로 시작합니다. 상태를 바꾸려면 편집 권한으로 `PATCH /api/v1/projects/{projectId}`에 `{"status":"PAUSED"}`를 보내세요. 허용 값은 `IN_PROGRESS`, `PAUSED`, `COMPLETED`입니다.

팀장·부팀장은 역할로 프로젝트를 만들 수 있습니다. 일반 팀원은 팀장의 명시적 허용이 필요합니다. 마이그레이션 14는 권한 부여 출처를 알 수 없는 기존 값을 보존하고, 일반 팀원에게 필요한 생성 권한은 팀장이 다시 부여하도록 합니다.

## 계정 및 OAuth 설정

Google, Kakao, X, Apple OAuth는 선택적으로 사용할 수 있습니다. 사용할 공급자의 개발자 콘솔에 다음 콜백 주소를 등록하고 `.env`의 해당 값을 설정합니다.

| 공급자 | 콜백 주소 |
| --- | --- |
| Google | `{WEB_ORIGIN}/api/v1/auth/oauth/google/callback`, `{API_BASE_URL}/api/v1/auth/oauth/google/callback` |
| Kakao | `{API_BASE_URL}/api/v1/auth/oauth/kakao/callback` |
| X | `{API_BASE_URL}/api/v1/auth/oauth/x/callback` |
| Apple | `{API_BASE_URL}/api/v1/auth/oauth/apple/callback` (form_post) |

Google 로그인을 웹에서 시작하면 웹 프록시가 원래 요청의 Host를 전달해야 하며, 브라우저는 같은 웹 출처로 돌아옵니다. API 호스트에서 직접 시작하는 경우에는 API 콜백을 사용합니다.

X 계정에서 이메일 주소를 제공하지 않으면 가입 과정에서 이메일 인증을 완료해야 합니다. OAuth 공급자 비밀 값은 저장소에 넣지 말고 환경변수로만 전달합니다. Apple은 `.p8` 개인 키를 Base64로 인코딩해 `OAUTH_APPLE_PRIVATE_KEY_B64`에 설정합니다.

Access Token은 짧은 만료 시간을 가지며, Refresh Token 원문 대신 해시를 저장하고 갱신마다 회전합니다. 재사용된 폐기 토큰이 감지되면 해당 토큰 계열을 폐기합니다.

비밀번호를 바꾸면 이전 비밀번호 버전의 Access Token과 이미 저장된 Refresh Token이 폐기됩니다. 배포 전에 발급된 Access Token은 새로 갱신해야 합니다. OAuth 시작은 IP당 분당 20건과 대기 상태 전체 2,048건까지 허용하며, 한도에 도달하면 `429`로 응답합니다.

로그아웃은 해당 로그인에서 발급한 모든 Refresh Token을 폐기합니다. 이미 발급된 Access Token에는 원래 만료 시각과 비밀번호 버전 검사가 적용됩니다. 갱신 토큰의 재사용을 감지하는 이력은 각 토큰의 만료 이후 7일까지 보관합니다.

OAuth 계정 연결은 연결을 시작한 로그인 세션이 활성 상태일 때만 완료됩니다. OAuth 신규 가입 요청에는 가입을 시작한 브라우저의 HttpOnly 쿠키가 필요합니다. 가입 URL의 `oauthSessionId`는 가입 상태를 가리키는 식별자입니다.

## 이미지·영상 저장

프로필·팀·프로젝트 이미지 업로드는 인증된 사용자가 `multipart/form-data`의 `file` 필드로 요청합니다. JPEG와 PNG 파일을 검증하고 메타데이터를 제거해 저장합니다. 프로젝트 초기 영상은 `POST /api/v1/media/videos?teamId={teamId}`에 MP4 파일을 업로드하고, 응답의 `url`을 팀 프로젝트 생성 요청의 `videoUrl`에 전달합니다. 영상은 메모리에 올리지 않고 파일로 스트리밍 저장하며 재생 시 브라우저 Range 요청을 지원합니다.

마이그레이션 15 이후 신규 이미지의 사용자별 누적 한도는 512 MiB와 1,024개입니다. 진행 중인 예약과 완료된 파일이 모두 한도에 포함됩니다. 이미지와 영상은 같은 볼륨의 여유 바이트와 파일 슬롯을 확인하며, 한도에 도달하면 `507`로 응답합니다. 완료 이미지의 공개 URL은 유지하고, 만료된 미완료 예약과 임시 파일은 정리합니다.

단일 업로드는 쿼리에, 분할 업로드 시작은 JSON 본문에 새 프로젝트의 `teamId` 또는 수정 영상의 `projectId` 중 하나를 지정합니다. 대상이 없거나 두 대상을 함께 보내면 `400`, 생성·편집 권한이 없으면 저장 공간을 예약하기 전에 `403`을 반환합니다. 클라이언트를 먼저 배포한 뒤 업로드 중인 세션이 없을 때 서버를 교체합니다.

### 분할 업로드

1. `POST /api/v1/media/videos/uploads`에 파일 이름과 전체 바이트 수를 보냅니다. 예를 들어 `{"teamId":"550e8400-e29b-41d4-a716-446655440010","fileName":"clip.mp4","sizeBytes":16777216}`을 보내면 `201`과 `uploadId`, `chunkSizeBytes`(16 MiB), `chunkCount`를 받습니다.
2. 파일을 `chunkSizeBytes` 단위로 잘라 `PUT /api/v1/media/videos/uploads/{uploadId}/chunks/{index}`로 보냅니다. 번호는 0부터 시작합니다. 요청 본문에 조각 바이트를 담고 `Content-Type: application/octet-stream`과 실제 조각 길이인 `Content-Length`를 보냅니다. 성공 응답은 `204`입니다.
3. 요청이 끊기면 `GET /api/v1/media/videos/uploads/{uploadId}`의 `missingChunks`에 있는 조각을 다시 보냅니다. 같은 번호로 보낸 조각은 이전 내용을 덮어씁니다. 업로드를 중단하려면 같은 경로에 `DELETE`를 보냅니다.
4. 모든 조각을 보낸 뒤 `POST /api/v1/media/videos/uploads/{uploadId}/complete`를 호출합니다. 단일 업로드와 동일하게 `201`과 `url`, `fileName`, `sizeBytes`, `contentType`을 받습니다.

서버는 받은 조각을 파일의 해당 위치에 직접 씁니다. 조각 순서는 자유이며, 여러 영상을 함께 올릴 때는 영상 하나당 조각 1개부터 전송합니다. 기존 동시 업로드 64개 측정에서 조각을 두 개씩 보내도 전체 처리량은 비슷했고, 조각 지연과 서버 메모리는 약 두 배였습니다. 영상 하나를 지연이 큰 네트워크에서 보낼 때는 두 조각을 동시에 보내는 구성도 비교할 수 있습니다. 프록시가 설정한 요청 본문 상한은 각 조각 요청에 적용됩니다.

마지막 활동 후 1시간이 지났거나 시작 후 2시간이 지나면 업로드는 정리 대상이 됩니다. 서버는 5분마다 만료된 업로드를 정리합니다. 진행 상태는 업로드를 시작한 서버의 메모리에 있으므로 여러 서버에서 운영할 때는 같은 업로드의 요청을 같은 인스턴스로 보냅니다. 서버를 재시작하면 진행 중이던 업로드는 새로 시작해야 합니다.

### 저장 한도와 재생 URL

Docker Compose는 파일을 `/app/uploads`에 저장하고 `uploads` 볼륨으로 보존합니다. 직접 실행할 때는 `MEDIA_STORAGE_DIR` 경로를 사용합니다. 이미지 요청의 기본 파일 크기 상한은 5 MiB이며 `MEDIA_MAX_IMAGE_BYTES`로 조정합니다. 영상은 `MEDIA_MAX_VIDEO_BYTES`로 1 MiB부터 2 GiB까지 설정할 수 있으며 기본값은 2 GiB입니다.

영상 업로드의 합산 저장 속도는 기본 설정 `auto`에서 Go 런타임이 사용 가능한 CPU 코어당 512 MiB/s입니다. 예를 들어 앱 컨테이너에 CPU 2개를 할당하면 1,024 MiB/s입니다. `MEDIA_VIDEO_UPLOAD_MIB_PER_SEC`에 MiB/s 값을 지정하거나 `0`으로 이 제한을 해제할 수 있습니다.

JPEG·PNG 저장은 원본 화질과 색 프로필을 유지하고 EXIF·XMP·IPTC·텍스트·주석과 파일 끝에 덧붙은 데이터를 제거합니다. 애니메이션 PNG는 첫 이미지를 저장합니다. 영상 업로드 응답에는 업로드한 사용자가 프로젝트나 버전에 연결할 수 있는 1시간짜리 서명 URL이 들어 있습니다. 프로젝트·버전 조회는 접근 권한을 확인한 뒤 별도의 1시간 재생 URL을 발급합니다. 재생 URL이 만료되면 프로젝트나 버전을 다시 조회합니다. 영상 응답의 캐시 정책은 `private, no-store`입니다.

단일·분할 업로드는 진행 중 예약과 완료된 파일을 포함한 사용자별 저장 용량을 공유합니다. 기본 한도는 8 GiB이며 `MEDIA_VIDEO_USER_QUOTA_BYTES`로 조정합니다. 단일 업로드에서 본문 길이를 알 수 없으면 파일 크기 상한만큼 예약하고 완료 후 실제 크기를 반영합니다.

볼륨의 여유 공간에서 기존 미완료 예약과 새 업로드에 필요한 공간을 뺀 뒤, 남은 공간이 전체의 5%와 10 GiB 중 작은 값보다 적으면 `507`로 응답합니다. Linux에서 볼륨이 사전 할당을 지원하면 분할 업로드의 파일 공간을 시작 시점에 확보합니다.

완료 후 약 2시간이 지나면 프로젝트나 버전에서 참조하지 않는 영상을 정리합니다. 같은 PostgreSQL을 사용하는 서버들은 동일한 업로드 볼륨을 공유해야 합니다.

Compose는 앱을 시작하기 전에 마이그레이션을 적용합니다. 이미 프로젝트에 등록된 기존 영상은 계속 재생됩니다. 저장소 마이그레이션(13–16) 이전에 발급받은 미등록 영상 URL은 다시 업로드해 등록합니다.

## 영상 분석 결과

Fusion 연동을 사용하려면 SceneSpect 서버에 `FUSION_API_BASE_URL`과 `FUSION_API_KEY`를 함께 설정합니다. URL에는 스킴, 호스트, 필요한 경우 포트를 포함하고 경로는 생략합니다. `APP_ENV=production`에서는 HTTPS가 필요합니다. AI 서버는 `/ready`와 `/v1/capabilities`를 제공하고, `/v1/analyses`의 생성·조회 응답에 `external_id`를 돌려줘야 합니다.

분석 시작 시 서버는 먼저 `GET /ready`로 준비 상태를, `GET /v1/capabilities`로 영상 용량 제한을 확인합니다. 두 검사를 통과한 뒤에만 `POST /v1/analyses`로 영상을 한 번 보냅니다.

| 백엔드 환경변수 | 기본값 | 적용 범위 |
| --- | ---: | --- |
| `FUSION_PREFLIGHT_TIMEOUT_SECONDS` | 15 | 각 사전 확인의 1회 제한 시간(1~60초) |
| `FUSION_PREFLIGHT_RETRIES` | 2 | 각 단계의 추가 시도 횟수(0~2회). 0이면 한 번만 요청 |
| `FUSION_UPLOAD_TIMEOUT_SECONDS` | 7200 | 영상 전송과 접수 응답 대기(1~2147483초) |

사전 확인 도중 연결이 끊기거나 시간 초과, HTTP 502·503·504가 발생하면 해당 단계만 1초, 2초 간격으로 다시 시도합니다. 기본 설정에서 한 단계는 최대 약 48초(15초 × 3회 + 3초)를 사용합니다. `Retry-After`가 있거나 인증 거부, 대기열 초과, 응답 형식 오류가 발생하면 재시도하지 않습니다. 요청을 취소하면 대기도 중단합니다. 영상 전송과 작업 상태·결과 조회에는 이 재시도를 적용하지 않습니다.

새 이미지를 배포한 뒤 `.env` 값만 바꿀 때는 `docker compose up -d --no-deps app`으로 적용합니다. 웹과 nginx의 분석 시작 제한 시간에는 사전 확인 시간도 포함됩니다. 전송 제한을 조정할 때는 웹 저장소의 설정과 이미지도 함께 확인하세요.

분석 시작이 실패하면 `docker compose logs -f app | grep -E 'fusion: (preflight|upload)'`로 같은 `transfer_id`의 기록을 확인합니다. `path`는 사전 확인 경로, `attempt`는 시도 번호, `status=0`은 HTTP 응답을 받지 못한 경우입니다. `phase=dns`, `tcp`, `tls`는 각 단계의 시작이며 `connected`는 연결 확보를 뜻합니다. 연결을 재사용하면 DNS와 TCP 기록은 생략될 수 있습니다.

분석 시작 API의 Fusion 통신 오류 응답에는 `error`와 함께 실패 단계인 `stage`를 제공합니다. `ready`와 `capabilities` 단계에서 실패하면 영상을 보내지 않았습니다. `upload` 단계에서 응답이 끊겼다면 Fusion이 이미 접수했을 수 있으므로 재요청 전에 접수 여부를 확인하세요. Fusion이 인증을 거부하면 사용자 로그인과 구분해 502를 반환합니다.

`docker compose logs -f app | grep 'fusion: upload'`으로 전송 상태를 확인합니다. `transfer_id`별로 시작, 읽기 진행 중 약 15초 간격, 영상 본문 읽기 완료, 요청 종료를 기록합니다. `video_bytes`는 HTTP 클라이언트가 읽은 영상 바이트 수이며 multipart 부가 데이터는 제외합니다. `avg_mib_s`는 시작부터 해당 로그까지의 평균 속도(MiB/s)입니다. 수신 측의 저장 완료량은 알 수 없으며 `body_read` 이후에도 접수 응답을 기다릴 수 있습니다.

1. 먼저 영상을 업로드해 프로젝트 또는 영상 버전에 연결합니다.
2. 프로젝트 편집 권한으로 해당 버전의 `POST .../analysis-jobs`를 호출합니다. 자막 오탈자 검수도 요청하려면 JSON 본문 `{"subtitleProofread":true}`를 보냅니다. 이때만 영상과 함께 Fusion에 `subtitle_proofread=true`를 전송합니다. 본문 생략, `{}`, `false` 옵션은 기존 영상 분석만 요청합니다. 잘못된 옵션은 `400`, 1 KiB를 초과하는 본문은 `413`입니다. 접수되면 `202`와 `job.analysisId`를 반환합니다. 접수와 상태 조회 응답의 `job.subtitleStatus`는 Fusion이 제공할 때만 표시하며 `not_requested`, `pending`, `succeeded`, `partial`, `failed` 중 하나입니다.
3. `GET .../analysis-jobs/{jobId}`를 5~10초 간격으로 조회합니다. `succeeded`이면 `GET .../analysis-jobs/{jobId}/result`에서 결과를 받습니다.
4. 분석 이력에 보관하려면 결과 응답의 `analysis`를 `{"analysis": ...}`에 담아 기존 `PUT .../analysis`로 보냅니다. 별도 필드인 `suppressedEvents`는 보류된 후보를 화면에서 구분해 보여주는 데 사용합니다. `audioTrack`과 `decodeFailedWindowCount`로 음향 근거와 처리 누락 여부를 확인할 수 있습니다.

Fusion 설정이 비어 있거나 작업자가 준비되지 않으면 분석 요청은 `503`을 반환합니다. 분석 작업 ID는 발급된 프로젝트와 영상 버전에서만 조회할 수 있습니다.

AI 분석(Fusion) 결과는 `PUT /api/v1/projects/{projectId}/versions/{versionId}/analysis`에 `{"analysis": <Fusion payload v1.0>}`로 저장합니다. payload에는 영상 파일명·경로·전체 길이를 넣지 않고, 영상은 경로의 영상 버전(업로드 후 만든 버전)으로 연결합니다. 서버는 payload를 스키마대로 검증하고(정의되지 않은 필드는 400, 오류 문구에 문제 필드 위치 포함) 결과와 이벤트마다 서비스 ID를 부여해 저장합니다. payload의 `event_id`(E0001 등)는 재분석마다 다시 매겨지므로 검토 처리에는 서비스 이벤트 ID를 씁니다. 같은 버전에 다시 저장하면 새 결과가 현재 결과가 되고 이전 결과와 검토 기록은 이력으로 남습니다. 저장된 이벤트는 모두 검토 대기(`pending`)로 들어가며, 담당자는 `GET /api/v1/projects/{projectId}/analysis-reviews`에서 후보 구간·점수·음향 근거·전사문을 영상 버전 정보와 함께 보고 `PATCH .../analysis/events/{eventId}`로 `confirmed`·`dismissed`를 기록합니다. payload는 8 MiB까지 받습니다.

사용자가 직접 쓰는 이슈와 댓글은 AI 분석 검토와 별개로 저장합니다. 이슈는 영상 버전에 붙으며(`POST /api/v1/projects/{projectId}/versions/{versionId}/issues`), 제목·설명·선택 구간(`startMs`, `endMs`, 밀리초)·상태(`OPEN`, `RESOLVED`)와 작성자를 갖습니다. 목록은 `GET .../versions/{versionId}/issues` 또는 `GET .../projects/{projectId}/issues?versionId=&status=`로 보고, 단건 조회·수정·삭제는 `/api/v1/projects/{projectId}/issues/{issueId}`, 댓글은 그 아래 `/comments`와 `/comments/{commentId}`를 씁니다. 프로젝트를 볼 수 있는 팀원은 이슈와 댓글을 읽고 쓸 수 있고, 이슈는 작성자와 프로젝트 EDITOR·팀장·부팀장이 고치며 작성자와 팀장·부팀장이 지웁니다. 댓글은 작성자만 고치고 작성자와 팀장·부팀장이 지웁니다.

### 자막 검수 결과

작업 결과의 `analysis.subtitle_proofread`는 검수를 요청한 경우에만 포함됩니다. 예를 들어 다음 값은 1.125초부터 2.750초까지 표시되는 자막의 수정 후보입니다.

```json
{
  "status": "partial",
  "suggestions": [
    {"startMs": 1125, "endMs": 2750, "original": "날씨가 조아요", "suggestion": "날씨가 좋아요"}
  ]
}
```

`PUT .../analysis`에는 작업 결과의 `analysis` 전체를 그대로 보냅니다. 저장 응답과 현재 버전·과거 결과 ID 조회에서는 `analysis.subtitleProofread`로 반환합니다. 후보는 시작 시각 순이며 OCR 원문의 줄바꿈을 보존합니다. 자막 검수 상태는 `succeeded`, `partial`, `failed` 중 하나입니다. 검수만 실패해도 영상 분석 결과는 유지됩니다. 자막 검수 정보가 없는 기존 결과에는 이 필드가 없습니다.

## 패키지 구조

```text
cmd/server/                    의존성 조립, 라우터, 서버 생명주기
cmd/migrate/                   Goose migration 실행
internal/domain/auth/          이메일 인증, OAuth, 계정·세션 처리
internal/domain/authorization/ 역할 기반 인가
internal/domain/media/         이미지·영상 업로드 및 조회 HTTP 핸들러
internal/domain/project/       프로젝트·접근 권한·요청 흐름
internal/domain/team/          팀·멤버·가입 요청 흐름
internal/docs/                 내장 OpenAPI YAML과 Swagger UI
internal/global/config/        환경 변수 로드와 검증
internal/global/database/      PostgreSQL 및 Redis 연결·저장
internal/global/media/         Docker 볼륨 기반 이미지·영상 파일 저장
internal/global/mailer/        SMTP 및 개발 콘솔 메일 발송
internal/global/response/      HTTP 오류 응답과 JSON 본문 처리
internal/global/security/      JWT, 비밀번호, 입력 검증
migrations/                    PostgreSQL 스키마 migration
```

## 운영 점검

Compose 환경에서 아래 명령으로 앱 응답, 컨테이너 상태, CPU·메모리 사용량을 확인합니다. 다른 `APP_PORT`를 설정했다면 `curl` 주소에 해당 포트를 사용합니다.

```sh
docker compose ps
curl -fsS http://127.0.0.1:8080/healthz
docker compose stats --no-stream app postgres redis
```

`/healthz`는 API가 HTTP 요청에 응답하는지 확인합니다. PostgreSQL·Redis의 healthcheck 상태는 `docker compose ps`에서 확인합니다. 메모리와 응답 시간을 비교할 때는 같은 크기의 데이터와 동시 요청 수를 사용해 부하 전·진행 중·종료 후 사용량과 p95 응답 시간, 오류율을 기록합니다.

Linux 컨테이너에서 메모리 상한을 읽을 수 있으면 서버는 그 값의 약 90%를 Go 런타임의 소프트 메모리 한도로 설정합니다. `GOMEMLIMIT`을 직접 지정하면 그 값을 우선 사용합니다.

| 증상 | 확인할 항목 |
| --- | --- |
| 업로드 `404` | 업로드를 시작한 계정과 서버 인스턴스가 동일한지, `expiresAt`이 지났는지 확인합니다. 만료된 업로드는 새로 시작합니다. |
| 조각 `411` 또는 `408` | `411`은 조각의 `Content-Length`를 확인합니다. `408`은 상태를 조회한 뒤 받지 못한 조각을 다시 보냅니다. |
| 업로드 `409` | 완료 요청이면 `missingChunks`를 확인합니다. 조각 요청이면 같은 번호를 동시에 재전송 중인지 확인합니다. |
| 업로드 `429` | 진행 중인 분할 업로드를 완료하거나 취소한 뒤 시작 요청을 다시 보냅니다. |
| 업로드 `507` | 사용자별 저장 한도와 업로드 볼륨의 여유 공간을 확인합니다. |
| 영상 재생 `403` | 재생 URL의 만료 시각을 확인하고 프로젝트나 버전을 다시 조회합니다. |

## 검증

```sh
go build ./...
go vet ./...
go test ./...
docker compose config --quiet
```

통합 테스트를 실행할 때는 빈 테스트용 PostgreSQL의 연결 주소를 `SCENESPECT_TEST_DATABASE_URL`에, 테스트용 Redis의 연결 주소를 `TEST_REDIS_URL`에 지정합니다. PostgreSQL 테스트는 해당 데이터베이스에 마이그레이션을 적용합니다. 각 환경 변수가 비어 있으면 해당 저장소 통합 테스트는 건너뜁니다. 데이터 경쟁 검사까지 포함하려면 두 환경 변수를 설정한 뒤 `go test -race -p 1 ./...`를 실행합니다.

Docker 데몬이 실행 중이면 `docker compose up --build`로 PostgreSQL, Redis, migration과 healthcheck까지 확인할 수 있습니다.
