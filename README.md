# mybox-cli

네이버 MYBOX Open API를 감싼 Go CLI입니다. AI 에이전트(Claude Code, Codex, Gemini 등)가 셸 명령으로 MYBOX 파일을 조회하고 관리하도록 돕습니다.

- MYBOX Open API **20개 전체**를 명령으로 제공
- stdout은 결과 JSON, 오류는 stderr의 구조화된 JSON과 종료 코드
- 경로(`/문서/a.pdf`)나 resourceId로 대상 지정
- Linux, macOS, Windows (amd64, arm64) 단일 바이너리

## 설치

릴리즈 압축 파일을 받아 풀고, 안에 있는 설치 스크립트를 실행합니다. 관리자 권한은 필요 없습니다. 새 버전도 같은 방법으로 설치합니다(덮어씁니다). 설치 스크립트는 실행 파일과 함께 **에이전트 skill(SKILL.md)도 설치**합니다.

| OS | 압축 파일 | 설치 스크립트 |
|---|---|---|
| Linux | `mybox-cli_<버전>_linux_amd64.tar.gz`, `..._linux_arm64.tar.gz` | `install.sh` |
| macOS | `mybox-cli_<버전>_darwin_amd64.tar.gz`, `..._darwin_arm64.tar.gz` (Apple 실리콘은 arm64) | `install.sh` |
| Windows | `mybox-cli_<버전>_windows_amd64.zip`, `..._windows_arm64.zip` | `install.cmd` (또는 `install.ps1`) |

