# 토큰 자동 발급 가능성 조사

- 조사일: 2026-11-18
- 결론: **공식 방법으로는 자동 발급할 수 없습니다.** CLI는 사용자가 웹에서 직접 발급한 PAT를 보관하고, 만료가 가까워지면 알리는 방식으로 만듭니다.

## 1. 확인한 사실

| 항목 | 내용 | 근거 |
|---|---|---|
| 인증 방식 | Open API는 PAT(`Authorization: Bearer mbx_pat_...`)만 받음. OAuth, client_id, scope, refresh 관련 내용 없음 | 개발자 문서 전체, 개발자 사이트 JS 번들 |
| 401 응답 | `WWW-Authenticate` 헤더 없음 (다른 인증 방식을 안내하지 않음) | 직접 호출 |
| 네이버 로그인(OAuth) | 네아로 토큰을 쓰는 API는 회원 프로필, 카페, 캘린더뿐. MYBOX 없음 | developers.naver.com Open API 목록 |
| 갱신 | 갱신 API 없음. 만료 7일 전, 1일 전, 만료 1일 후 이메일 안내 → 새로 발급 | getting-started, 공식 블로그(2026-08-10) |
| 웹 내부 API | MYBOX 웹 설정 화면은 `https://api.mybox.naver.com/api/v1/me/pat` (GET 목록, POST 생성 `{validDays, name}`, DELETE, PATCH)를 **네이버 로그인 쿠키**로 호출 | MYBOX 웹 공개 JS 번들 |
| 로그인 자동화 | 로그인 폼에 캡차(`ncaptcha`), 브라우저 행위 데이터(`bvsd`), 암호화 전송이 있음 | nid.naver.com 로그인 폼 |

## 2. 경로별 판단

| 경로 | 판단 | 이유 |
|---|---|---|
| A. 웹에서 수동 발급 → CLI가 보관 | **채택** | 약관 문제 없음. 30~180일마다 한 번만 작업하면 됨 |
| B. 브라우저 쿠키로 웹 내부 API 호출 | 채택하지 않음 | 비공식 API라 예고 없이 바뀔 수 있음. 쿠키는 계정 전체 권한이라 유출 피해가 큼. MYBOX 약관의 "부정한 방법" 금지 조항에 걸릴 수 있음 |
| C. 아이디/비밀번호 스크립트 로그인 | **사용 금지** | 네이버 이용약관이 자동화 수단으로 로그인하는 것과 캡차 우회를 명시적으로 금지함. 계정 보호 조치 위험 |
| D. 네이버 로그인(OAuth) 앱 등록 | 불가능 | MYBOX가 네아로 API 목록에 없음 |
| E. 공식 지원 요청 | 선택 | 고객센터에 OAuth나 갱신 API를 요청할 수 있음. 현재 공지된 계획은 없음 |

## 3. CLI에 반영할 내용

- `auth login`에서 만료일을 함께 받습니다: `--expires-in 90d` 또는 `--expires-at 2027-02-16`. Open API에는 만료일을 조회하는 API가 없기 때문입니다.
- 만료일은 토큰과 함께 OS 자격 증명 저장소에 저장합니다.
- 만료 7일 전부터 모든 명령이 stderr에 경고를 출력합니다(stdout JSON은 바꾸지 않음).
- `auth status`는 `source`(env/keyring), `valid`, `expiresAt`, `daysLeft`를 출력합니다.
- 401을 받으면 힌트에 발급 위치(MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리)를 넣습니다.

## 4. 확인하지 못한 부분

- 웹 내부 API가 쿠키 외에 Origin 검사나 CSRF 검증을 하는지 (호출하지 않음)
- PAT로 웹 내부 API를 호출할 수 있는지 (번들에서는 쿠키 인증만 사용하므로 불가능할 것으로 추정)
- 약관에 나오는 별도 'API 운영정책' 문서 (찾지 못함)

## 출처

- <https://developers.mybox.naver.com/getting-started>
- <https://blog.naver.com/myboxteam/224373778127> (MYBOX Open API 지원 안내)
- <https://mybox.naver.com/about/terms/service> (MYBOX 이용약관)
- <https://policy.naver.com/rules/service.html> (네이버 이용약관)
- <https://developers.naver.com/docs/common/openapiguide/apilist.md>
