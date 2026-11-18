# MYBOX Open API 조사 결과

- 조사일: 2026-11-18
- 출처: <https://developers.mybox.naver.com/> (소개, 시작하기, API 목록 20개 페이지)
- 기계 판독용 명세: [`api/openapi.yaml`](../../api/openapi.yaml) (공식 문서를 바탕으로 직접 작성)

> 공식 사이트는 OpenAPI/Swagger 파일을 공개하지 않습니다. `swagger.json`, `openapi.json` 등 일반 경로는 모두 404입니다.
> 문서의 스키마 이름(`openapi.resourceItem`, `dtos.FileResource`)으로 보아 서버는 Go `swag`로 스펙을 만드는 것으로 추정합니다.

## 1. 개요

| 항목 | 내용 |
|---|---|
| Base URL | `https://open-api.mybox.naver.com` |
| 버전 | 경로 접두사 `/v1` |
| 인증 | 개인 액세스 토큰(PAT), `Authorization: Bearer {PAT}` |
| 토큰 형식 | `mbx_pat_` 접두사 (예: `mbx_pat_xxxxxxxx`) |
| 데이터 형식 | 요청·응답 모두 JSON (업로드 실제 전송만 `multipart/form-data`) |
| 일시 형식 | RFC 3339, KST 오프셋 (예: `2026-08-11T09:00:00+09:00`) |
| 식별자 | 파일·폴더 모두 불투명한 문자열 `resourceId`. 경로로 직접 접근하는 API는 없음 |

## 2. 인증과 토큰 관리

- 발급 위치: MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리 > 토큰 생성
- 계정당 토큰 최대 5개
- 유효기간: 30 / 60 / 90 / 180일. 만료되면 갱신이 없으므로 새로 발급해야 함
- 토큰 값은 생성할 때 1회만 표시됨
- 단시간 대량 호출이나 어뷰징이 감지되면 경고 없이 이용이 제한될 수 있음
- 계정 상태 영향
  - 용량 초과, 징계 계정: 모든 호출 실패
  - 휴면 계정: 휴면 전에 만든 토큰으로 호출하면 로그인으로 간주되어 휴면이 해제됨

**CLI 영향**: 토큰 갱신(refresh) 흐름이 없습니다. OAuth 로그인 기능은 필요 없고, 토큰을 안전하게 받고 저장하는 기능만 필요합니다.

## 3. 사용 한도

2026-12-31까지 모든 요금제에 같은 한도를 적용합니다. 이후 요금제별로 바뀔 수 있습니다.

| API 그룹 | 한도 | 갱신 주기 |
|---|---|---|
| 다운로드 | 50,000회/일 | 매일 |
| 검색 | 30회/분 | 매분 |
| 삭제, 복원, 그 외 기능 | API 1개당 240회/분 | 매분 |

- 한도를 넘으면 `429 PLAT-429 TOO_MANY_REQUESTS`가 옵니다.
- 인증 없는 요청의 응답 헤더를 확인한 결과 `Retry-After`나 `X-RateLimit-*` 헤더는 없었습니다. 인증된 429 응답에서는 아직 확인하지 못했습니다.

**CLI 영향**: 429를 받으면 지수 백오프로 재시도해야 합니다. 검색은 분당 30회로 적으므로 `--all` 페이지 순회를 할 때 호출 간격을 조절해야 합니다.

## 4. 지원 범위와 제약

- MYBOX의 모든 폴더와 파일에 접근할 수 있습니다.
- **지원하지 않음**: 암호 폴더(180GB 이상 요금제), 공유받은 폴더
- 공유 링크, 버전 이력, 썸네일, 사진 앨범 같은 API는 없습니다.

## 5. 공통 규칙

### 5.1 에러 응답

모든 API가 같은 에러 형식을 사용합니다.

```json
{
  "code": "PLAT-400",
  "message": "BAD_REQUEST",
  "requestId": "f47ac10b-58cc-4372-a567-0e02b2c3d479",
  "timestamp": "2026-06-18T16:30:00+09:00"
}
```