파일은 [릴리즈 페이지](https://github.com/kall/mybox-cli/releases)에서 받습니다. 저장소가 비공개인 동안에는 브라우저로 로그인해서 받거나 `gh`로 받습니다.

```sh
gh release download --repo kall/mybox-cli --pattern '*linux_amd64.tar.gz' --pattern checksums.txt
```

### Linux, macOS

```sh
sha256sum -c --ignore-missing checksums.txt   # macOS: shasum -a 256 -c --ignore-missing checksums.txt
mkdir mybox-cli && tar -xzf mybox-cli_<버전>_linux_amd64.tar.gz -C mybox-cli
./mybox-cli/install.sh
```

`install.sh`가 하는 일:

1. `mybox-cli`를 `~/.local/bin`에 복사합니다. 다른 곳에 두려면 `--dir <디렉터리>`를 주거나 `MYBOX_CLI_INSTALL_DIR`을 설정합니다.
2. macOS에서는 격리 속성(`com.apple.quarantine`)을 지웁니다. 실행 파일에 코드 서명이 없어서, 지우지 않으면 Gatekeeper가 실행을 막습니다.
3. `mybox-cli version`으로 실행되는지 확인합니다.
4. `mybox-cli skill install`로 에이전트 skill을 `~/.claude/skills/mybox-cli/SKILL.md`에 설치합니다. 건너뛰려면 `--no-skill`을 줍니다.
5. 설치 디렉터리가 `PATH`에 없으면, 셸 설정 파일에 더할 줄을 알려 줍니다.

### Windows

zip을 풀고, 푼 폴더에서 터미널(PowerShell 또는 명령 프롬프트)로 실행합니다.

```powershell
Expand-Archive mybox-cli_<버전>_windows_amd64.zip -DestinationPath mybox-cli
.\mybox-cli\install.cmd
```

`install.cmd`는 실행 정책과 상관없이 `install.ps1`을 실행합니다. 옵션은 `install.ps1`과 같습니다: `-Dir <디렉터리>`, `-NoSkill`, `-NoPath`.

`install.ps1`이 하는 일:

1. `mybox-cli.exe`를 `%LOCALAPPDATA%\Programs\mybox-cli`에 복사합니다(`-Dir` 또는 `MYBOX_CLI_INSTALL_DIR`로 바꿀 수 있습니다).
2. 인터넷에서 받은 파일 표시를 지웁니다(`Unblock-File`). SmartScreen이 실행을 막지 않게 하기 위해서입니다.
3. `mybox-cli version`으로 실행되는지 확인합니다.
4. `mybox-cli skill install`로 에이전트 skill을 설치합니다(`-NoSkill`로 건너뜁니다).
5. 설치 디렉터리를 사용자 `PATH`에 더합니다(`-NoPath`로 건너뜁니다). 새 터미널부터 적용됩니다.

### 설치 뒤

사람이 한 번 토큰을 저장합니다(아래 "인증"). 에이전트는 이 단계를 할 수 없습니다.

### Go로 설치

`go install`은 실행 파일만 설치합니다. skill은 따로 설치합니다. 저장소가 비공개인 동안에는 `GOPRIVATE=github.com/kall/*`가 필요합니다.

```sh
go install github.com/kall/mybox-cli/cmd/mybox-cli@latest
mybox-cli skill install
```

## 인증

1. MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리에서 토큰을 발급합니다(유효기간 30~180일).
2. 다음 중 하나로 설정합니다.

```sh
# 환경 변수 (CI, 컨테이너, 에이전트 샌드박스)
export MYBOX_TOKEN=mbx_pat_...

# OS 자격 증명 저장소 (macOS Keychain, Windows Credential Manager, Linux Secret Service)
mybox-cli auth login --token-stdin --expires-in 90d
# 토큰을 붙여 넣고 Enter 다음 Ctrl+D (Windows: Enter, Ctrl+Z, Enter)

mybox-cli auth status
```

토큰은 평문 파일에 저장하지 않습니다. 만료일을 주면 만료 7일 전부터 stderr에 경고합니다. 토큰을 자동으로 발급하는 공식 방법은 없습니다([조사 결과](docs/research/token-issuance.md)).

## 사용 예

```sh
mybox-cli storage get --jq '{usedBytes, quotaBytes}'
mybox-cli ls /문서 --all -r --jq '.resources[].name'
mybox-cli ls /문서 --format table
mybox-cli mkdir -p /업무/2026/11
mybox-cli upload ./report.pdf /업무/2026/11
mybox-cli download /업무/2026/11/report.pdf ./out/
mybox-cli search files '회의록 pdf' --from 2026-01-01 --in /업무
mybox-cli cp /업무/2026/11/report.pdf /백업
mybox-cli mv /받은파일/a.pdf /업무
mybox-cli rename /업무/a.pdf b.pdf
mybox-cli rm /임시/a.txt          # 휴지통으로 이동
mybox-cli trash ls
mybox-cli trash restore <resourceId>
mybox-cli trash empty --yes        # 영구 삭제는 --yes 필요
mybox-cli mkdir /새폴더 --dry-run   # 보낼 요청과 로컬 작업만 출력
```

## 명령

| 명령 | 설명 | API |
|---|---|---|
| `ls [경로\|ID]` | 폴더 목록 (인자 없으면 루트) | GET /v1/drive/resources, /folders/{id}/resources |
| `stat <대상>` | 속성 조회 | GET /v1/drive/resources/{id} |
| `mkdir [-p] <경로>` | 폴더 생성 | POST /v1/drive/folders |
| `upload <로컬> [폴더]` | 파일 업로드 | POST /v1/drive/files + 스토리지 |
| `download <대상> [로컬]` | 파일 다운로드 (`-`이면 stdout) | GET /v1/drive/files/{id}/download + 스토리지 |
| `cp <원본> <폴더>` | 복사 | POST .../copy |
| `mv <원본> <폴더>` | 이동 | POST .../move |
| `rename <대상> <새 이름>` | 이름 변경 | POST .../rename |
| `rm <대상>...` | 휴지통으로 이동 | DELETE /v1/drive/resources/{id} |
| `fav`, `unfav <대상>...` | 즐겨찾기 표시/해제 | POST .../favorite, .../unfavorite |
| `search files [검색어]` | 파일 검색 (분당 30회) | GET /v1/search/resources/files |
| `search folders [검색어]` | 폴더 검색 | GET /v1/search/resources/folders |
| `trash ls` | 휴지통 목록 | GET /v1/drive/trash |
| `trash restore <ID>...` | 복원 | POST /v1/drive/trash/{id}/restore |
| `trash rm <ID>... --yes` | 영구 삭제 | DELETE /v1/drive/trash/{id} |
| `trash empty --yes` | 휴지통 비우기 | DELETE /v1/drive/trash |
| `storage get` | 용량, 파일 수 | GET /v1/drive/storage |
| `storage set-trash-days <N>` | 휴지통 자동 삭제 주기 | PATCH /v1/drive/storage |
| `url upload`, `url download` | 전송 URL만 발급 | POST /v1/drive/files, GET .../download |
| `auth login\|logout\|status` | 토큰 관리 | |
| `api <METHOD> <PATH>` | 원시 호출 | 임의 |
| `schema` | 전체 명령 카탈로그 JSON | |
| `skill print`, `skill install` | 에이전트 skill 출력, 설치 | |

전역 플래그: `--jq <식>`, `-r/--raw`, `--pretty`, `--format json|table`, `--dry-run`, `-q/--quiet`, `--timeout`

## 대상 지정

- `/`로 시작하면 경로입니다. 루트는 `/`입니다.
- 그 외는 resourceId입니다. API 응답의 값을 그대로 쓰고, `id:` 접두사는 붙여도 됩니다.
- `/`를 빠뜨린 경로(예: `문서/a.pdf`)는 오류(종료 코드 2)로 처리하고 올바른 형식을 안내합니다.

## 종료 코드

| 코드 | 의미 |
|---|---|
| 0 | 성공 |
| 1 | 알 수 없는 오류 |
| 2 | 잘못된 사용법 (플래그, 인자, 모호한 경로, 400) |
| 3 | 인증 실패 (401, 토큰 없음) |
| 4 | 권한 없음 (403) |
| 5 | 대상 없음 (404, 경로 없음) |
| 6 | 충돌 (409, 로컬 파일 있음) |
| 7 | 한도 초과 (429, 재시도 후에도 실패) |
| 8 | 서버·네트워크 오류 (5xx) |
| 9 | 용량 부족 (507) |
| 10 | 확인 필요 (`--yes` 없이 영구 삭제) |

오류 출력 예:

```json
{"error":{"code":"PLAT-409","httpStatus":409,"message":"CONFLICT","hint":"같은 이름이 이미 있습니다. 덮어쓰려면 --overwrite를, 다른 이름을 쓰려면 --name을 사용하세요.","requestId":"...","retryable":false}}
```

## AI 에이전트에서 쓰기

에이전트용 사용 규칙은 skill 문서([skills/mybox-cli/SKILL.md](skills/mybox-cli/SKILL.md))에 있습니다. 이 문서는 실행 파일 안에 들어 있어서 skill과 CLI의 버전이 항상 같습니다. 설치 스크립트가 skill도 설치합니다.

```sh
mybox-cli skill install                 # ~/.claude/skills/mybox-cli/SKILL.md (Claude Code)
mybox-cli skill install --dir <경로>    # 다른 에이전트의 skill 디렉터리
mybox-cli skill print                   # 내용만 출력 (AGENTS.md 등에 붙여 넣을 때)
```

- CLI를 새 버전으로 바꾸면 `mybox-cli skill install`을 다시 실행합니다. 설치 스크립트는 자동으로 실행합니다.
- 설치한 SKILL.md를 직접 고치면 다음 설치 때 덮어쓰지 않고 종료 코드 6으로 멈춥니다. 덮어쓰려면 `--force`를 줍니다.

## 설정

| 환경 변수 | 설명 |
|---|---|
| `MYBOX_TOKEN` | 개인 액세스 토큰 |
| `MYBOX_TOKEN_EXPIRES_AT` | 환경 변수 토큰의 만료일 `YYYY-MM-DD` (선택) |
| `MYBOX_BASE_URL` | API 주소 (기본 `https://open-api.mybox.naver.com`) |
| `MYBOX_TIMEOUT` | 요청 1건의 제한 시간 (예: `30s`) |
| `MYBOX_RETRY_MAX_ATTEMPTS` | 최대 시도 횟수 (기본 4) |
| `MYBOX_CONFIG` | 설정 파일 경로 (기본 `~/.config/mybox-cli/config.yaml`) |

설정 파일 예:

```yaml
base_url: https://open-api.mybox.naver.com
timeout: 60s
retry:
  max_attempts: 4
  base_delay: 1s
output:
  pretty: false
```

## 제한 사항

- 암호 폴더와 공유받은 폴더는 Open API가 지원하지 않습니다.
- API 사용 한도: 검색 분당 30회, 그 외 API별 분당 240회, 다운로드 하루 50,000회 (2026-12-31까지 모든 요금제 같음).
- 폴더 재귀 업로드·다운로드와 이어올리기는 아직 지원하지 않습니다.
- 휴지통에 있는 항목도 `stat`으로 조회됩니다(API 동작). 이때 `parentId`는 휴지통 내부 폴더입니다.

## 개발

개발 도구는 [mise](https://mise.jdx.dev/)로 관리합니다(`mise.toml`).

```sh
mise install
mise exec -- go generate ./...      # api/openapi.yaml → internal/apiclient
mise exec -- go test ./...          # 가짜 MYBOX 서버로 테스트
mise exec -- golangci-lint run ./...
mise exec -- goreleaser release --snapshot --clean   # 6개 플랫폼 빌드

# 실서버 E2E (실제 계정의 /mybox-cli-test 폴더 안에서만 작업)
MYBOX_E2E_TOKEN=mbx_pat_... mise exec -- go test -tags e2e ./internal/cli/ -run E2E -v
```

릴리즈: `master`에서 `vX.Y.Z` 태그를 push하면 GitHub Actions가 goreleaser로 릴리즈를 만듭니다.

## 문서

| 문서 | 내용 |
|---|---|
| [docs/research/mybox-open-api.md](docs/research/mybox-open-api.md) | API 조사: 인증, 한도, 공통 규칙, 엔드포인트 20개 상세 |
| [docs/research/verification-log.md](docs/research/verification-log.md) | 실제 토큰으로 확인한 결과 |
| [docs/research/token-issuance.md](docs/research/token-issuance.md) | 토큰 자동 발급 가능성 조사 |
| [api/openapi.yaml](api/openapi.yaml) | OpenAPI 3.0 명세 (코드 생성의 원본) |
| [docs/design/cli-design.md](docs/design/cli-design.md) | CLI 설계 |
| [docs/design/tech-stack-and-release.md](docs/design/tech-stack-and-release.md) | 기술 스택, 릴리즈 |
| [skills/mybox-cli/SKILL.md](skills/mybox-cli/SKILL.md) | AI 에이전트용 skill (실행 파일에 내장) |

## 라이선스

MIT
