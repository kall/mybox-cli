package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/kall/mybox-cli/internal/auth"
	"github.com/kall/mybox-cli/internal/mybox"
)

// ---- 검색 ----

func (a *App) searchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search",
		Short: "파일/폴더 검색 (분당 30회 제한)",
		Long: `파일이나 폴더를 이름으로 검색한다. 검색 API는 분당 30회로 제한된다.
CLI는 호출 간격을 자동으로 조절한다(처음 5회 이후 2초에 1회).

날짜(--from, --to)는 YYYY-MM-DD 또는 RFC 3339다. 날짜만 쓰면 KST 기준으로
--from은 그날 0시, --to는 그날 23:59:59로 본다.`,
	}
	cmd.AddCommand(a.searchSub(true), a.searchSub(false))
	return cmd
}

func (a *App) searchSub(files bool) *cobra.Command {
	var o mybox.SearchOptions
	var from, to, in string
	var l listFlags
	use, short, api := "files [검색어]", "파일 검색", "GET /v1/search/resources/files"
	ex := examples(
		"mybox-cli search files '회의록 pdf'",
		"mybox-cli search files --category image --from 2026-01-01 --to 2026-01-31 --all",
		"mybox-cli search files 보고서 --in /문서 --jq '.resources[].path'",
	)
	long := `파일을 검색한다. 검색어의 공백과 확장자는 AND로 처리한다(예: '1월 회의록 pdf').
검색어, --category, --from/--to 중 하나 이상이 필요하다. 결과에는 path, parentPath가 있다.`
	if !files {
		use, short, api = "folders [검색어]", "폴더 검색", "GET /v1/search/resources/folders"
		ex = examples(
			"mybox-cli search folders 프로젝트",
			"mybox-cli search folders --path /문서/2026",
		)
		long = `폴더를 검색한다. 검색어의 공백은 AND로 처리한다.
검색어, --path, --from/--to 중 하나 이상이 필요하다. --path를 쓰면 그 폴더만 찾고 다른 조건은 무시한다.`
	}
	cmd := &cobra.Command{
		Use:     use,
		Short:   short,
		Long:    long + "\n\nAPI: " + api,
		Example: ex,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				o.Query = args[0]
			}
			var err error
			if o.StartDate, err = parseDateFlag("--from", from, false); err != nil {
				return err
			}
			if o.EndDate, err = parseDateFlag("--to", to, true); err != nil {
				return err
			}
			if in != "" {
				o.ParentPath = mybox.CleanPath(in)
				if o.ParentPath != "/" {
					o.ParentPath += "/"
				}
			}
			if o.Category != "" && !slices.Contains(mybox.SearchCategories, o.Category) {
				return mybox.UsageError("--category는 %s 중 하나여야 합니다", strings.Join(mybox.SearchCategories, ", "))
			}
			if o.DateField != "" && o.DateField != "created" && o.DateField != "modified" {
				return mybox.UsageError("--date-field는 created 또는 modified여야 합니다")
			}
			c, err := a.Client()
			if err != nil {
				return err
			}
			if l.all && l.count == 0 {
				l.count = 200
			}
			return a.printPages(cmd.Context(), &l, func(ctx context.Context, cursor string) (json.RawMessage, error) {
				q := o
				q.Count, q.Cursor = l.count, cursor
				if files {
					return c.SearchFiles(ctx, q)
				}
				return c.SearchFolders(ctx, q)
			})
		},
	}
	f := cmd.Flags()
	if files {
		f.StringVar(&o.Category, "category", "", "파일 종류: "+strings.Join(mybox.SearchCategories, "|"))
	} else {
		f.StringVar(&o.Path, "path", "", "이 폴더만 찾음 (예: /문서/2026). 다른 조건은 무시")
	}
	f.StringVar(&from, "from", "", "검색 시작일 (YYYY-MM-DD 또는 RFC 3339)")
	f.StringVar(&to, "to", "", "검색 종료일 (YYYY-MM-DD 또는 RFC 3339)")
	f.StringVar(&o.DateField, "date-field", "", "날짜 기준: created(기본) | modified")
	f.StringVar(&in, "in", "", "이 폴더 아래에서만 검색 (경로)")
	l.register(cmd, "페이지 크기 (20~200, 기본 20)")
	return cmd
}

func parseDateFlag(name, v string, endOfDay bool) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	var (
		t   time.Time
		err error
	)
	if endOfDay {
		t, err = auth.ParseDate(v)
	} else {
		t, err = auth.ParseDateStart(v)
	}
	if err != nil {
		return nil, mybox.UsageError("%s 형식이 올바르지 않습니다 (YYYY-MM-DD 또는 RFC 3339): %s", name, v)
	}
	return &t, nil
}

// ---- 휴지통 ----

