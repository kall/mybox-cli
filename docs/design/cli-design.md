# CLI 설계

`mybox-cli`는 AI 에이전트가 MYBOX Open API를 쉽고 안전하게 호출하도록 돕는 CLI입니다.
사람도 쓸 수 있지만, 설계 우선순위는 **에이전트가 실수 없이 사용하는 것**입니다.

## 1. 설계 원칙

| # | 원칙 | 구체적 규칙 |
|---|---|---|
| P1 | 출력은 기계가 읽는다 | stdout에는 결과 JSON만 출력. 진행 상황과 경고는 stderr |
| P2 | 실패는 구조화한다 | 오류도 JSON(stderr)으로 출력하고, 의미 있는 종료 코드를 반환 |
| P3 | 대화형 입력이 없다 | 프롬프트, 페이저, 색상을 기본으로 끔. 확인이 필요하면 `--yes` 플래그 사용 |
| P4 | 스스로 설명한다 | `mybox-cli schema`로 전체 명령과 플래그, 출력 스키마를 JSON으로 제공 |
| P5 | 모든 API를 1:1로 노출한다 | API 20개마다 대응 명령 1개. 편의 명령은 그 위에 추가 |
| P6 | 경로를 쓸 수 있다 | `resourceId` 대신 `/문서/a.pdf` 같은 경로를 받아 내부에서 ID로 변환 |
| P7 | 되돌릴 수 없는 작업은 막는다 | 영구 삭제는 `--yes` 없이 실행하지 않음. 모든 쓰기 명령에 `--dry-run` 제공 |
| P8 | 토큰을 보호한다 | 토큰을 출력, 로그, 오류 메시지에 절대 넣지 않음 |

## 2. 명령 구조

```
mybox-cli
├── auth
│   ├── login          토큰 저장 (stdin 또는 --token-stdin)
│   ├── logout         저장한 토큰 삭제
│   └── status         토큰 유효성 확인 (storage 조회로 검증)
├── storage
│   ├── get            [API 1]  내 파일 속성 조회
│   └── set-trash-days [API 2]  휴지통 자동 삭제 주기 설정 (0|5|15|30|50)
├── ls [PATH|ID]       [API 3, 4]  목록 조회 (인자 없으면 루트)
├── stat <PATH|ID>     [API 5]  개별 속성 조회
├── mkdir <PATH>       [API 6]  폴더 생성 (-p: 중간 폴더도 생성)
├── upload <LOCAL> [REMOTE_DIR]   [API 7 + 스토리지 POST]
├── download <PATH|ID> [LOCAL]    [API 8 + 스토리지 GET]
├── url
│   ├── upload         [API 7]  업로드 URL만 발급 (전송은 하지 않음)
│   └── download       [API 8]  다운로드 URL만 발급
├── cp <SRC> <DST_DIR> [API 9]
├── rm <PATH|ID>...    [API 10] 휴지통으로 이동
├── mv <SRC> <DST_DIR> [API 11]
├── rename <PATH|ID> <NEW_NAME>   [API 12]
├── fav <PATH|ID>      [API 13]
├── unfav <PATH|ID>    [API 14]
├── search
│   ├── files          [API 15]
│   └── folders        [API 16]
├── trash
│   ├── ls             [API 17]
│   ├── restore <ID>   [API 18]
│   ├── rm <ID>        [API 19] 영구 삭제 (--yes 필요)
│   └── empty          [API 20] 휴지통 비우기 (--yes 필요)
├── api <METHOD> <PATH> [--data JSON]   원시 호출 (새 API 대비)
├── schema             명령 카탈로그를 JSON으로 출력
└── version
```

명령 이름은 Unix 관례(`ls`, `cp`, `mv`, `rm`)를 따릅니다. LLM이 이미 잘 아는 이름이므로 추측이 쉽습니다.

### 2.1 API ↔ 명령 대응표

