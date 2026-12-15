// Package cli는 mybox-cli의 cobra 명령을 정의한다.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/kall/mybox-cli/internal/auth"
	"github.com/kall/mybox-cli/internal/config"
	"github.com/kall/mybox-cli/internal/mybox"
	"github.com/kall/mybox-cli/internal/output"
)

// BuildInfo는 빌드할 때 -ldflags로 넣는 정보다.
type BuildInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Build는 main 패키지가 채운다.
var Build = BuildInfo{Version: "dev", Commit: "none", Date: "unknown"}

// App은 한 번 실행하는 동안의 상태다.
type App struct {
	in       io.Reader
	out, err io.Writer

	cfg      *config.Config
	p        *output.Printer
	store    *auth.Store
	client   *mybox.Client
	cred     *auth.Credential
	recorder *mybox.DryRunRecorder
	now      func() time.Time

	// 전역 플래그
	pretty  bool
	jq      string
	raw     bool
	format  string
	dryRun  bool
	quiet   bool
	timeout time.Duration
}

// Main은 프로세스 진입점이다.
func Main() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

// Run은 인자로 명령을 실행하고 종료 코드를 돌려준다.
func Run(ctx context.Context, args []string, in io.Reader, out, errw io.Writer) int {
	app := &App{in: in, out: out, err: errw, store: auth.NewStore(), now: time.Now,
		p: &output.Printer{Out: out, Err: errw, Format: output.FormatJSON}}
	root := app.newRoot()
	root.SetArgs(args)
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(errw)

	err := root.ExecuteContext(ctx)
	if app.dryRun && app.recorder != nil && (err == nil || errors.Is(err, mybox.ErrDryRun)) {
		reqs := app.recorder.Requests()
		plan := map[string]any{"dryRun": true, "requests": reqs}
		if actions := app.recorder.Actions(); len(actions) > 0 {
			plan["actions"] = actions
		}
		app.p.Suppress = false
		if perr := app.p.Print(plan); perr != nil {
			return app.p.Error(perr)
		}
		return mybox.ExitOK
	}
	if err == nil {
		return mybox.ExitOK
	}
	if errors.Is(err, context.Canceled) {
		app.p.Error(mybox.NewError("CLI_INTERRUPTED", 130, "중단되었습니다", ""))
		return 130
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return app.p.Error(mybox.NewError(mybox.CodeNetwork, mybox.ExitServer, "제한 시간을 넘었습니다", "--timeout을 늘리세요."))
	}
	var me *mybox.Error
	if !errors.As(err, &me) {
		// RunE 밖에서 생긴 오류는 cobra의 인자·플래그 검사 오류다.
		me = mybox.NewError(mybox.CodeUsage, mybox.ExitUsage, err.Error(), "'mybox-cli <명령> --help'로 사용법을 확인하세요.")
	}
	return app.p.Error(me)
}