| HTTP | code | 의미 / CLI 처리 |
|---|---|---|
| 400 | PLAT-400 | 잘못된 파라미터 |
| 401 | PLAT-401 | 토큰 없음, 만료, 잘못됨 → 토큰 재발급 안내 |
| 403 | PLAT-403 | 권한 없음 (계정 징계, 암호 폴더 등) |
| 404 | PLAT-404 | 리소스 없음 |
| 409 | PLAT-409 | 같은 이름 충돌 → `--overwrite` 안내 |
| 422 | PLAT-422 | 처리할 수 없는 요청 |
| 423 | PLAT-423 | 잠김 (다른 작업이 처리 중) → 재시도 대상 |
| 429 | PLAT-429 | 한도 초과 → 백오프 후 재시도 |
| 500 | PLAT-500 | 서버 오류 → 재시도 대상 |
| 502 | PLAT-502 | 게이트웨이 오류 → 재시도 대상 |
| 503 | PLAT-503 | 서비스 불가 → 재시도 대상 |
| 507 | PLAT-507 | 저장 용량 부족 |

`requestId`는 응답 헤더 `x-request-id`에도 들어 있습니다. 문의할 때 필요하므로 CLI 오류 출력에 포함해야 합니다.

### 5.2 페이지네이션 (커서 방식)

- 요청: `count`(페이지 크기), `cursor`(이전 응답의 커서)
- 응답: `responseMetaData.nextCursor`. 값이 없으면 마지막 페이지
- 페이지 크기 제한

| API | 기본값 | 범위 |
|---|---|---|
| 목록 조회 (루트, 폴더, 휴지통) | 100 | 최대 1,000 |
| 검색 (파일, 폴더) | 20 | 20 ~ 200 |

### 5.3 정렬

`sort=기준,순서` 형식입니다. 정렬 옵션과 관계없이 결과는 항상 폴더가 먼저, 파일이 나중에 옵니다.

| API | 기준 | 기본값 |
|---|---|---|
| 루트·폴더 목록 | `name`, `createdAt`, `modifiedAt`, `accessedAt` | 문서에 없음 |
| 휴지통 목록 | `deletedAt`, `name`, `type`, `location`, `size` | `deletedAt,desc` |

순서: `asc`, `desc`

### 5.4 덮어쓰기 옵션

복사, 이동, 업로드, 휴지통 복원은 `isOverwrite`(기본값 `false`)를 받습니다. `false`일 때 같은 이름이 있으면 409가 올 것으로 추정합니다(실제 확인 필요).

## 6. 엔드포인트 목록 (20개)

| # | 분류 | 기능 | 메서드 | 경로 | 성공 코드 | 문서 |
|---|---|---|---|---|---|---|
| 1 | 드라이브 | 내 파일 속성 조회 | GET | `/v1/drive/storage` | 200 | dms_storage |
| 2 | 드라이브 | 휴지통 자동 삭제 주기 설정 | PATCH | `/v1/drive/storage` | 200 | dms_trash_routine |
| 3 | 목록 | 루트 파일/폴더 목록 | GET | `/v1/drive/resources` | 200 | dms_root |
| 4 | 목록 | 특정 폴더 내 목록 | GET | `/v1/drive/folders/{folderId}/resources` | 200 | dms_list |
| 5 | 리소스 | 개별 파일/폴더 속성 | GET | `/v1/drive/resources/{resourceId}` | 200 | dms_resourceId |
| 6 | 리소스 | 폴더 생성 | POST | `/v1/drive/folders` | 201 | files_create_folder |
| 7 | 파일 | 업로드 URL 생성 | POST | `/v1/drive/files` | 201 | files_upload |
| 8 | 파일 | 다운로드 URL 생성 | GET | `/v1/drive/files/{fileId}/download` | 200 | files_download |
| 9 | 리소스 | 복사 | POST | `/v1/drive/resources/{resourceId}/copy` | 201 | files_copy |
| 10 | 리소스 | 삭제(휴지통 이동) | DELETE | `/v1/drive/resources/{resourceId}` | 204 | files_delete |
| 11 | 리소스 | 이동 | POST | `/v1/drive/resources/{resourceId}/move` | 200 | files_move |
| 12 | 리소스 | 이름 변경 | POST | `/v1/drive/resources/{resourceId}/rename` | 200 | files_rename |
| 13 | 리소스 | 즐겨찾기 표시 | POST | `/v1/drive/resources/{resourceId}/favorite` | 200 | dms_favorite |
| 14 | 리소스 | 즐겨찾기 해제 | POST | `/v1/drive/resources/{resourceId}/unfavorite` | 200 | dms_unfavorite |
| 15 | 검색 | 파일 검색 | GET | `/v1/search/resources/files` | 200 | search_files_resources |
| 16 | 검색 | 폴더 검색 | GET | `/v1/search/resources/folders` | 200 | search_folders_resources |
| 17 | 휴지통 | 휴지통 목록 | GET | `/v1/drive/trash` | 200 | dms_trash_list |
| 18 | 휴지통 | 복원 | POST | `/v1/drive/trash/{resourceId}/restore` | 200 | files_trash_restore |
| 19 | 휴지통 | 개별 영구 삭제 | DELETE | `/v1/drive/trash/{resourceId}` | 204 | files_trash_clean_resourceId |
| 20 | 휴지통 | 휴지통 비우기 | DELETE | `/v1/drive/trash` | 204 | files_trash_clean |

