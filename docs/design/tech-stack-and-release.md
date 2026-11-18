# 기술 스택과 릴리즈

## 1. 개발 도구 (mise로 관리)

모든 개발 도구는 저장소 루트의 `mise.toml`에 버전을 고정합니다. 실행은 `mise exec -- <cmd>` 형식을 사용합니다.

| 도구 | 버전 | mise 백엔드 | 용도 |
|---|---|---|---|
| go | 1.27.4 | core:go | 빌드 |
| goreleaser | 2.20.2 | aqua | 멀티플랫폼 빌드, 릴리즈 |
| golangci-lint | 2.15.0 | aqua | 린트 |
| oapi-codegen | 2.8.2 | go | `api/openapi.yaml`에서 클라이언트 코드 생성 |

버전은 2026-11-18 기준 최신 안정판입니다.

```sh
mise install            # 도구 설치
mise exec -- go build ./...
```

## 2. Go 라이브러리

| 영역 | 선택 | 이유 | 대안 |
|---|---|---|---|
| CLI 프레임워크 | `github.com/spf13/cobra` v1.10 | 사실상 표준. 하위 명령, 자동 완성, 도움말 생성 | `urfave/cli`, `alecthomas/kong` |
| API 클라이언트 | `oapi-codegen` 생성 코드 + `net/http` | 명세와 코드가 어긋나지 않음. 런타임 의존성이 적음 | 직접 작성 (20개라 가능하지만 명세 동기화가 어려움) |
| JSON 필터 | `github.com/itchyny/gojq` | `--jq` 지원. 순수 Go | 없음 |
| 토큰 저장 | `github.com/zalando/go-keyring` | macOS Keychain, Windows Credential Manager, Linux Secret Service. CGO 없음 | 없음 (평문 파일 저장은 하지 않음) |
| 속도 제한 | `golang.org/x/time/rate` | 검색 분당 30회 제한 대응 | |
| 설정 파일 | `go.yaml.in/yaml/v3` + 환경 변수 직접 처리 | 설정 항목이 적어 viper는 과함 | `spf13/viper` |
| 진행률 표시 | 직접 구현 (stderr에 한 줄 갱신) | 의존성 최소화 | `schollz/progressbar` |
| CLI 통합 테스트 | `github.com/rogpeppe/go-internal/testscript` | 명령 실행과 출력을 스크립트로 검증 | |
| HTTP 모킹 | 표준 `net/http/httptest` | | |

원칙: **CGO를 쓰지 않습니다**(`CGO_ENABLED=0`). 크로스 컴파일과 정적 바이너리 배포가 쉬워집니다.

## 3. 디렉터리 구조

```
mybox-cli/
├── cmd/mybox-cli/              진입점 (버전 정보 주입), testscript 실행
├── api/openapi.yaml            API 명세 (원본)
├── internal/
│   ├── apiclient/              oapi-codegen 생성 코드 (직접 수정 금지)
│   │   ├── gen.go              //go:generate 지시문
│   │   └── client.gen.go
│   ├── mybox/                  생성 코드를 감싼 고수준 클라이언트
│   │   ├── client.go           API 20개 메서드, 오류 변환
│   │   ├── transport.go        재시도, --dry-run 기록
│   │   ├── errors.go           오류 모델, 종료 코드
│   │   ├── paginate.go         커서 순회
│   │   ├── resolve.go          경로 → resourceId
│   │   └── transfer.go         업로드, 다운로드 스트리밍
│   ├── cli/                    cobra 명령 (files, transfer, other, schema, skill), 실서버 E2E 테스트
│   ├── output/                 JSON, 표, jq, 오류 출력
│   ├── auth/                   토큰 조회 순서, OS 자격 증명 저장소
│   ├── config/                 설정 파일, 환경 변수
│   └── fakeserver/             테스트용 가짜 MYBOX 서버
├── skills/mybox-cli/SKILL.md   에이전트 skill 원본 (skills/embed.go로 실행 파일에 내장)
├── scripts/                    설치 스크립트 (install.sh, install.ps1, install.cmd)
├── testdata/script/            testscript 시나리오
├── docs/
├── .github/workflows/          ci.yml, release.yml
├── .goreleaser.yaml
├── .golangci.yml
└── mise.toml
```

코드 생성:

```go
// internal/apiclient/gen.go
//go:generate oapi-codegen -generate types,client -package apiclient -o client.gen.go ../../api/openapi.yaml
```

`mise exec -- go generate ./...`로 실행합니다. CI에서 생성 결과가 커밋된 파일과 같은지 검사합니다.

## 4. 지원 플랫폼

