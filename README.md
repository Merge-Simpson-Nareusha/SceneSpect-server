# SceneSpect API 서버

Go와 Gin 기반의 SceneSpect API 서버입니다. 계정·세션, OAuth 로그인, 팀과 프로젝트 관리, 프로필 및 화면 설정, 이미지 업로드 API를 제공합니다. PostgreSQL은 영속 데이터, Redis는 가입·인증·OAuth 임시 상태에 사용합니다.

## 로컬 실행

```sh
cp .env.example .env
# .env의 JWT_SECRET, CODE_SECRET를 서로 다른 `openssl rand -base64 32` 값으로 교체
docker compose up --build
```

서비스가 준비되면 다음 주소를 사용할 수 있습니다.

- 상태 확인: `http://localhost:8080/healthz`
- Swagger UI: `http://localhost:8080/swagger`
- OpenAPI 문서: `http://localhost:8080/openapi.yaml`

호스트에서 PostgreSQL이나 Redis에 직접 연결할 때는 `127.0.0.1`과 `POSTGRES_PORT` 또는 `REDIS_PORT`를 사용합니다. 두 포트는 Docker 호스트의 루프백 주소에만 바인딩됩니다.

Swagger UI는 `/swagger-ui/index.html`에서 제공하며 기존 `/swagger` 주소도 사용할 수 있습니다. Springdoc 호환 OpenAPI JSON은 `/v3/api-docs`, YAML은 `/openapi.yaml`에서 제공됩니다. UI 정적 리소스는 CDN에서 가져오므로 브라우저가 인터넷에 연결되어 있어야 합니다. `WEB_ORIGIN`은 OAuth 이동에 사용할 기본 origin이고, `CORS_ORIGINS`는 쉼표로 구분한 정확한 허용 origin 목록입니다. 운영에서는 SMTP, `COOKIE_SECURE=true`, HTTPS `WEB_ORIGIN`, `CORS_ORIGINS`, `API_BASE_URL`을 사용해야 합니다.

