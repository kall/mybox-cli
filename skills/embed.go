// Package skills는 실행 파일에 넣는 에이전트 skill 원본이다.
package skills

import _ "embed"

// MyboxCLI는 skills/mybox-cli/SKILL.md 원본이다.
// 앞머리 version은 자리표시자이고, 출력하거나 설치할 때 실제 CLI 버전으로 바꾼다.
//
//go:embed mybox-cli/SKILL.md
var MyboxCLI []byte