func (a *App) newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "mybox-cli",
		Short: "네이버 MYBOX Open API CLI (AI 에이전트용)",
		Long: `mybox-cli는 네이버 MYBOX Open API를 셸 명령으로 호출한다.

출력 규칙:
  - stdout에는 결과 JSON만 출력한다. 진행 상황·경고는 stderr에 쓴다.
  - 오류는 stderr에 {"error":{...}} JSON으로 쓰고 종료 코드를 돌려준다.
  - 'mybox-cli schema'는 전체 명령, 플래그, 종료 코드를 JSON으로 출력한다.

대상 지정:
  - /로 시작하면 MYBOX 경로 (예: /문서/회의록.pdf)
  - 그 외는 resourceId (예: bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww, id: 접두사 선택)

인증:
  MYBOX_TOKEN 환경 변수 또는 'mybox-cli auth login --token-stdin'으로 저장한 토큰을 쓴다.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return a.setup(cmd)
		},
	}
	root.CompletionOptions.HiddenDefaultCmd = true
	pf := root.PersistentFlags()
	pf.BoolVar(&a.pretty, "pretty", false, "JSON을 들여쓰기해서 출력")
	pf.StringVar(&a.jq, "jq", "", "결과에 jq 식을 적용 (예: '.resources[].name')")
	pf.BoolVarP(&a.raw, "raw", "r", false, "--jq 결과가 문자열이면 따옴표 없이 출력")
	pf.StringVar(&a.format, "format", "json", "출력 형식: json | table")
	pf.BoolVar(&a.dryRun, "dry-run", false, "쓰기 요청을 보내지 않고 보낼 요청을 출력 (조회 요청은 보냄)")
	pf.BoolVarP(&a.quiet, "quiet", "q", false, "stderr 진행 상황과 경고를 끔")
	pf.DurationVar(&a.timeout, "timeout", 0, "API 요청 1건의 제한 시간 (기본 60s, 업로드·다운로드 전송에는 적용 안 함)")

	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return mybox.NewError(mybox.CodeUsage, mybox.ExitUsage, err.Error(), "'"+c.CommandPath()+" --help'로 사용법을 확인하세요.")
	})

	root.AddGroup(&cobra.Group{ID: "files", Title: "파일/폴더:"}, &cobra.Group{ID: "other", Title: "기타:"})
	for _, c := range []*cobra.Command{
		a.lsCmd(), a.statCmd(), a.mkdirCmd(), a.uploadCmd(), a.downloadCmd(),
		a.cpCmd(), a.mvCmd(), a.renameCmd(), a.rmCmd(), a.favCmd(true), a.favCmd(false),
	} {
		c.GroupID = "files"
		root.AddCommand(c)
	}
	for _, c := range []*cobra.Command{
		a.searchCmd(), a.trashCmd(), a.storageCmd(), a.urlCmd(), a.authCmd(),
		a.apiCmd(), a.schemaCmd(root), a.skillCmd(), a.versionCmd(),
	} {
		c.GroupID = "other"
		root.AddCommand(c)
	}
	return root
}

func (a *App) setup(cmd *cobra.Command) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	a.cfg = cfg
	a.p.Pretty = a.pretty || cfg.Output.Pretty
	a.p.Raw = a.raw
	a.p.Quiet = a.quiet
	switch output.Format(a.format) {
	case output.FormatJSON, output.FormatTable:
		a.p.Format = output.Format(a.format)
	default:
		return mybox.UsageError("--format은 json 또는 table이어야 합니다: %s", a.format)
	}
	if err := a.p.SetJQ(a.jq); err != nil {
		return err
	}
	if a.dryRun {
		a.recorder = &mybox.DryRunRecorder{}
		a.p.Suppress = true
	}
	return nil
}

// Client는 API 클라이언트를 만든다. 토큰이 필요한 명령에서만 부른다.
func (a *App) Client() (*mybox.Client, error) {
	if a.client != nil {
		return a.client, nil
	}
	cred, err := a.store.Load()
	if err != nil {
		return nil, err
	}
	a.cred = cred
	if days := cred.DaysLeft(a.now()); days != nil && *days <= int(auth.WarnBefore.Hours()/24) {
		if *days <= 0 {
			a.p.Warn("토큰이 만료되었습니다(%s). MYBOX 웹에서 새 토큰을 발급하세요.", cred.ExpiresAt.Format("2006-01-02"))
		} else {
			a.p.Warn("토큰이 %d일 뒤 만료됩니다(%s). MYBOX 웹에서 새 토큰을 발급하세요.", *days, cred.ExpiresAt.Format("2006-01-02"))
		}
	}
	timeout := a.cfg.Timeout
	if a.timeout > 0 {
		timeout = a.timeout
	}
	c, err := mybox.New(mybox.Options{
		BaseURL:   a.cfg.BaseURL,
		Token:     cred.Token,
		Timeout:   timeout,
		Retry:     mybox.RetryPolicy{MaxAttempts: a.cfg.Retry.MaxAttempts, BaseDelay: a.cfg.Retry.BaseDelay, MaxDelay: 30 * time.Second},
		UserAgent: "mybox-cli/" + Build.Version,
		DryRun:    a.recorder,
		Logf:      func(f string, args ...any) { a.p.Info(f, args...) },
	})
	if err != nil {
		return nil, err
	}
	a.client = c
	return c, nil
}

// ---- 공통 도우미 ----

// listFlags는 페이지 단위 목록 명령의 공통 플래그다.
type listFlags struct {
	sort     string
	count    int
	cursor   string
	all      bool
	ndjson   bool
	maxPages int
}

func (l *listFlags) register(cmd *cobra.Command, countHelp string) {
	f := cmd.Flags()
	f.IntVar(&l.count, "count", 0, countHelp)
	f.StringVar(&l.cursor, "cursor", "", "다음 페이지 cursor (이전 응답의 responseMetaData.nextCursor)")
	f.BoolVar(&l.all, "all", false, "모든 페이지를 가져와서 resources를 합침")
	f.BoolVar(&l.ndjson, "ndjson", false, "--all과 함께 쓰면 항목마다 한 줄씩 출력")
	f.IntVar(&l.maxPages, "max-pages", 0, "--all에서 가져올 최대 페이지 수 (0은 제한 없음)")
}

func (a *App) printPages(ctx context.Context, l *listFlags, fetch mybox.PageFunc) error {
	if l.ndjson && !l.all {
		return mybox.UsageError("--ndjson은 --all과 함께 써야 합니다")
	}
	if !l.all {
		raw, err := fetch(ctx, l.cursor)
		if err != nil {
			return err
		}
		return a.p.Print(raw)
	}
	if l.ndjson {
		_, err := mybox.CollectAll(ctx, l.cursor, l.maxPages, fetch, a.p.Item)
		return err
	}
	raw, err := mybox.CollectAll(ctx, l.cursor, l.maxPages, fetch, nil)
	if err != nil {
		return err
	}
	return a.p.Print(raw)
}

// confirm은 되돌릴 수 없는 작업에 --yes가 있는지 확인한다. --dry-run이면 통과한다.
func (a *App) confirm(yes bool, what string, details any) error {
	if yes || a.dryRun {
		return nil
	}
	e := mybox.NewError(mybox.CodeConfirmRequired, mybox.ExitConfirmRequired,
		what+"은(는) 되돌릴 수 없습니다", "실행하려면 --yes를 붙이세요. 먼저 --dry-run으로 확인할 수 있습니다.")
	e.Details = details
	return e
}

// planLocal은 --dry-run이면 로컬 쓰기 작업 계획을 기록하고 true를 돌려준다.
// API 요청만 기록하는 dryRunDoer와 달리 keyring, 파일 쓰기는 여기서 막는다.
func (a *App) planLocal(action string) bool {
	if !a.dryRun {
		return false
	}
	if a.recorder != nil {
		a.recorder.AddAction(action)
	}
	return true
}

func okResult(action string, kv ...any) map[string]any {
	m := map[string]any{"ok": true, "action": action}
	for i := 0; i+1 < len(kv); i += 2 {
		m[fmt.Sprint(kv[i])] = kv[i+1]
	}
	return m
}

func mergeJSON(raw json.RawMessage, extra map[string]any) json.RawMessage {
	m := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			// 객체가 아니면 extra만 출력한다.
			m = map[string]any{}
		}
	}
	for k, v := range extra {
		m[k] = v
	}
	b, _ := mybox.MarshalJSON(m)
	return b
}

func examples(lines ...string) string {
	return "  " + strings.Join(lines, "\n  ")
}
