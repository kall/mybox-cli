# 실측 기록

[API 조사 문서](mybox-open-api.md) 8절의 확인 항목(V1~V12)을 실제 토큰으로 확인한 결과입니다.

- 토큰: 저장소 루트 `.env`의 `NAVER_TOKEN` (`.gitignore`에 포함, 커밋 금지)
- 원칙: 읽기 전용 API부터 확인. 쓰기 API는 전용 테스트 폴더 안에서만 확인

## 2026-11-18: 읽기 전용 확인

호출한 API: `GET /v1/drive/storage`, `GET /v1/drive/resources`, `GET /v1/drive/resources/{id}`, `GET /v1/drive/folders/{id}/resources`

| # | 항목 | 결과 |
|---|---|---|
| V1 | `type` 값 | **확인**: `file`, `folder` |
| V2 | `category` 값 | 일부 확인: `document`, `image`, `etc` 확인. 폴더는 `category` 필드가 없음 |
| V8 | 재시도 헤더 | 200 응답에 `x-request-id`만 있고 `X-RateLimit-*`는 없음. 429 응답은 아직 확인하지 못함 |
| V11 | 업로드 최대 크기 | 이 계정(80GB 요금제)은 `maxFileBytes` = 10,737,418,240 (10GiB). 문서 예시(50GiB)와 다름 → 요금제마다 다르므로 항상 `storage get`으로 확인해야 함 |
| V12 | 루트 폴더 ID | **확인**: 루트 항목의 `parentId`가 루트 폴더 ID. 이 ID로 `GET /v1/drive/resources/{id}`와 `GET /v1/drive/folders/{id}/resources` 모두 200 |

### resourceId 구조 (문서에 없음)

ID는 다음 문자열을 **표준 base64로 인코딩하고 끝의 `=`를 뺀 값**입니다.

```
{네이버ID}|{숫자}|{D 또는 F}|0
```

| 대상 | 디코딩 결과 (네이버 ID는 `<user>`로 표시) |
|---|---|
| 루트 폴더 | `<user>\|16656\|D\|0` |
| 루트의 상위 | `<user>\|0\|D\|0` |
| 폴더 | `<user>\|116457082\|D\|0` |
| 파일 | `<user>\|3472472843594484813\|F\|0` |

구현에 주는 영향:

- **ID는 `/`로 시작할 수 없습니다.** 첫 글자는 네이버 ID의 첫 바이트(영문 소문자)에서 나오므로 `Y`~`e` 범위입니다. 따라서 "`/`로 시작하면 경로, 아니면 ID"로 구분해도 충돌하지 않습니다.
- 표준 base64이지만 실제로는 ID 안에 `+`, `/`가 나오지 않습니다. base64에서 `/`(63)와 `+`(62)는 원문 바이트의 하위 6비트가 `111111`, `111110`일 때만 나오는데, 이런 바이트는 `?`, `>`, `~` 같은 문자입니다. 원문(`{네이버ID}|{숫자}|D|0`)은 영문, 숫자, `-`, `_`, `|`로만 이루어지므로 나오지 않습니다(샘플 76개에서도 없음). 그래도 형식이 바뀔 수 있으므로 CLI는 ID를 URL 경로에 넣을 때 인코딩하고(`/` → `%2F`), `/`가 들어간 ID는 `id:` 접두사로 받습니다.
- `D`/`F`로 폴더와 파일을 구분할 수 있습니다. 하지만 비공식 구조이므로 **CLI 로직이 이 구조에 의존하면 안 됩니다.** 디버깅 참고용으로만 씁니다.
- ID에 네이버 ID가 들어 있습니다. 로그나 이슈에 ID를 붙일 때 주의해야 합니다.

## 2026-11-18: 쓰기 API 확인

테스트 폴더 `/mybox-cli-test`(하위 폴더 `sub`) 안에서 확인했습니다. 폴더는 다음 테스트를 위해 남겨 둡니다.

### 결과 요약

| # | 항목 | 결과 |
|---|---|---|
| V3 | 스토리지 업로드 응답 | **확인**: `200 {"resourceId":"...","name":"hello.txt","fileSize":23}` |
| V4 | 이어올리기 | **동작하지 않음(확인 불가)**: 3MB 전송을 6초 만에 끊은 뒤 `resume=true`로 다시 요청해도 `offset`이 0. 프록시가 multipart 본문을 끝까지 받은 뒤에 저장하는 것으로 추정 |
| V5 | `modifiedTime` 형식 | 검증하지 않음: `abc`, epoch 밀리초, 공백 형식 모두 201 |
| V6 | 업로드·다운로드 URL 인증 | **확인**: 둘 다 `Authorization` 헤더 없이 동작 (URL의 `stoken`, `atoken`으로 인증) |
| V7 | 같은 이름 충돌 | **확인**: 폴더 생성, 업로드 URL 발급(`isOverwrite` 생략 또는 false), 복사 모두 `409 PLAT-409` |
| V9 | 이동·복원 응답 본문 | **확인**: 둘 다 `200`이고 본문 없음 |
| V10 | 검색 경로 끝 `/` | **확인**: `path`, `parentPath` 모두 끝 `/`가 있어도 없어도 같은 결과. 응답의 폴더 `path`는 항상 `/`로 끝남 |

