# mybox-cli

네이버 MYBOX Open API를 감싼 Go CLI입니다. AI 에이전트(Claude Code, Codex, Gemini 등)가 셸 명령으로 MYBOX 파일을 조회하고 관리하도록 돕습니다.

> 상태: **설계 단계**. 아직 코드가 없습니다.

## 목표

- MYBOX Open API **20개 전체**를 명령으로 제공
- 에이전트가 쓰기 쉬운 출력: stdout은 JSON, 오류는 구조화된 JSON과 종료 코드
- 경로(`/문서/a.pdf`)로 대상을 지정 (내부에서 `resourceId`로 변환)
- Linux, macOS, Windows (amd64, arm64) 단일 바이너리 배포

## 사용 예 (계획)

```sh
printf %s "$MYBOX_PAT" | mybox-cli auth login --token-stdin
mybox-cli storage get --jq '.usedBytes'
mybox-cli ls /문서 --all --jq '.resources[].name'
mybox-cli upload ./report.pdf /문서/2026
mybox-cli search files "회의록 pdf" --from 2026-01-01
mybox-cli download /문서/2026/report.pdf -o ./report.pdf
mybox-cli trash empty --yes
```

## 문서

| 문서 | 내용 |
|---|---|
| [docs/research/mybox-open-api.md](docs/research/mybox-open-api.md) | API 조사: 인증, 한도, 공통 규칙, 엔드포인트 20개 상세, 실측 필요 항목 |
| [docs/research/token-issuance.md](docs/research/token-issuance.md) | 토큰 자동 발급 가능성 조사 (결론: 공식 방법 없음) |
| [docs/research/verification-log.md](docs/research/verification-log.md) | 실제 토큰으로 확인한 결과 (ID 구조, type 값 등) |
| [api/openapi.yaml](api/openapi.yaml) | 문서를 바탕으로 작성한 OpenAPI 3.0 명세 (코드 생성의 원본) |
| [docs/design/cli-design.md](docs/design/cli-design.md) | 명령 구조, API 대응표, 출력과 종료 코드, 인증, 재시도, 안전장치 |
| [docs/design/tech-stack-and-release.md](docs/design/tech-stack-and-release.md) | 개발 도구, 라이브러리, 디렉터리 구조, goreleaser 멀티플랫폼 릴리즈, 테스트 |

## 개발 환경

개발 도구는 [mise](https://mise.jdx.dev/)로 관리합니다(`mise.toml`).

```sh
mise install
mise exec -- go version   # go1.27.4
```

## 구현 계획

| 단계 | 내용 | 완료 기준 |
|---|---|---|
| 0. 기반 | `go mod init`, 디렉터리 구조, cobra 뼈대, oapi-codegen 생성, golangci-lint, goreleaser snapshot 빌드 | 6개 플랫폼 바이너리 빌드 성공 |
| 1. 실측 | 실제 토큰으로 문서의 모호한 항목(V1~V12) 확인 → `docs/research/verification-log.md` 기록, 명세 수정 | `x-unverified` 항목 정리 |
| 2. 코어 | 인증, HTTP 클라이언트(재시도, 오류 변환), 출력 계층, 페이지 순회 | 단위 테스트 통과 |
| 3. 전체 API | 20개 API 명령 + `api` 원시 호출 + `schema` | 대응표 테스트 통과 (누락 0) |
| 4. 편의 기능 | 경로 변환, `upload`/`download` 스트리밍, `mkdir -p`, `--jq`, `--dry-run` | testscript 시나리오 통과 |
| 5. 릴리즈 | CI, 태그 릴리즈, README 사용법, 에이전트용 안내(AGENTS.md 스니펫) | `v0.1.0` 배포 |
| 6. 이후 | 재귀 업로드·다운로드, 이어올리기, Homebrew/Scoop, 서명, MCP 서버 모드 검토 | |

## 결정 사항

| 항목 | 결정 |
|---|---|
| 원격 저장소, CI | GitHub, GitHub Actions |
| Go 모듈 경로 | `github.com/kall/mybox-cli` |
| 바이너리 이름 | `mybox-cli` |
| 라이선스 | MIT |
| 실측용 토큰 | 저장소 루트 `.env`의 `NAVER_TOKEN` (커밋 금지) |
| CLI 토큰 | `MYBOX_TOKEN` 환경 변수, OS 자격 증명 저장소. 평문 파일 저장 없음 |
| ID 지정 | `/`로 시작하면 경로, 그 외는 ID 자동 구분 (`id:` 접두사 선택 허용) |
| 실측 폴더 | `/mybox-cli-test` |

## 열린 결정

없음

## 참고

- MYBOX Open API 문서: <https://developers.mybox.naver.com/>
- 토큰 발급: MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리
- 지원하지 않는 영역: 암호 폴더, 공유받은 폴더
