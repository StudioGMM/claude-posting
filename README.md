# claude-posting

사진 분석 기반 블로그 포스팅 초안 자동 생성 -- macOS 메뉴바 위젯

## 기능

- **사진 분석 DB 연동**: [claude-photo](https://github.com/StudioGMM/claude-photo)의 SQLite DB에서 분석된 사진 메타데이터(라벨, 점수, EXIF) 읽기
- **포스팅 초안 생성**: Claude CLI 스킬이 사진 분석 결과를 기반으로 블로그 포스팅 초안을 자동 생성하여 저장
- **드래프트 버전 관리**: 같은 주제(그룹)의 초안을 버전별로 관리, 자동 프루닝 (최대 8버전)
- **웹 UI**: 3패널 레이아웃 (초안 목록 / PC 미리보기 / 모바일 미리보기 + 키워드 메타)
- **SEO/GEO 점수**: C-Rank, D.I.A.+, VIEW 탭, 큐:(Naver AI), GEO(ChatGPT/Claude) 알고리즘별 체크리스트 자동 분석
- **키워드 분석**: 검색량/순위 조회 프록시, 과거 포스팅 이력 검색 (Notion 연동)
- **내보내기**: 본문 텍스트(.txt) / 사진 폴더를 데스크탑에 저장
- **SSE 실시간 갱신**: 초안 저장 시 브라우저 자동 새로고침
- **macOS 메뉴바 위젯**: systray로 상태 표시, 브라우저 열기

## 요구 사항

- macOS (systray, launchctl)
- Go 1.21+
- [claude-photo](https://github.com/StudioGMM/claude-photo) — 사진 분석 DB 제공 (선택: 없으면 빈 사진 목록)

### 선택 연동

- **키워드 API 서버** — 검색량/순위 조회용 (포트 7751, 별도 구성)
- **Notion API** — 과거 포스팅 이력 검색용

## 설치

```bash
git clone https://github.com/StudioGMM/claude-posting.git
cd claude-posting
```

## 설정

환경변수로 경로와 API를 설정합니다. 미설정 시 기본값이 사용됩니다.

| 환경변수 | 설명 | 기본값 |
|---------|------|--------|
| `SLIM_PHOTOS_DIR` | AI 분석용 축소 사진 경로 | `~/Photos/FTP/photos-slim` |
| `PHOTO_DB_PATH` | claude-photo의 SQLite DB 경로 | 실행 파일 상위의 `PHOTO/photos.db` |
| `POSTING_DATA_DIR` | drafts/, drafts.db, ui/ 저장 경로 | 실행 파일 위치 |
| `POSTING_LOG_DIR` | 로그 파일 저장 디렉토리 | 실행 파일 위치 |
| `KW_API_URL` | 키워드 검색량/순위 API 서버 URL | `http://localhost:7751` |
| `NOTION_API_TOKEN` | Notion API 토큰 (과거 글 검색용) | 미설정 시 `.env` 파일에서 로드 |
| `NOTION_CONTENT_DB_ID` | Notion 콘텐츠 DB ID | 미설정 시 기능 비활성 |
| `ENV_FILE_PATH` | .env 파일 경로 (NOTION_API_TOKEN 폴백) | `.env` |

### 환경변수 설정 예시

```bash
export SLIM_PHOTOS_DIR="/Volumes/MyDrive/FTP/photos-slim"
export PHOTO_DB_PATH="/path/to/photos.db"
export POSTING_DATA_DIR="$HOME/claude-posting-data"
export KW_API_URL="http://localhost:7751"
export NOTION_API_TOKEN="ntn_xxxxxxxxxxxx"
export NOTION_CONTENT_DB_ID="13dea5e4-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
```

## 빌드

```bash
make build
```

빌드 결과물: `claude-posting` (macOS 코드사인 포함)

## 실행

```bash
./claude-posting
```

실행하면 macOS 메뉴바에 `🟢 포스팅` 아이콘이 나타납니다.

- HTTP 서버가 포트 7761에서 대기
- 브라우저에서 `http://localhost:7761/` 접속

## LaunchAgent 등록 (자동 시작)

### Step 1: plist 파일 복사

```bash
cp com.claude.posting.plist ~/Library/LaunchAgents/
```

### Step 2: plist 내 경로 수정

`~/Library/LaunchAgents/com.claude.posting.plist` 파일을 열어 `ProgramArguments`와 `EnvironmentVariables`의 경로를 환경에 맞게 수정합니다.

### Step 3: 서비스 등록

```bash
launchctl load ~/Library/LaunchAgents/com.claude.posting.plist
```

### 관리 명령어

```bash
# 서비스 시작
launchctl start com.claude.posting

# 서비스 중지
launchctl stop com.claude.posting

# 서비스 해제
launchctl unload ~/Library/LaunchAgents/com.claude.posting.plist

# 상태 확인
launchctl list | grep claude.posting
```

### 중복 실행 방지

LaunchAgent로 등록한 경우, 수동 실행(`./claude-posting`)과 동시에 실행되지 않도록 주의합니다. 포트 7761이 이미 사용 중이면 서버 시작에 실패합니다.

## API 엔드포인트

| 메서드 | 경로 | 설명 |
|--------|------|------|
| GET | `/health` | 헬스 체크 |
| GET | `/` | 메인 UI로 리다이렉트 |
| GET | `/포스팅` | 메인 UI (사진 목록 + 초안 목록 + 미리보기) |
| GET | `/posting/photos` | 분석된 사진 목록 JSON (`?unused=1` 미사용 사진만) |
| GET | `/posting/img/{file}` | 이미지 서빙 (prefix 매칭 지원) |
| GET | `/posting/photo-meta` | 사진 메타데이터 조회 (`?files=DSC04925.jpg,DSC04926.jpg`) |
| POST | `/posting/draft/save` | 초안 저장 (title, body, tags, photos) |
| GET | `/posting/drafts` | 저장된 초안 목록 JSON |
| GET | `/posting/draft/{id}` | 초안 상세 HTML (`?fmt=json` JSON) |
| DELETE | `/posting/draft-group/{id}` | 그룹 전체 삭제 (hidden=true) |
| GET | `/posting/events` | SSE 실시간 이벤트 스트림 |
| GET | `/posting/kw-volume` | 키워드 검색량 프록시 (`?q=키워드1,키워드2`) |
| GET | `/posting/kw-rank` | 키워드 순위 프록시 (`?q=키워드1,키워드2`) |
| GET | `/posting/kw-history` | Notion 과거 포스팅 이력 검색 (`?q=키워드`) |
| POST | `/posting/export/body/{id}` | 본문 .txt 데스크탑 저장 |
| POST | `/posting/export/photos/{id}` | 사진 폴더 데스크탑 저장 |

## 라이선스

MIT License