### 업로드

- 업로드 URL 호스트: `https://open-api-fs.mybox.naver.com/v1/storage/upload?auth=4&stoken=...`
- multipart 필드 이름이 `Filedata`가 아니면 `400 {"message":"Param Not Exist"}`. 이 응답은 `PLAT-*` 형식이 아님
- 사용한 업로드 URL을 다시 쓰면 `400 {"message":"Param Not Exist"}`
- `isOverwrite=true`로 덮어쓰면 **기존 `resourceId`가 유지됨**
- **위험: `fileSize`를 실제보다 작게 보내면 내용이 잘린 채 저장됨.** 10으로 신고하고 23바이트를 보내니 성공(200) 응답이 오고, 저장된 파일은 앞 10바이트만 남음. 응답의 `fileSize`도 10
- 업로드 직후 `category`가 자동으로 정해짐 (`.txt` → `document`)

### 다운로드

- 다운로드 URL 호스트: `https://open-api-fs.mybox.naver.com/v1/storage/download?auth=3&resourceKey={resourceId}&atoken=...`
- 응답 헤더: `content-type: application/octet-stream`, `content-disposition: attachment; filename="hello.txt"; filename*=UTF-8''hello.txt`, `accept-ranges: bytes`, `content-length`
- 같은 URL로 두 번째 요청하면 `403` (1회용 확인)
- 내려받은 내용이 원본과 바이트 단위로 같음

### 복사·이동·이름 변경·즐겨찾기

- 복사 응답: `201 {resourceId, name}`
- **주의: 복사 요청 바디를 비우면 루트에 원본 이름으로 복사됨**(문서와 같음). 실측 중 실수로 루트에 복사본이 생겨서 테스트 폴더로 옮긴 뒤 영구 삭제함
- 이름 변경 후에도 `resourceId`가 바뀌지 않음
- 즐겨찾기를 두 번 호출해도 둘 다 200 (멱등)

### 삭제·휴지통

- 삭제: `204`
- **휴지통에 있는 항목도 `GET /v1/drive/resources/{id}`가 200을 돌려줌.** `parentId`가 휴지통 내부 폴더 ID(`<user>|3472414472496520492|D|0`)로 바뀌고, 휴지통 여부를 알려 주는 필드는 없음
- 휴지통 목록 항목 필드: `resourceId, parentId, name, type, category, size, lastModifiedBy, createdAt, modifiedAt, accessedAt, deletedAt`
- 복원(바디 없음): `200`, 원래 폴더로 돌아감
- 휴지통에 없는 항목을 복원하면 `404`
- 영구 삭제: `204`. 한 번 더 호출하면 `404`
- 없는 ID 조회: `404`

### 검색

- 새로 만든 폴더와 파일이 곧바로(1분 이내) 검색됨
- 조건(`q`, `category`, 날짜)이 하나도 없으면 `400 PLAT-400`
- `count`가 20보다 작으면 `400 PLAT-400` (기본값 20보다 작은 값을 보내면 안 됨)

### 확인하지 않은 API

| API | 이유 |
|---|---|
| `PATCH /v1/drive/storage` (휴지통 자동 삭제 주기) | 계정 전체 설정이므로 테스트 폴더 안에서 확인할 수 없음. 같은 값(30)으로 보내는 호출도 자동 승인 정책에서 거부됨 |
| `DELETE /v1/drive/trash` (휴지통 비우기) | 사용자의 휴지통 전체가 영구 삭제되므로 실행하지 않음 |
| 429 응답 형식 | 한도를 넘길 만큼 호출하면 계정이 제한될 수 있어 시도하지 않음 |

## 남은 항목

| # | 항목 | 확인 방법 |
|---|---|---|
| V2 | `category` 전체 값 | 이미지·동영상·오디오·압축·실행 파일 샘플 업로드 |
| V4 | 이어올리기 | 큰 파일(수백 MB)로 다시 시도. 동작하지 않으면 CLI에서 `--resume` 제외 |
| V8 | 429 응답의 재시도 헤더 | 자연스럽게 429가 발생할 때 응답 헤더 기록 |
| — | 폴더 삭제 시 하위 항목 처리 | 테스트 폴더 안 하위 폴더를 삭제하고 휴지통 목록 확인 |