가입 인증 코드와 비밀번호 재설정 메일은 `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `MAIL_FROM`으로 발송합니다. SceneSpect 발신 주소는 `noreply@sspect.live`이며, 메일 서비스에 등록한 발신 주소와 SMTP 로그인은 각각 `MAIL_FROM`과 `SMTP_USER`에 설정합니다. 개발 환경에서 실제 SMTP와 Discord 봇을 함께 구성하면 같은 코드 또는 링크를 양쪽에 전달합니다. 두 채널 중 하나로 전달하면 요청이 성공하며, 실패한 채널 이름만 서버 로그에 남습니다. `SMTP_HOST=console`에서는 Discord 채널이 설정된 흐름을 해당 채널로 전달합니다.

Discord에는 `DISCORD_BOT_TOKEN`, 가입 코드용 `DISCORD_CHANNEL_ID`, 재설정용 `DISCORD_PASSWORD_RESET_CHANNEL_ID`를 설정합니다. 개발팀 전용 비공개 채널을 사용하고 가입과 재설정 채널을 분리하세요. 봇에는 각 채널의 `View Channel`과 `Send Messages` 권한을 부여합니다. 봇 토큰과 SMTP 비밀번호는 서버의 비공개 환경변수로 전달합니다. `PASSWORD_RESET_PAGE_URL` 기본값은 `WEB_ORIGIN/password/reset`이며, 토큰은 15분 동안 유효합니다.

팀 초대 메일은 SMTP 설정이 필요합니다. 초대받은 이메일로 가입 또는 로그인하고 수락하면 팀에 일반 팀원으로 바로 가입됩니다. 초대 링크는 24시간 유효하며, 재발송하면 이전 링크가 만료됩니다. 기존 팀 코드 가입에는 승인 절차가 적용됩니다.

## 주요 API

인증이 필요한 요청은 `Authorization: Bearer <accessToken>` 헤더를 사용합니다. Refresh Token은 `HttpOnly` 쿠키로만 전달됩니다.

| 기능 | 메서드 | 경로 |
| --- | --- | --- |
| 회원가입 약관 조회 및 완료 | GET, POST | `/api/v1/auth/signup/terms` |
| 이메일 가입·인증 | POST/PATCH | `/api/v1/auth/signup/start`, `/password`, `/email`(PATCH), `/email/send`, `/email/verify` |
| 로그인·토큰 갱신·로그아웃 | POST | `/api/v1/auth/login`, `/token/refresh`, `/logout` |
| 비밀번호 재설정·계정 찾기 | POST | `/api/v1/auth/password/forgot`, `/password/reset`, `/account/find` |
| 내 계정·프로필 조회 | GET | `/api/v1/auth/me` |
| 닉네임·프로필·화면 테마·비밀번호 변경 | PATCH, POST | `/api/v1/auth/me/nickname`, `/me/profile`, `/me/theme` (`/me/display-theme`도 사용 가능), `/me/password` |
| OAuth 로그인·계정 연결 | GET, POST | `/api/v1/auth/oauth/{provider}/start`, `/callback`, `/link/start` |
| OAuth 이메일 확인·가입 완료 | POST | `/api/v1/auth/oauth/complete/email/send`, `/email/verify`, `/complete` |
| 팀 목록·생성·정렬 | GET, POST, PUT | `/api/v1/teams`, `/api/v1/teams/order` |
| 팀 설정·삭제·멤버 관리 | GET, PATCH, DELETE | `/api/v1/teams/{teamId}` 및 하위 `/members` 경로 |
| 이메일 팀 초대·수락 | POST | `/api/v1/teams/{teamId}/invitations`, `/api/v1/teams/invitations/accept` |
| 팀 가입 요청·검토 | POST, GET, PATCH | `/api/v1/teams/join-requests`, `/api/v1/teams/{teamId}/join-requests` |
| 팀 프로젝트 목록·생성 | GET, POST | `/api/v1/teams/{teamId}/projects` |
| 프로젝트 조회·수정·삭제 | GET, PATCH, DELETE | `/api/v1/projects/{projectId}` |
| 프로젝트 권한·접근 요청 | GET, PUT, DELETE, POST | `/api/v1/projects/{projectId}/members`, `/permissions/{userId}`, `/access-requests` |
| 프로젝트 삭제 요청·검토 | POST, GET, PATCH | `/api/v1/projects/{projectId}/delete-requests`, `/api/v1/teams/{teamId}/project-delete-requests` |
| 이미지·영상 업로드 및 조회 | POST, GET | `/api/v1/media/images`, `/api/v1/media/videos`, `/media/{filename}` |
| 영상 분할 업로드 | POST, PUT, GET, DELETE | `/api/v1/media/videos/uploads`, `/uploads/{uploadId}/chunks/{index}`, `/uploads/{uploadId}/complete` |
| 영상 분석 결과 저장·조회·이력 | PUT, GET | `/api/v1/projects/{projectId}/versions/{versionId}/analysis`, `/versions/{versionId}/analyses`, `/api/v1/projects/{projectId}/analyses/{analysisId}` |
| 분석 검토 목록·검토 처리 | GET, PATCH | `/api/v1/projects/{projectId}/analysis-reviews`, `/versions/{versionId}/analysis/events/{eventId}` |

세부 요청·응답 형식과 상태 코드는 Swagger UI에서 확인할 수 있습니다.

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

프로필·팀·프로젝트 이미지 업로드는 인증된 사용자가 `multipart/form-data`의 `file` 필드로 요청합니다. JPEG와 PNG 파일을 검증하고 메타데이터를 제거해 저장합니다. 프로젝트 영상은 `POST /api/v1/media/videos`에 MP4 파일을 업로드하고, 응답의 `url`을 팀 프로젝트 생성 요청의 `videoUrl`에 전달합니다. 영상은 메모리에 올리지 않고 파일로 스트리밍 저장하며 재생 시 브라우저 Range 요청을 지원합니다.

마이그레이션 15 이후 신규 이미지의 사용자별 누적 한도는 512 MiB와 1,024개입니다. 진행 중인 예약과 완료된 파일이 모두 한도에 포함됩니다. 이미지와 영상은 같은 볼륨의 여유 바이트와 파일 슬롯을 확인하며, 한도에 도달하면 `507`로 응답합니다. 완료 이미지의 공개 URL은 유지하고, 만료된 미완료 예약과 임시 파일은 정리합니다.

큰 영상은 분할 업로드를 권장합니다. `POST /api/v1/media/videos/uploads`에 `{"fileName": "clip.mp4", "sizeBytes": 전체 크기}`를 보내면 `uploadId`, `chunkSizeBytes`(8 MiB), `chunkCount`를 받습니다. 영상을 `chunkSizeBytes` 단위로 잘라 `PUT /api/v1/media/videos/uploads/{uploadId}/chunks/{index}`(0부터)에 본문 그대로(`application/octet-stream`, `Content-Length`는 조각 길이) 보내고, 모두 보낸 뒤 `POST /api/v1/media/videos/uploads/{uploadId}/complete`를 호출하면 단일 업로드와 같은 응답(`url` 등)을 받습니다. 조각은 순서와 관계없이 동시에 보낼 수 있지만, 여러 영상을 함께 올릴 때는 영상 하나당 조각을 1개씩 순서대로 보내는 것을 권장합니다. 동시 64개 측정에서 2개씩 보내도 전체 처리량은 늘지 않았고 조각 지연과 서버 메모리만 약 두 배가 됐습니다(서버는 진행 중인 조각 요청마다 메모리를 약 1.5 MB 씁니다). 영상 하나만 올리면서 지연이 큰 망이라면 2개씩 보내 연결 하나의 속도 한계를 넘을 수 있지만, 그 이상은 권장하지 않습니다. 서버는 조각을 받는 즉시 최종 파일의 제 위치에 쓰므로 완료 때 다시 합치는 비용이 없습니다. 업로드를 시작할 때 영상 크기만큼 디스크 자리를 미리 잡으며(Linux), 자리를 잡고 나면 디스크 여유가 전체의 5%(최대 10 GiB) 밑으로 내려가는 경우에는 시작 요청에 `507 Insufficient Storage`로 답합니다. 진행 중인 업로드가 끝나거나 취소되어 공간이 생기면 다시 시작할 수 있습니다. 조각 요청이 몇 초 동안 진행되지 않거나 실패하면 그 조각만 새 연결로 다시 보내면 됩니다(같은 번호는 덮어씁니다). 끊긴 업로드는 `GET /api/v1/media/videos/uploads/{uploadId}`의 `missingChunks`로 남은 조각만 보내 이어 갈 수 있고, `DELETE`로 취소합니다. 1시간 동안 조각이 오지 않거나 시작 후 2시간이 지난 업로드는 만료됩니다. 조각마다 요청이 따로 가므로 프록시의 요청 본문 크기 제한(Cloudflare 무료 플랜 100 MB 등)에도 걸리지 않습니다. 진행 상태는 서버 메모리에 있어, 서버를 여러 대 운영하면 같은 업로드의 요청이 같은 서버로 가야 하고 서버를 재시작하면 진행 중인 업로드는 처음부터 다시 보내야 합니다.

Docker Compose에서는 파일을 `/app/uploads`에 저장하고 `uploads` named volume에 보존합니다. 이미지 기본 업로드 제한은 5 MiB이며 `MEDIA_MAX_IMAGE_BYTES`로 조정할 수 있습니다. 영상 기본 업로드 제한은 2 GiB이며 `MEDIA_MAX_VIDEO_BYTES`로 1 MiB부터 2 GiB까지 조정할 수 있습니다. 영상 업로드 전체 저장 속도는 기본값(`auto`)에서 사용 가능한 CPU 코어당 512 MiB/s로 제한되어 영상 업로드가 CPU의 약 25~50%를 넘지 않습니다. Docker Compose는 앱 컨테이너에 `cpus: 2`를 지정하므로 기본 상한은 1024 MiB/s입니다(서버 코어 수에 맞게 조정하세요). Docker에서 `cpus` 제한을 두면 그 코어 수로 계산하며, `MEDIA_VIDEO_UPLOAD_MIB_PER_SEC`에 MiB/s 값을 직접 넣거나 0으로 해제할 수 있습니다. JPEG·PNG 이미지는 다시 인코딩하지 않고 EXIF·XMP·IPTC·텍스트·주석 등 메타데이터와 파일 끝에 덧붙은 데이터만 제거해 원본 화질 그대로 저장합니다(색 프로필은 유지, 애니메이션 PNG는 첫 이미지만 저장). Cloudflare Tunnel을 경유하는 경우 Cloudflare 측 요청 본문 제한이 별도로 적용될 수 있습니다. 로컬 실행 환경에서는 `MEDIA_STORAGE_DIR` 경로를 사용합니다. 영상 업로드 응답은 1시간짜리 서명 URL을 돌려주며, 이 URL은 업로드한 사용자만 프로젝트나 버전에 연결할 수 있습니다. 프로젝트·버전 조회 응답은 프로젝트 접근 권한을 확인한 뒤 별도의 1시간 재생 URL을 발급합니다. 영상 URL은 만료되므로 재생이 거부되면 프로젝트나 버전을 다시 조회해 새 URL을 받아야 합니다. 영상은 `private, no-store`로 제공하며 이미지 캐시 동작은 기존과 같습니다.

새 영상은 단일·분할 업로드가 같은 사용자별 저장 용량을 사용합니다. 기본 한도는 8 GiB이며 `MEDIA_VIDEO_USER_QUOTA_BYTES`로 조정합니다. 한도에는 진행 중 예약과 완료된 영상이 모두 포함됩니다. 단일 업로드에서 본문 길이를 알 수 없으면 파일 크기 상한만큼 예약하며, 완료 후 실제 크기로 반영합니다. 사용자 한도나 디스크 여유가 부족하면 두 업로드 경로 모두 `507`로 응답합니다. 완료 후 약 2시간이 지난 영상은 프로젝트 또는 버전이 참조하는 동안 보존하며, 참조가 없으면 주기적으로 정리합니다. 여러 서버가 같은 데이터베이스에서 미디어를 처리할 때는 동일한 업로드 볼륨을 공유해야 합니다.

이 변경을 배포하기 전에 데이터베이스 마이그레이션 13–16을 적용하세요. 이미 프로젝트에 등록된 기존 영상은 계속 재생됩니다. 이전 버전에서 발급받은 미등록 영상 URL은 다시 업로드해 등록해야 합니다.

## 영상 분석 결과

AI 분석(Fusion) 결과는 `PUT /api/v1/projects/{projectId}/versions/{versionId}/analysis`에 `{"analysis": <Fusion payload v1.0>}`로 저장합니다. payload에는 영상 파일명·경로·전체 길이를 넣지 않고, 영상은 경로의 영상 버전(업로드 후 만든 버전)으로 연결합니다. 서버는 payload를 스키마대로 검증하고(정의되지 않은 필드는 400, 오류 문구에 문제 필드 위치 포함) 결과와 이벤트마다 서비스 ID를 부여해 저장합니다. payload의 `event_id`(E0001 등)는 재분석마다 다시 매겨지므로 검토 처리에는 서비스 이벤트 ID를 씁니다. 같은 버전에 다시 저장하면 새 결과가 현재 결과가 되고 이전 결과와 검토 기록은 이력으로 남습니다. 저장된 이벤트는 모두 검토 대기(`pending`)로 들어가며, 담당자는 `GET /api/v1/projects/{projectId}/analysis-reviews`에서 후보 구간·점수·음향 근거·전사문을 영상 버전 정보와 함께 보고 `PATCH .../analysis/events/{eventId}`로 `confirmed`·`dismissed`를 기록합니다. payload는 8 MiB까지 받습니다.

사용자가 직접 쓰는 이슈와 댓글은 AI 분석 검토와 별개로 저장합니다. 이슈는 영상 버전에 붙으며(`POST /api/v1/projects/{projectId}/versions/{versionId}/issues`), 제목·설명·선택 구간(`startMs`, `endMs`, 밀리초)·상태(`OPEN`, `RESOLVED`)와 작성자를 갖습니다. 목록은 `GET .../versions/{versionId}/issues` 또는 `GET .../projects/{projectId}/issues?versionId=&status=`로 보고, 단건 조회·수정·삭제는 `/api/v1/projects/{projectId}/issues/{issueId}`, 댓글은 그 아래 `/comments`와 `/comments/{commentId}`를 씁니다. 프로젝트를 볼 수 있는 팀원은 이슈와 댓글을 읽고 쓸 수 있고, 이슈는 작성자와 프로젝트 EDITOR·팀장·부팀장이 고치며 작성자와 팀장·부팀장이 지웁니다. 댓글은 작성자만 고치고 작성자와 팀장·부팀장이 지웁니다.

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
internal/global/security/      JWT, 비밀번호, 입력 검증
migrations/                    PostgreSQL 스키마 migration
```

## 검증

```sh
gofmt -w cmd internal
go build ./...
go vet ./...
go test ./...
docker compose config
```

분석 결과 저장소 테스트는 빈 PostgreSQL을 `SCENESPECT_TEST_DATABASE_URL`에 지정해야 실행되며(마이그레이션을 적용하므로 운영 DB는 쓰지 않습니다), 없으면 건너뜁니다.

Docker 데몬이 실행 중이면 `docker compose up --build`로 PostgreSQL, Redis, migration과 healthcheck까지 확인할 수 있습니다.

영상 버전 조회·추가·전환과 버전별 이슈·댓글의 요청·응답 예시는 [연동 문서](internal/docs/project-collaboration-api.md)를 참고하세요.
