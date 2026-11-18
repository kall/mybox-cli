package cli

import (
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/kall/mybox-cli/internal/mybox"
)

// Operations는 api/openapi.yaml의 operationId와 그 API를 쓰는 명령의 대응표다.
// operations_test.go가 명세의 operation이 모두 여기에 있고, 명령이 실제로 있는지 검사한다.
var Operations = map[string][]string{
	"getStorage":                {"storage get"},
	"updateTrashAutoDeleteDays": {"storage set-trash-days"},
	"listRootResources":         {"ls"},
	"listFolderResources":       {"ls"},
	"getResource":               {"stat"},
	"createFolder":              {"mkdir"},
	"createUploadUrl":           {"upload", "url upload"},
	"createDownloadUrl":         {"download", "url download"},
	"copyResource":              {"cp"},
	"deleteResource":            {"rm"},
	"moveResource":              {"mv"},
	"renameResource":            {"rename"},
	"favoriteResource":          {"fav"},
	"unfavoriteResource":        {"unfav"},
	"searchFiles":               {"search files"},
	"searchFolders":             {"search folders"},
	"listTrash":                 {"trash ls"},
	"restoreTrashResource":      {"trash restore"},
	"deleteTrashResource":       {"trash rm"},
	"emptyTrash":                {"trash empty"},
}

type flagDoc struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Default   string `json:"default,omitempty"`
	Usage     string `json:"usage"`
}

type commandDoc struct {
	Command    string    `json:"command"`
	Usage      string    `json:"usage"`
	Summary    string    `json:"summary"`
	Details    string    `json:"details,omitempty"`
	Examples   []string  `json:"examples,omitempty"`
	Flags      []flagDoc `json:"flags,omitempty"`
	Operations []string  `json:"operations,omitempty"`
}

func (a *App) schemaCmd(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "전체 명령, 플래그, 종료 코드를 JSON으로 출력 (에이전트용)",
		Long: `에이전트가 처음 한 번 읽으면 되는 명령 카탈로그를 JSON으로 출력한다.
명령별 사용법, 설명, 예시, 플래그, 대응 API(operationId)와 전역 플래그, 종료 코드, 대상 지정 규칙을 담는다.`,
		Example: examples("mybox-cli schema --jq '.commands[] | {command, summary}'"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			byCmd := map[string][]string{}
			for op, cmds := range Operations {
				for _, c := range cmds {
					byCmd[c] = append(byCmd[c], op)
				}
			}
			var docs []commandDoc
			var walk func(c *cobra.Command)
			walk = func(c *cobra.Command) {
				if c.Hidden || c.Name() == "help" || c.Name() == "completion" {
					return
				}
				if c.Runnable() && c != root {
					path := strings.TrimPrefix(c.CommandPath(), root.Name()+" ")
					ops := byCmd[path]
					sort.Strings(ops)
					docs = append(docs, commandDoc{
						Command: path, Usage: c.UseLine(), Summary: c.Short, Details: c.Long,
						Examples: splitExamples(c.Example), Flags: flagDocs(c.LocalNonPersistentFlags()), Operations: ops,
					})
				}
				for _, sub := range c.Commands() {
					walk(sub)
				}
			}
			walk(root)
			sort.Slice(docs, func(i, j int) bool { return docs[i].Command < docs[j].Command })
			return a.p.Print(map[string]any{
				"name":        root.Name(),
				"version":     Build.Version,
				"globalFlags": flagDocs(root.PersistentFlags()),
				"targets": map[string]string{
					"path":   "/로 시작하는 MYBOX 경로 (예: /문서/회의록.pdf). 루트는 /",
					"id":     "그 외는 resourceId (API 응답 값 그대로, id: 접두사 선택)",
					"output": "stdout은 결과 JSON, stderr는 진행 상황과 오류 JSON {\"error\":{code,httpStatus,message,hint,requestId,retryable}}",
				},
				"exitCodes": map[string]string{
					"0": "성공", "1": "알 수 없는 오류", "2": "잘못된 사용법 (플래그, 인자, 모호한 경로, 400)",
					"3": "인증 실패 (401, 토큰 없음)", "4": "권한 없음 (403)", "5": "대상 없음 (404, 경로 없음)",
					"6": "충돌 (409, 로컬 파일 있음)", "7": "한도 초과 (429)", "8": "서버·네트워크 오류 (5xx)",
					"9": "용량 부족 (507)", "10": "확인 필요 (--yes 없이 영구 삭제)",
				},
				"environment": map[string]string{
					"MYBOX_TOKEN":              "개인 액세스 토큰",
					"MYBOX_TOKEN_EXPIRES_AT":   "토큰 만료일 YYYY-MM-DD (선택, 만료 경고용)",
					"MYBOX_BASE_URL":           "API 주소 (기본 " + mybox.DefaultBaseURL + ")",
					"MYBOX_TIMEOUT":            "요청 제한 시간 (예: 30s)",
					"MYBOX_RETRY_MAX_ATTEMPTS": "최대 시도 횟수 (기본 4)",
					"MYBOX_CONFIG":             "설정 파일 경로",
				},
				"commands": docs,
			})
		},
	}
}

func flagDocs(fs *pflag.FlagSet) []flagDoc {
	var out []flagDoc
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		d := flagDoc{Name: "--" + f.Name, Type: f.Value.Type(), Usage: f.Usage}
		if f.Shorthand != "" {
			d.Shorthand = "-" + f.Shorthand
		}
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" && f.DefValue != "0s" && f.DefValue != "[]" {
			d.Default = f.DefValue
		}
		out = append(out, d)
	})
	return out
}

func splitExamples(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