| OS | amd64 | arm64 | 비고 |
|---|---|---|---|
| Linux | ✅ | ✅ | 서버, 컨테이너, CI 에이전트 |
| macOS | ✅ | ✅ | Apple Silicon 포함 |
| Windows | ✅ | ✅ | `.zip` 배포 |
| FreeBSD | 선택 | — | 수요가 있으면 추가 |

## 5. 릴리즈 (goreleaser)

### 5.1 흐름

1. `master`에서 `vX.Y.Z` 태그를 push
2. CI가 `goreleaser release --clean` 실행
3. 6개 플랫폼 바이너리, 아카이브, `checksums.txt` 생성
4. 릴리즈 페이지에 업로드 (+ Homebrew tap, Scoop bucket 갱신은 선택)

버전 정보는 `-ldflags`로 주입합니다: `main.version`, `main.commit`, `main.date`.

### 5.2 `.goreleaser.yaml`

설정은 저장소의 [`.goreleaser.yaml`](../../.goreleaser.yaml)이 원본입니다. 요점은 다음과 같습니다.

- 빌드를 Unix(linux, darwin)와 Windows로 나눕니다. 빌드 설정은 같고, 압축 파일에 넣는 설치 스크립트만 다르기 때문입니다.
- Unix 압축 파일(tar.gz): `mybox-cli`, `install.sh`(권한 0755), `README.md`, `LICENSE`
- Windows 압축 파일(zip): `mybox-cli.exe`, `install.ps1`, `install.cmd`, `README.md`, `LICENSE`
- 설치 스크립트는 실행 파일을 사용자 디렉터리에 복사하고 `mybox-cli skill install`로 에이전트 skill을 설치합니다(README의 "설치" 절).
- `install.ps1`은 UTF-8 BOM으로 저장합니다. Windows PowerShell 5.1은 BOM이 없으면 한글을 잘못 읽습니다. `.cmd`, `.ps1`은 `.gitattributes`에서 CRLF로 고정합니다.

로컬 확인: `mise exec -- goreleaser release --snapshot --clean` (태그 없이 `dist/`에 빌드)

### 5.3 CI

원격 저장소는 GitHub(`github.com/kall/mybox-cli`)를 사용합니다. 릴리즈 작업은 GitHub Actions로 실행합니다.

```yaml
# .github/workflows/release.yml
name: release
on:
  push:
    tags: ["v*"]
permissions:
  contents: write
jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with: { fetch-depth: 0 }
      - uses: jdx/mise-action@v5        # mise.toml의 도구를 설치
      - run: mise exec -- goreleaser release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```


PR 검사 작업: `go generate` 결과 비교, `golangci-lint run`, `go test ./...`, `goreleaser check`, 설치 스크립트 실행 확인(Linux `install.sh`, Windows `install.cmd`).

### 5.4 배포 채널

| 채널 | 우선순위 | 설명 |
|---|---|---|
| 릴리즈 압축 파일 + 설치 스크립트 | 1단계 | 기본. 실행 파일과 skill을 함께 설치 |
| `go install github.com/kall/mybox-cli/cmd/mybox-cli@latest` | 1단계 | Go 사용자. skill은 `mybox-cli skill install`로 따로 설치 |
| mise (`ubi:` / `github:` 백엔드) | 1단계 | 릴리즈 아카이브 이름 규칙만 지키면 추가 작업 없음 |
| Homebrew tap | 2단계 | goreleaser `brews` 설정 |
| Scoop bucket | 2단계 | goreleaser `scoops` 설정 |
| 서명 (cosign), SBOM | 2단계 | 공급망 보안 |

macOS에서 브라우저로 받은 바이너리는 Gatekeeper 격리 속성이 붙습니다. 공증(notarization)은 Apple 개발자 계정이 필요하므로 2단계에서 검토합니다. 그전에는 `install.sh`가 격리 속성을 지웁니다.

## 6. 테스트 전략

| 수준 | 방법 | 대상 |
|---|---|---|
| 단위 | `httptest` 가짜 서버 | 재시도, 페이지 순회, 경로 변환, 오류 변환 |
| 명령 | testscript + 가짜 서버 (`MYBOX_BASE_URL`) | 각 명령의 stdout, stderr, 종료 코드 |
| 범위 | 명세 operation ↔ 명령 대응표 비교 | API 20개 누락 방지 |
| 실서버 | `MYBOX_E2E_TOKEN`이 있을 때만 실행. 전용 테스트 폴더 안에서만 작업 | 실측 항목(V1~V12) 확인, 회귀 |

실서버 테스트는 사용 한도와 계정 제한 위험이 있으므로 CI 기본 작업에 넣지 않고 수동으로 실행합니다.
