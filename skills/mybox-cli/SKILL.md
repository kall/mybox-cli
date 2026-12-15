---
name: mybox-cli
description: 네이버 MYBOX의 파일과 폴더를 조회, 검색, 업로드, 다운로드, 복사, 이동, 이름 변경, 삭제하고 휴지통과 저장 공간을 다룰 때 mybox-cli를 쓴다. 사용자가 MYBOX, 네이버 클라우드 드라이브, 마이박스의 파일을 말하면 쓴다.
version: "__MYBOX_CLI_VERSION__"
installed_sha256:
---

# mybox-cli

`mybox-cli`는 네이버 MYBOX Open API를 셸 명령으로 호출하는 CLI다.
이 문서는 에이전트가 `mybox-cli`를 안전하게 쓰는 방법을 설명한다.

## 언제 쓰는가

- 파일과 폴더 목록 조회, 정보 조회
- 파일 이름 검색, 폴더 이름 검색 (종류, 경로, 날짜 조건)
- 업로드, 다운로드
- 폴더 만들기, 복사, 이동, 이름 변경, 즐겨찾기
- 휴지통으로 삭제, 휴지통 복원, 영구 삭제
- 저장 공간 사용량 조회

다음 기능은 Open API에 없어서 `mybox-cli`도 제공하지 않는다. 사용자가 요청하면 MYBOX 웹이나 앱을 쓰라고 알린다.

- 공유 링크 만들기, 공유받은 폴더 관리
- 사진 앨범, 동영상 재생
- 이어올리기, 폴더 통째로 업로드·다운로드 (폴더는 파일마다 명령을 실행한다)

## 처음 준비

토큰은 사람이 설정한다. 에이전트는 토큰을 묻거나, 파일에 쓰거나, 명령 인자로 주지 않는다.

먼저 토큰이 있는지 확인한다.

```sh
mybox-cli auth status
```

종료 코드가 3이면 토큰이 없거나 만료되었다. 사람에게 다음을 요청한다.

1. MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리에서 토큰을 발급한다.
2. 별도 터미널에서 `mybox-cli auth login --token-stdin --expires-in 90d`를 실행하고, 토큰을 붙여 넣은 뒤 입력을 끝낸다(Linux·macOS는 Ctrl+D, Windows는 Ctrl+Z 다음 Enter). 토큰은 OS 자격 증명 저장소에 저장된다.
3. 또는 `MYBOX_TOKEN` 환경 변수를 설정한다.

`auth status` 결과에 `daysLeft`가 있고 7 이하이면 사람에게 토큰 재발급을 알린다.

## 명령 찾기

명령과 옵션을 추측하지 않는다. `schema`가 모든 명령의 사용법, 예시, 옵션, 종료 코드를 JSON으로 알려 준다.

```sh
mybox-cli schema --jq '.commands[] | {command, usage, summary}'
mybox-cli schema --jq '.commands[] | select(.command == "upload")'
```

## 출력 읽기

- 성공하면 stdout에 결과 JSON 한 줄이 나온다. 진행 상황과 경고는 stderr에 나온다.
- 필요한 필드만 `--jq`로 뽑아서 컨텍스트를 아낀다. 문자열만 필요하면 `-r --jq`를 쓴다. `-r`은 `--jq` 앞에 쓴다.
- 목록은 한 번에 한 페이지다. 모든 페이지가 필요하면 `--all`을 쓴다. 항목이 아주 많으면 `--all --ndjson`으로 한 줄에 하나씩 받는다.
- 진행 상황 출력이 필요 없으면 `-q`를 쓴다.

```sh
mybox-cli ls /문서 --all --jq '.resources[] | {name, type, resourceId}'
mybox-cli ls / -r --jq '.resources[].name'
```

## 대상 지정

- `/`로 시작하면 MYBOX 경로다. 루트는 `/`다.
- 그 외는 resourceId다. 앞선 명령 결과의 `resourceId`를 그대로 쓴다.
- 경로는 매번 루트부터 목록을 조회해서 찾는다. 같은 대상을 여러 번 다루면 ID를 쓴다.
- 같은 이름이 여러 개면 `CLI_AMBIGUOUS_PATH` 오류가 나고 `details.candidates`에 ID 목록이 나온다. 사람에게 어느 것인지 묻거나 ID로 다시 실행한다.

## 자주 쓰는 명령