func (a *App) trashCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trash",
		Short: "휴지통 조회, 복원, 영구 삭제",
		Long:  "휴지통의 항목을 다룬다. 휴지통 항목은 ID로 지정한다('mybox-cli trash ls'의 resourceId).",
	}

	var l listFlags
	ls := &cobra.Command{
		Use:   "ls",
		Short: "휴지통 목록 조회",
		Long: `휴지통 목록을 조회한다. 기본 정렬은 deletedAt,desc(최근 삭제 순)이다.

API: GET /v1/drive/trash`,
		Example: examples(
			"mybox-cli trash ls --jq '.resources[] | {name, resourceId, deletedAt}'",
			"mybox-cli trash ls --all --ndjson",
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			if l.all && l.count == 0 {
				l.count = 1000
			}
			return a.printPages(cmd.Context(), &l, func(ctx context.Context, cursor string) (json.RawMessage, error) {
				return c.ListTrash(ctx, mybox.ListOptions{Sort: l.sort, Count: l.count, Cursor: cursor})
			})
		},
	}
	ls.Flags().StringVar(&l.sort, "sort", "", "정렬 '기준,순서'. 기준: deletedAt|name|type|location|size (기본 deletedAt,desc)")
	l.register(ls, "페이지 크기 (기본 100, 최대 1000)")

	var overwrite bool
	restore := &cobra.Command{
		Use:   "restore <ID>...",
		Short: "휴지통 항목을 원래 위치로 복원",
		Long: `휴지통 항목을 원래 위치로 복원한다. 같은 이름이 있으면 409 오류다(--overwrite로 덮어씀).

API: POST /v1/drive/trash/{resourceId}/restore`,
		Example: examples("mybox-cli trash restore bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww"),
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			return a.forEach(cmd.Context(), "restore", args, func(ctx context.Context, arg string) (string, error) {
				id, err := trashID(arg)
				if err != nil {
					return "", err
				}
				return id, c.RestoreTrash(ctx, id, overwrite)
			})
		},
	}
	restore.Flags().BoolVar(&overwrite, "overwrite", false, "원래 위치에 같은 이름이 있으면 덮어씀")

	var yesRm bool
	rm := &cobra.Command{
		Use:   "rm <ID>...",
		Short: "휴지통 항목 영구 삭제 (--yes 필요)",
		Long: `휴지통 항목을 영구 삭제한다. 되돌릴 수 없으므로 --yes가 필요하다.
--yes가 없으면 종료 코드 10으로 끝난다.

API: DELETE /v1/drive/trash/{resourceId}`,
		Example: examples(
			"mybox-cli trash rm bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww --dry-run",
			"mybox-cli trash rm bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww --yes",
		),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.confirm(yesRm, "휴지통 항목 영구 삭제", map[string]any{"targets": args}); err != nil {
				return err
			}
			c, err := a.Client()
			if err != nil {
				return err
			}
			return a.forEach(cmd.Context(), "purge", args, func(ctx context.Context, arg string) (string, error) {
				id, err := trashID(arg)
				if err != nil {
					return "", err
				}
				return id, c.DeleteTrash(ctx, id)
			})
		},
	}
	rm.Flags().BoolVar(&yesRm, "yes", false, "영구 삭제를 확인함")

	var yesEmpty bool
	empty := &cobra.Command{
		Use:   "empty",
		Short: "휴지통 비우기 (--yes 필요)",
		Long: `휴지통의 모든 항목을 영구 삭제한다. 되돌릴 수 없으므로 --yes가 필요하다.
--yes가 없으면 휴지통 항목 수를 details에 담아 종료 코드 10으로 끝난다.

API: DELETE /v1/drive/trash`,
		Example: examples("mybox-cli trash empty", "mybox-cli trash empty --yes"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			if !yesEmpty && !a.dryRun {
				details := map[string]any{}
				if raw, err := c.ListTrash(cmd.Context(), mybox.ListOptions{Count: 1}); err == nil {
					var t struct{ FileCount, SubFolderCount int }
					if json.Unmarshal(raw, &t) == nil {
						details["fileCount"], details["subFolderCount"] = t.FileCount, t.SubFolderCount
					}
				}
				return a.confirm(false, "휴지통 비우기", details)
			}
			if err := c.EmptyTrash(cmd.Context()); err != nil {
				return err
			}
			return a.p.Print(okResult("empty-trash"))
		},
	}
	empty.Flags().BoolVar(&yesEmpty, "yes", false, "휴지통 비우기를 확인함")

	cmd.AddCommand(ls, restore, rm, empty)
	return cmd
}