| API | 명령 | 주요 플래그 |
|---|---|---|
| 1 GET /v1/drive/storage | `storage get` | |
| 2 PATCH /v1/drive/storage | `storage set-trash-days <N>` | |
| 3 GET /v1/drive/resources | `ls` | `--sort`, `--count`, `--cursor`, `--all` |
| 4 GET /v1/drive/folders/{id}/resources | `ls <PATH\|ID>` | 위와 같음 |
| 5 GET /v1/drive/resources/{id} | `stat` | |
| 6 POST /v1/drive/folders | `mkdir` | `-p`, `--parent-id` |
| 7 POST /v1/drive/files | `upload`, `url upload` | `--overwrite`, `--resume` |
| 8 GET /v1/drive/files/{id}/download | `download`, `url download` | `-o`, `--stdout` |
| 9 POST .../copy | `cp` | `--name`, `--overwrite` |
| 10 DELETE /v1/drive/resources/{id} | `rm` | |
| 11 POST .../move | `mv` | `--overwrite` |
| 12 POST .../rename | `rename` | |
| 13 POST .../favorite | `fav` | |
| 14 POST .../unfavorite | `unfav` | |
| 15 GET /v1/search/resources/files | `search files [QUERY]` | `--category`, `--from`, `--to`, `--date-field`, `--in`, `--all` |
| 16 GET /v1/search/resources/folders | `search folders [QUERY]` | `--path`, `--from`, `--to`, `--in`, `--all` |
| 17 GET /v1/drive/trash | `trash ls` | `--sort`, `--count`, `--cursor`, `--all` |
| 18 POST /v1/drive/trash/{id}/restore | `trash restore` | `--overwrite` |
| 19 DELETE /v1/drive/trash/{id} | `trash rm` | `--yes` |
| 20 DELETE /v1/drive/trash | `trash empty` | `--yes` |

테스트에서 이 표와 `api/openapi.yaml`의 operation 목록을 비교합니다. 명령이 없는 API가 있으면 테스트가 실패합니다.

## 3. 대상 지정: 경로와 ID

모든 대상 인자(`stat`, `rm`, `mv` 등)는 MYBOX 경로나 resourceId를 받습니다. CLI는 인자 문자열 하나를 보고 어느 쪽인지 정해야 합니다.