```sh
mybox-cli stat /문서/회의록.pdf
mybox-cli mkdir -p /업무/2026/보고서
mybox-cli -q upload ./report.pdf /업무 -r --jq .resourceId
mybox-cli download /문서/회의록.pdf ./downloads/
mybox-cli -q download /메모/todo.txt -
mybox-cli cp /문서/회의록.pdf /백업
mybox-cli mv /문서/회의록.pdf /보관
mybox-cli rename /문서/회의록.pdf 회의록-최종.pdf
mybox-cli search files 회의록 --category document --all -r --jq '.resources[].path'
mybox-cli search files --category document --date-field modified --from 2026-11-01 --all
mybox-cli storage get
```

- `download ... -`는 파일 내용을 stdout으로 보낸다. 작은 텍스트 파일을 읽을 때만 쓴다.
- 다운로드 대상 경로가 `/`로 끝나면 폴더로 보고, 없으면 만든다. 같은 이름의 로컬 파일이 있으면 종료 코드 6이다. 사람이 덮어쓰기를 원할 때만 `--force`를 쓴다.

## 쓰기 작업 규칙

1. 바꾸는 명령은 먼저 `--dry-run`으로 보낼 요청을 확인한다. 조회 요청은 실제로 보내고 API 쓰기 요청과 keyring, 로컬 파일 쓰기는 하지 않는다.
2. 같은 이름이 있으면 409(종료 코드 6)다. 사람이 덮어쓰기를 원할 때만 `--overwrite`를 쓴다. 아니면 `--name`으로 다른 이름을 준다.
3. `rm`은 휴지통으로 옮긴다. `trash ls`로 resourceId를 찾아 `trash restore <resourceId>`로 되돌린다. 휴지통 명령은 경로를 받지 않는다.
4. `trash rm`, `trash empty`는 영구 삭제다. 사람이 명시적으로 요청하지 않으면 `--yes`를 붙이지 않는다. `--yes` 없이 실행하면 종료 코드 10과 대상 목록이 나온다. 그 목록을 사람에게 보여 주고 확인을 받는다.
5. `storage set-trash-days`는 계정 전체 설정이다. 사람이 요청하지 않으면 실행하지 않는다.

```sh
mybox-cli --dry-run mv /문서/회의록.pdf /보관
mybox-cli rm /문서/임시.txt
mybox-cli trash ls --all --jq '.resources[] | {name, resourceId}'
mybox-cli trash restore <resourceId>
```

## 오류 처리

실패하면 stderr에 `{"error": {...}}`가 나온다. `code`, `message`, `hint`, `retryable`을 읽고 다음 행동을 정한다.

| 종료 코드 | 뜻 | 할 일 |
|---|---|---|
| 2 | 잘못된 사용법 | `hint`를 읽고 인자를 고쳐 다시 실행한다 |
| 3 | 인증 실패 | 사람에게 토큰 설정을 요청한다 ("처음 준비") |
| 4 | 권한 없음 | 암호 폴더나 공유받은 폴더일 수 있다. 사람에게 알린다 |
| 5 | 대상 없음 | `ls`나 `search`로 이름을 다시 확인한다 |
| 6 | 충돌 | 다른 이름을 쓰거나 사람에게 덮어쓰기를 묻는다 |
| 7 | 한도 초과 | CLI가 이미 재시도했다. 잠시 기다린 뒤 다시 실행한다 |
| 8 | 서버·네트워크 오류 | CLI가 이미 재시도했다. 잠시 기다린 뒤 다시 실행한다 |
| 9 | 용량 부족 | 사람에게 알린다 |
| 10 | 확인 필요 | 영구 삭제 대상을 사람에게 보여 주고 묻는다 |

`retryable`이 `true`이면 같은 명령을 나중에 다시 실행해도 된다.

## 호출 한도

- 검색: 분당 30회. 검색을 반복하지 말고 `ls --all`로 한 번에 받아서 `--jq`로 거르는 방법을 먼저 생각한다.
- 그 외 API: API마다 분당 240회. 다운로드: 하루 50,000회.
- 짧은 시간에 많이 호출하면 계정 이용이 제한될 수 있다. 수백 건을 반복 처리하기 전에 사람에게 먼저 알린다.

## 원시 API 호출

전용 명령이 없는 경우에만 `api`를 쓴다. 토큰, 재시도, 오류 처리는 다른 명령과 같다.

```sh
mybox-cli api GET /v1/drive/storage
mybox-cli api POST /v1/drive/folders --data '{"folderName":"새 폴더"}' --dry-run
```