문서 URL은 `https://developers.mybox.naver.com/docs/{문서}` 형식입니다.

## 7. 엔드포인트 상세

### 7.1 내 파일 속성 조회 — `GET /v1/drive/storage`

응답: `quotaBytes`(총 용량, 나눠쓰기·메일 분배 포함), `usedBytes`, `maxFileBytes`(업로드 최대 크기), `trashAutoDeleteDays`, `fileCounts{total, image, video, audio, document, archive, executable, etc}`

### 7.2 휴지통 자동 삭제 주기 설정 — `PATCH /v1/drive/storage`

- 바디: `trashAutoDeleteDays` (필수, `0`(끔) / `5` / `15` / `30` / `50`)
- 응답: `{ "trashAutoDeleteDays": 5 }`

### 7.3 루트 목록 — `GET /v1/drive/resources`
### 7.4 폴더 내 목록 — `GET /v1/drive/folders/{folderId}/resources`

- 쿼리: `sort`, `count`, `cursor`
- 응답: `fileCount`, `subFolderCount`(바로 아래 항목만), `resources[]`, `responseMetaData.nextCursor`
- `resourceItem` 필드: `resourceId`, `parentId`, `name`, `type`, `category`(선택), `size`, `isFavorite`, `isHidden`, `lastModifiedBy`, `createdAt`, `modifiedAt`, `accessedAt`

> 루트 폴더 자체의 `resourceId`를 직접 조회하는 API는 없습니다. 루트 목록 항목의 `parentId`로 알 수 있습니다.

### 7.5 개별 속성 — `GET /v1/drive/resources/{resourceId}`

`resourceItem` 필드에 폴더일 때만 `fileCount`, `subFolderCount`가 추가됩니다.

### 7.6 폴더 생성 — `POST /v1/drive/folders`

- 바디: `folderName`(필수), `parentId`(선택, 생략하면 루트)
- 응답 201: `{ name, resourceId }`

### 7.7 파일 업로드 — `POST /v1/drive/files` (2단계)

1. 업로드 URL 발급
   - 바디: `fileName`(필수, 확장자 포함), `fileSize`(필수, byte, 0 이상), `parentId`, `isOverwrite`, `resume`, `modifiedTime`
   - 응답 201: `uploadUrl`, `offset`(이어올리기 시작점, 처음이면 0)
2. 실제 전송
   - `uploadUrl`에 `multipart/form-data`로 POST, 파일 필드 이름은 **`Filedata`**
   - `uploadUrl`은 48시간 유효, 1회만 사용 가능
   - 호스트는 `https://{storage-domain}/v1/storage/upload?auth=4&stoken=...` 형식의 별도 스토리지 도메인

이어올리기: 중단된 파일을 다시 올릴 때 `resume=true`와 `modifiedTime`을 같이 보내면 `offset`이 옵니다.

**문서에 없는 사항 (실측 필요)**
- 스토리지 업로드 응답의 형식 (생성된 `resourceId`를 돌려주는지)
- 이어올리기할 때 `offset` 이후 바이트만 보내는 방법 (Range 헤더 또는 별도 파라미터)
- `modifiedTime` 형식 (RFC 3339로 추정)
- 업로드 URL 호출에 `Authorization` 헤더가 필요한지 (URL 안의 `stoken`으로 인증하는 것으로 추정)
- 큰 파일 전송 방식 (청크 업로드 여부)

### 7.8 파일 다운로드 — `GET /v1/drive/files/{fileId}/download` (2단계)

1. 응답: `downloadUrl`(1회용, 10분 유효), `expiresIn`(초, 600)
2. `downloadUrl`에 GET (URL 안의 `atoken`으로 인증하는 것으로 추정)

다운로드 한도(50,000회/일)는 URL 발급 기준인지 실제 전송 기준인지 문서에 없습니다.

### 7.9 복사 — `POST /v1/drive/resources/{resourceId}/copy`