func trashID(arg string) (string, error) {
	kind, v, err := mybox.ParseTarget(arg)
	if err != nil {
		return "", err
	}
	if kind != mybox.TargetID {
		return "", mybox.NewError(mybox.CodeInvalidTarget, mybox.ExitUsage, "휴지통 항목은 ID로 지정해야 합니다: "+arg, "'mybox-cli trash ls'로 resourceId를 확인하세요.")
	}
	return v, nil
}

// ---- 저장소 ----

func (a *App) storageCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "storage", Short: "용량, 파일 수, 휴지통 자동 삭제 주기"}
	get := &cobra.Command{
		Use:   "get",
		Short: "내 파일 속성 조회",
		Long: `총 용량(quotaBytes), 사용량(usedBytes), 업로드 최대 크기(maxFileBytes),
휴지통 자동 삭제 주기(trashAutoDeleteDays), 종류별 파일 수(fileCounts)를 조회한다.

API: GET /v1/drive/storage`,
		Example: examples("mybox-cli storage get", "mybox-cli storage get --jq '.quotaBytes - .usedBytes'"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			_, raw, err := c.Storage(cmd.Context())
			if err != nil {
				return err
			}
			return a.p.Print(raw)
		},
	}
	set := &cobra.Command{
		Use:   "set-trash-days <0|5|15|30|50>",
		Short: "휴지통 자동 삭제 주기 설정",
		Long: `휴지통 자동 삭제 주기를 일 단위로 설정한다. 0은 자동 삭제를 끈다.
계정 전체 설정이다.

API: PATCH /v1/drive/storage`,
		Example: examples("mybox-cli storage set-trash-days 30"),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := strconv.Atoi(args[0])
			if err != nil {
				return mybox.UsageError("숫자여야 합니다: %s", args[0])
			}
			c, err := a.Client()
			if err != nil {
				return err
			}
			raw, err := c.SetTrashAutoDeleteDays(cmd.Context(), n)
			if err != nil {
				return err
			}
			return a.p.Print(raw)
		},
	}
	cmd.AddCommand(get, set)
	return cmd
}

// ---- 인증 ----

func (a *App) authCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "토큰 저장, 삭제, 상태 확인",
		Long: `개인 액세스 토큰(PAT)을 관리한다. 토큰은 MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리에서 발급한다.
토큰을 자동으로 발급하는 공식 방법은 없다.

토큰 우선순위: MYBOX_TOKEN 환경 변수 > OS 자격 증명 저장소(auth login).
토큰은 평문 파일에 저장하지 않는다.`,
	}

	var stdin, noVerify bool
	var expiresIn, expiresAt string
	login := &cobra.Command{
		Use:   "login --token-stdin",
		Short: "토큰을 OS 자격 증명 저장소에 저장",
		Long: `stdin으로 받은 토큰을 확인한 뒤 OS 자격 증명 저장소(macOS Keychain, Windows Credential Manager,
Linux Secret Service)에 저장한다. 만료일을 주면 만료 7일 전부터 경고한다.`,
		Example: examples(
			"printf %s \"$PAT\" | mybox-cli auth login --token-stdin --expires-in 90d",
			"mybox-cli auth login --token-stdin --expires-at 2027-02-16 < token.txt",
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !stdin {
				return mybox.UsageError("--token-stdin이 필요합니다 (셸 기록에 토큰이 남지 않도록 stdin으로만 받습니다)")
			}
			b, err := io.ReadAll(io.LimitReader(a.in, 4096))
			if err != nil {
				return err
			}
			token := strings.TrimSpace(string(b))
			if token == "" {
				return mybox.UsageError("stdin에서 토큰을 읽지 못했습니다")
			}
			cred := &auth.Credential{Token: token}
			switch {
			case expiresIn != "" && expiresAt != "":
				return mybox.UsageError("--expires-in과 --expires-at은 함께 쓸 수 없습니다")
			case expiresIn != "":
				days, err := strconv.Atoi(strings.TrimSuffix(expiresIn, "d"))
				if err != nil || days <= 0 {
					return mybox.UsageError("--expires-in 형식은 90d 같은 일 수입니다: %s", expiresIn)
				}
				t := a.now().Add(time.Duration(days) * 24 * time.Hour).In(auth.KST)
				cred.ExpiresAt = &t
			case expiresAt != "":
				t, err := auth.ParseDate(expiresAt)
				if err != nil {
					return mybox.UsageError("--expires-at 형식은 YYYY-MM-DD 또는 RFC 3339입니다: %s", expiresAt)
				}
				cred.ExpiresAt = &t
			}
			if !noVerify {
				c, err := mybox.New(mybox.Options{BaseURL: a.cfg.BaseURL, Token: token, Timeout: a.cfg.Timeout, UserAgent: "mybox-cli/" + Build.Version})
				if err != nil {
					return err
				}
				if _, _, err := c.Storage(cmd.Context()); err != nil {
					return err
				}
			}
			if a.planLocal("keyring에 토큰 저장: " + string(auth.SourceKeyring)) {
				return nil
			}
			if err := a.store.Save(cred); err != nil {
				return err
			}
			res := okResult("login", "source", auth.SourceKeyring, "verified", !noVerify)
			if cred.ExpiresAt != nil {
				res["expiresAt"] = cred.ExpiresAt.Format(time.RFC3339)
			}
			if os.Getenv(auth.EnvToken) != "" {
				a.p.Warn("MYBOX_TOKEN 환경 변수가 설정되어 있어 저장한 토큰보다 우선합니다.")
			}
			return a.p.Print(res)
		},
	}
	login.Flags().BoolVar(&stdin, "token-stdin", false, "stdin에서 토큰을 읽음 (필수)")
	login.Flags().StringVar(&expiresIn, "expires-in", "", "토큰 유효기간 (예: 30d, 90d, 180d)")
	login.Flags().StringVar(&expiresAt, "expires-at", "", "토큰 만료일 (YYYY-MM-DD)")
	login.Flags().BoolVar(&noVerify, "no-verify", false, "저장 전에 API로 토큰을 확인하지 않음")

	logout := &cobra.Command{
		Use:   "logout",
		Short: "저장한 토큰 삭제",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.planLocal("keyring에서 토큰 삭제: " + string(auth.SourceKeyring)) {
				return nil
			}
			removed, err := a.store.Delete()
			if err != nil {
				return err
			}
			return a.p.Print(okResult("logout", "removed", removed))
		},
	}

	status := &cobra.Command{
		Use:   "status",
		Short: "토큰 출처, 유효 여부, 만료일 확인",
		Long: `토큰을 어디서 읽었는지(env 또는 keyring), API 호출이 되는지, 만료까지 며칠 남았는지 출력한다.
토큰 값은 출력하지 않는다. 토큰이 유효하지 않으면 종료 코드 3이다.`,
		Example: examples("mybox-cli auth status"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			res := map[string]any{"source": a.cred.Source, "tokenPrefix": tokenPrefix(a.cred.Token)}
			if a.cred.ExpiresAt != nil {
				res["expiresAt"] = a.cred.ExpiresAt.Format(time.RFC3339)
				res["daysLeft"] = *a.cred.DaysLeft(a.now())
			}
			_, _, err = c.Storage(cmd.Context())
			res["valid"] = err == nil
			if err != nil {
				_ = a.p.Print(res)
				return err
			}
			return a.p.Print(res)
		},
	}
	cmd.AddCommand(login, logout, status)
	return cmd
}