실측 결과 resourceId는 `bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww` 형식의 base64 문자열이고, **`/`로 시작할 수 없습니다**([실측 기록](../research/verification-log.md#resourceid-구조-문서에-없음)).

**ID 지정 방식 후보** (A로 결정, 2026-11-18)

| 방식 | 예 | 장점 | 단점 |
|---|---|---|---|
| A. 자동 구분 | `stat /문서/a.pdf`, `stat bnZfZHJp...` | 입력이 짧음. API 응답의 ID를 그대로 붙여 쓸 수 있음 | `문서/a.pdf`처럼 `/`를 빠뜨린 경로를 ID로 오해할 수 있음 |
| B. `id:` 접두사 필수 | `stat id:bnZfZHJp...` | 의도가 분명함 | 에이전트가 접두사를 자주 빠뜨림. 응답 ID를 그대로 쓸 수 없음 |
| C. `--id` 플래그 | `stat --id bnZfZHJp...` | 명시적 | 인자가 여러 개인 `mv`, `cp`에서 어색함 |

**결정: A + 검증 + `id:` 선택 허용**

| 입력 | 해석 |
|---|---|
| `/`로 시작 | 경로 |
| `id:`로 시작 | 접두사를 뺀 나머지를 ID로 사용 (명시하고 싶을 때) |
| 그 외, base64 문자(`A-Za-z0-9+=_-`)로만 구성 | ID (`/`가 들어간 ID는 `id:` 접두사 필요) |
| 그 외 (한글, 공백, `.` 포함 등) | 오류 `CLI_INVALID_TARGET`, 힌트: "경로는 /로 시작해야 합니다" |

`문서/a.pdf`는 `.`과 한글 때문에 오류가 됩니다. `docs/a`처럼 base64 문자만으로 된 상대 경로는 ID로 해석되어 404가 납니다. 이때 오류 힌트에 "경로라면 /docs/a 를 사용하세요"를 넣습니다.

### 경로 → ID 변환 방법

1. 루트 목록(`GET /v1/drive/resources`)에서 첫 구간 이름을 찾음
2. 폴더 목록(`GET /v1/drive/folders/{id}/resources`)으로 한 단계씩 내려감
3. 결과를 프로세스 안 캐시에 저장 (한 번 실행하는 동안만)

검색 API(`path=`)를 쓰면 한 번에 찾을 수 있지만, 분당 30회 한도가 있고 검색 인덱스 반영이 늦을 수 있습니다. 그래서 목록 순회를 기본으로 하고 검색은 쓰지 않습니다.

같은 이름이 여러 개 있으면 오류(`AMBIGUOUS_PATH`, 종료 코드 2)를 내고 후보 ID를 출력합니다.

## 4. 출력 형식

### 4.1 성공

- 기본: API 응답 JSON을 그대로 출력(한 줄 compact)
- `--pretty`: 들여쓰기한 JSON
- `--format table`: 사람용 표 (TTY일 때도 자동으로 바꾸지 않음. 출력이 예측 가능해야 함)
- `--jq <expr>`: gojq로 결과를 필터링 (에이전트의 토큰 사용량을 줄임)
- `--all`: 모든 페이지를 순회해서 `resources`를 합친 결과를 출력
- `--ndjson`: `--all`과 함께 쓰면 항목마다 한 줄씩 스트리밍

본문이 없는 응답(삭제·영구 삭제의 204, 이동·복원의 200)은 CLI가 결과를 만들어 출력합니다.

```json
{"ok":true,"action":"move","resourceId":"hV3s...","parentId":"Kd7Z..."}
```

### 4.2 실패

stderr에 다음 형식으로 출력합니다.

```json
{
  "error": {
    "code": "PLAT-409",
    "httpStatus": 409,
    "message": "CONFLICT",
    "hint": "같은 이름이 있습니다. 덮어쓰려면 --overwrite를 사용하세요.",
    "requestId": "f47ac10b-...",
    "retryable": false
  }
}
```

CLI 자체 오류는 `CLI_` 접두사를 씁니다(예: `CLI_NOT_FOUND_PATH`, `CLI_AMBIGUOUS_PATH`, `CLI_NO_TOKEN`).
`hint`는 에이전트가 다음 행동을 고를 수 있도록 구체적으로 씁니다.

### 4.3 종료 코드

| 코드 | 의미 |
|---|---|
| 0 | 성공 |
| 1 | 알 수 없는 오류 |
| 2 | 잘못된 사용법 (플래그, 인자, 모호한 경로) |
| 3 | 인증 실패 (401, 토큰 없음) |
| 4 | 권한 없음 (403) |
| 5 | 대상 없음 (404, 경로를 찾지 못함) |
| 6 | 충돌 (409) |
| 7 | 한도 초과 (429, 재시도 후에도 실패) |
| 8 | 서버 오류 (5xx, 재시도 후에도 실패) |
| 9 | 용량 부족 (507) |
| 10 | 확인 필요 (`--yes` 없이 위험한 명령 실행) |

## 5. 인증과 설정

### 5.1 토큰 우선순위

토큰은 환경 변수와 OS 자격 증명 저장소에서만 읽습니다. 평문 파일에는 저장하지 않습니다.

1. `MYBOX_TOKEN` 환경 변수 (CI, 컨테이너, 에이전트 샌드박스용)
2. OS 자격 증명 저장소 (`auth login`으로 저장)
   - macOS: Keychain
   - Windows: Credential Manager
   - Linux: Secret Service (GNOME Keyring, KWallet 등)

둘 다 없으면 `CLI_NO_TOKEN`(종료 코드 3)을 반환합니다. 힌트에 두 가지 설정 방법을 넣습니다.
Secret Service가 없는 Linux 서버에서는 `auth login`이 실패합니다. 이때는 `MYBOX_TOKEN`을 쓰라고 안내합니다.

- `--token <값>` 플래그는 만들지 않습니다. 셸 기록과 프로세스 목록에 토큰이 남기 때문입니다.
- `auth login`은 stdin으로 토큰을 받습니다: `printf %s "$PAT" | mybox-cli auth login --token-stdin`
- `auth login`은 만료일도 받습니다(`--expires-in 90d` 또는 `--expires-at 2027-02-16`). Open API로는 만료일을 조회할 수 없기 때문입니다. 만료일은 토큰과 함께 자격 증명 저장소에 저장합니다.
- `auth status`는 `source`(`env` 또는 `keyring`), `valid`, `expiresAt`, `daysLeft`만 출력합니다. 토큰 값은 출력하지 않습니다.
- 만료 7일 전부터 모든 명령이 stderr에 경고를 출력합니다.
- 토큰 자동 발급은 공식 방법이 없어 지원하지 않습니다([조사 결과](../research/token-issuance.md)).
- 개발용 `.env`의 `NAVER_TOKEN`은 실측과 E2E 테스트 코드에서만 읽습니다. CLI 본체는 읽지 않습니다.

### 5.2 설정 파일

`$XDG_CONFIG_HOME/mybox-cli/config.yaml` (Windows는 `%AppData%\mybox-cli\config.yaml`)

```yaml
base_url: https://open-api.mybox.naver.com   # 테스트용으로 바꿀 수 있음
timeout: 60s
retry:
  max_attempts: 4
  base_delay: 1s
output:
  pretty: false
```

모든 값은 `MYBOX_` 환경 변수로 덮어쓸 수 있습니다(예: `MYBOX_BASE_URL`).

## 6. 안정성

### 6.1 재시도

- 대상: 429, 423, 500, 502, 503, 네트워크 오류
- 방식: 지수 백오프 + 지터 (1s, 2s, 4s, 최대 4회)
- `Retry-After` 헤더가 있으면 초 단위 정수와 HTTP 날짜 모두 그 값을 따름
- **쓰기 요청 재시도 규칙**: 멱등인 요청(GET, 즐겨찾기, PATCH, DELETE)만 자동 재시도합니다. 폴더 생성, 복사, 업로드 URL 발급은 429일 때만 재시도합니다(서버가 요청을 처리하지 않았다는 것이 확실하므로).
- Body를 다시 만들 수 없는 요청(`GetBody == nil`)은 재시도하지 않습니다. 재시도하면 빈 본문이 전송될 수 있기 때문입니다.

### 6.2 클라이언트 측 속도 제한

`--all`로 검색 페이지를 순회할 때 분당 30회를 넘지 않도록 토큰 버킷(`golang.org/x/time/rate`)으로 호출 간격을 조절합니다. 페이지 응답의 `nextCursor`가 이전 값과 같으면 오류로 끝내 무한 순회를 막습니다.

### 6.3 위험한 작업

| 명령 | 보호 장치 |
|---|---|
| `trash rm`, `trash empty` | `--yes` 필수. 없으면 종료 코드 10과 실행될 내용 출력 |
| `rm`(휴지통 이동) | 복원 가능하므로 확인 없음. 여러 대상이면 결과를 항목별로 출력 |
| 모든 쓰기 명령 | `--dry-run`: API 쓰기 요청을 보내지 않고 보낼 요청(`requests`)과 로컬 쓰기 계획(`actions`: keyring, 파일)을 출력. 조회 요청은 보냄 |
| `--overwrite` | 기본값 false. 명시할 때만 덮어씀 |
| `cp` | 대상 폴더를 생략할 수 없음. 요청 바디에 항상 `parentId`를 넣음 (바디를 비우면 서버가 루트에 복사함, 실측) |
| `stat` | 휴지통에 있는 항목도 200이 옴(실측). `parentId`가 휴지통 내부 폴더이면 결과에 `"inTrash": true`를 추가하는 방법을 검토 |

## 7. 업로드와 다운로드

### 7.1 `upload`

1. 로컬 파일 크기 확인 → `storage.maxFileBytes`보다 크면 미리 실패 (요금제마다 다름. 실측 계정은 10GiB)
   - **`fileSize`는 반드시 `os.Stat`으로 얻은 실제 크기를 보냅니다.** 작게 보내면 서버가 내용을 잘라서 저장하고 성공으로 응답합니다(실측)
   - 전송 중 파일이 바뀌지 않았는지 확인합니다(전송 전후 크기와 수정 시각 비교)
2. 대상 폴더 경로 → `parentId` 변환
3. `POST /v1/drive/files`로 `uploadUrl` 발급
4. `uploadUrl`에 `multipart/form-data`(`Filedata`)로 스트리밍 전송 (`io.Pipe`로 파일 전체를 메모리에 올리지 않음). `Authorization` 헤더를 보내지 않음(토큰 노출 방지, 필요 없음)
   - 스토리지 응답 `{resourceId, name, fileSize}`의 `fileSize`가 로컬 크기와 다르면 오류로 처리
   - 스토리지 오류는 `{"message":"..."}` 형식이라 `PLAT-*`가 아님. `CLI_UPLOAD_FAILED`로 바꿔서 출력
5. 진행률은 stderr에 출력 (`--quiet`로 끔)
6. 결과: 업로드한 파일의 속성 JSON

여러 파일과 폴더 재귀 업로드(`-r`)는 2단계 기능입니다.
이어올리기(`--resume`)는 실측에서 동작을 재현하지 못했습니다(V4). 1차 범위에서 제외하고, 실패하면 처음부터 다시 올립니다.

### 7.2 `download`

1. 경로 → `fileId` 변환
2. `GET .../download`로 `downloadUrl` 발급 (1회용이므로 재시도할 때는 URL을 새로 발급)
3. 스트리밍으로 받아 임시 파일에 쓴 뒤 이름 변경 (중간에 실패해도 깨진 파일이 남지 않음)
4. `-o -` 또는 `--stdout`이면 stdout으로 바이너리 출력 (이때 결과 JSON은 stderr)

## 8. 에이전트 지원 기능

| 기능 | 설명 |
|---|---|
| `mybox-cli schema` | 모든 명령, 인자, 플래그, 종료 코드, 출력 예시를 JSON으로 출력. 에이전트가 처음 한 번 읽으면 됨 |
| `mybox-cli <cmd> --help` | 예시를 반드시 포함 |
| `--jq` | 필요한 필드만 출력해서 컨텍스트 토큰을 줄임 |
| `--dry-run` | 실행 전에 계획을 확인 |
| 결정적 출력 | 같은 입력이면 같은 형식. 시간 형식은 API 원본 유지 |
| `AGENTS.md` 스니펫 | README에 에이전트용 사용 안내 블록 제공 (Claude Code 스킬 파일 포함 검토) |

MCP 서버 모드(`mybox-cli mcp`)는 범위 밖입니다. CLI가 안정된 뒤 검토합니다.