- 바디: `parentId`(생략하면 루트), `name`(생략하면 원본 이름), `isOverwrite`
- 응답 201: `{ name, resourceId }` (복사본)

### 7.10 삭제 — `DELETE /v1/drive/resources/{resourceId}`

휴지통으로 이동합니다. 응답 204.

### 7.11 이동 — `POST /v1/drive/resources/{resourceId}/move`

바디: `parentId`(필수), `isOverwrite`. 응답 200(본문 없음 추정).

### 7.12 이름 변경 — `POST /v1/drive/resources/{resourceId}/rename`

바디: `name`(필수, 확장자 포함). 응답 200 `{ name }`. `resourceId`는 바뀌지 않습니다.

### 7.13 즐겨찾기 — `POST .../favorite`, `POST .../unfavorite`

멱등입니다(이미 같은 상태여도 200). 응답 `{ resourceId, isFavorite }`.

### 7.14 파일 검색 — `GET /v1/search/resources/files`

| 파라미터 | 설명 |
|---|---|
| `q` | 키워드. 공백과 확장자를 AND로 처리 (예: `1월 회의록 pdf`) |
| `category` | `image`, `video`, `audio`, `document`, `archive`, `executable`, `etc` |
| `startDate`, `endDate` | RFC 3339 |
| `dateField` | `created`(기본값) 또는 `modified` |
| `parentPath` | 이 폴더 아래만 검색 (경로 문자열, 예: `/문서/`) |
| `count`, `cursor` | 페이지 크기 20~200 |

`q`, `category`, `startDate`/`endDate` 중 하나 이상이 필요합니다.
응답 항목(`dtos.FileResource`)에는 `path`, `parentPath`가 있습니다. 목록 API와 달리 모든 필드가 선택입니다.

### 7.15 폴더 검색 — `GET /v1/search/resources/folders`

파일 검색과 같고 `category`가 없습니다. 대신 `path`가 있습니다(지정한 폴더만 찾고 다른 조건은 무시).
`q`, `path`, `startDate`/`endDate` 중 하나 이상이 필요합니다.

> **경로 → ID 변환에 사용할 수 있습니다.** `path=/문서/사진/`로 폴더 검색을 하면 그 폴더의 `resourceId`를 얻을 수 있습니다. 단, 검색 한도(분당 30회)를 사용합니다.

### 7.16 휴지통 목록 — `GET /v1/drive/trash`

쿼리 `sort`(기본값 `deletedAt,desc`), `count`, `cursor`. 항목에 `deletedAt`이 추가되고 `isFavorite`, `isHidden`은 없습니다.

### 7.17 휴지통 복원 — `POST /v1/drive/trash/{resourceId}/restore`

바디: `isOverwrite`. 원래 위치로 복원합니다. 응답 200.

### 7.18 휴지통 개별 영구 삭제 — `DELETE /v1/drive/trash/{resourceId}`
### 7.19 휴지통 비우기 — `DELETE /v1/drive/trash`

영구 삭제이며 되돌릴 수 없습니다. 응답 204.

## 8. 문서의 모호한 점과 실측 목록

실제 토큰으로 확인해야 할 항목입니다. 결과는 [실측 기록](verification-log.md)에 있습니다. V1, V3, V6, V7, V9, V10, V12는 확인했습니다. V4(이어올리기)는 동작을 재현하지 못했고, V5(`modifiedTime`)는 서버가 형식을 검증하지 않습니다. V2, V8은 일부만 확인했습니다.

| # | 항목 | 추정 |
|---|---|---|
| V1 | `type` 필드 값 | `file`, `folder` |
| V2 | `category` 값 목록 | 검색의 `category` 값과 같음 |
| V3 | 스토리지 업로드 응답 형식 | 미상 |
| V4 | 이어올리기 바이트 전송 방법 | 미상 |
| V5 | `modifiedTime` 형식 | RFC 3339 |
| V6 | 업로드·다운로드 URL에 Authorization 필요 여부 | 필요 없음 |
| V7 | 같은 이름일 때 `isOverwrite=false` 응답 | 409 |
| V8 | 429 응답의 재시도 헤더 | 없음 |
| V9 | 이동·복원 200 응답 본문 | 없음 |
| V10 | `parentPath`, `path` 끝의 `/` 필요 여부 | 폴더는 `/`로 끝남 |
| V11 | 업로드 최대 크기 | `storage.maxFileBytes` (예시 50GiB) |
| V12 | 루트 폴더 `resourceId` 얻는 방법 | 루트 항목의 `parentId` |