// tokenPrefix는 토큰 종류만 알 수 있게 앞 8자(mbx_pat_)만 보여 준다.
func tokenPrefix(t string) string {
	if len(t) <= 8 {
		return "***"
	}
	return t[:8] + "***"
}

// ---- 원시 호출 ----

func (a *App) apiCmd() *cobra.Command {
	var data string
	cmd := &cobra.Command{
		Use:   "api <METHOD> <PATH>",
		Short: "임의의 Open API 호출 (인증, 재시도 적용)",
		Long: `MYBOX Open API를 직접 호출한다. 전용 명령이 없는 새 API에 쓴다.
PATH는 /v1/로 시작하는 경로이고 쿼리 문자열을 포함할 수 있다.
--data는 JSON 문자열, @파일, 또는 -(stdin)이다.`,
		Example: examples(
			"mybox-cli api GET /v1/drive/storage",
			"mybox-cli api GET '/v1/drive/resources?count=5&sort=name,asc'",
			"mybox-cli api POST /v1/drive/folders --data '{\"folderName\":\"새폴더\"}'",
		),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var body []byte
			switch {
			case data == "-":
				b, err := io.ReadAll(bufio.NewReader(a.in))
				if err != nil {
					return err
				}
				body = b
			case strings.HasPrefix(data, "@"):
				b, err := os.ReadFile(data[1:])
				if err != nil {
					return mybox.UsageError("--data 파일을 읽을 수 없습니다: %v", err)
				}
				body = b
			default:
				body = []byte(data)
			}
			c, err := a.Client()
			if err != nil {
				return err
			}
			raw, err := c.Raw(cmd.Context(), args[0], args[1], body)
			if err != nil {
				return err
			}
			if len(raw) == 0 {
				return a.p.Print(okResult("api", "method", strings.ToUpper(args[0]), "path", args[1]))
			}
			return a.p.Print(raw)
		},
	}
	cmd.Flags().StringVar(&data, "data", "", "요청 바디 JSON, @파일, 또는 - (stdin)")
	return cmd
}

// ---- 버전 ----

func (a *App) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "버전 정보",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.p.Print(map[string]any{
				"version": Build.Version, "commit": Build.Commit, "date": Build.Date,
				"go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
			})
		},
	}
}
