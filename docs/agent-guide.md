# mybox-cli 에이전트 사용 안내

이 문서는 AI 에이전트가 `mybox-cli`로 네이버 MYBOX 파일을 다룰 때 따를 규칙입니다.

## 1. 시작

```sh
mybox-cli auth status            # 토큰 확인. 종료 코드 3이면 사용자에게 토큰 설정을 요청
mybox-cli schema --jq '.commands[] | {command, usage, summary}'
```

`schema`는 모든 명령의 사용법, 예시, 플래그, 종료 코드를 담고 있습니다. 명령을 추측하지 말고 여기서 확인합니다.

## 2. 출력 읽기

- 성공하면 stdout에 JSON 한 줄이 나옵니다. 진행 상황과 경고는 stderr에 나옵니다.
- 필요한 필드만 뽑아 컨텍스트를 아낍니다.
  - `--jq '.resources[] | {name, type, resourceId}'`
  - 문자열만 필요하면 `-r --jq '.resources[].name'` (`-r`은 `--jq` 앞에 씀)
- 목록이 길면 `--all`로 모든 페이지를 가져옵니다. 항목이 아주 많으면 `--all --ndjson`으로 한 줄씩 받습니다.

## 3. 대상 지정

- `/`로 시작하면 경로입니다. 루트는 `/`입니다.
- 그 외는 resourceId입니다. 앞선 명령 결과의 `resourceId`를 그대로 씁니다.
- 경로는 매번 루트부터 목록을 조회해서 찾으므로, 같은 대상을 여러 번 다룰 때는 ID를 쓰는 편이 빠릅니다.
- 같은 이름이 여러 개면 `CLI_AMBIGUOUS_PATH` 오류와 함께 `details.candidates`에 ID 목록이 나옵니다.

## 4. 쓰기 작업 규칙

1. 먼저 `--dry-run`으로 보낼 요청을 확인합니다.
2. 같은 이름이 있으면 409(종료 코드 6)입니다. 사용자 의도가 덮어쓰기일 때만 `--overwrite`를 씁니다.
3. `rm`은 휴지통으로 옮기므로 `trash restore`로 되돌릴 수 있습니다.
4. `trash rm`, `trash empty`는 영구 삭제입니다. **사용자가 명시적으로 요청하지 않으면 `--yes`를 붙이지 않습니다.**
5. `storage set-trash-days`는 계정 전체 설정입니다. 사용자 요청 없이 바꾸지 않습니다.

## 5. 오류 처리

stderr의 `{"error": {...}}`를 읽습니다.

| 종료 코드 | 할 일 |
|---|---|
| 2 | `hint`를 읽고 인자를 고쳐 다시 실행 |
| 3 | 사용자에게 토큰 발급·설정을 요청 (MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리) |
| 4 | 암호 폴더나 공유받은 폴더일 수 있음. 사용자에게 알림 |
| 5 | `ls`나 `search`로 이름을 다시 확인 |
| 6 | 다른 이름(`--name`)을 쓰거나 사용자에게 덮어쓰기 여부를 물음 |
| 7, 8 | CLI가 이미 재시도했음. 잠시 기다린 뒤 다시 실행 |
| 10 | 영구 삭제 확인 필요. 사용자에게 물음 |

`retryable: true`이면 같은 명령을 나중에 다시 실행해도 됩니다.

## 6. 한도

- 검색: 분당 30회. 검색을 반복하기보다 `ls --all`로 한 번에 가져와 `--jq`로 거르는 것이 나을 때가 많습니다.
- 그 외 API: API별 분당 240회.
- 단시간 대량 호출은 계정 이용 제한을 받을 수 있습니다. 반복문으로 수백 건을 처리할 때는 사용자에게 먼저 알립니다.

## 7. 예시

```sh
# 폴더 안 PDF 이름만
mybox-cli ls /문서 --all -r --jq '.resources[] | select(.name | endswith(".pdf")) | .name'

# 업로드 후 ID 받기
mybox-cli -q upload ./report.pdf /업무 -r --jq .resourceId

# 파일 내용을 바로 읽기 (작은 텍스트 파일)
mybox-cli -q download /메모/todo.txt -

# 최근 7일 안에 수정된 문서
mybox-cli search files --category document --date-field modified --from 2026-11-11 --all -r --jq '.resources[].path'
```
