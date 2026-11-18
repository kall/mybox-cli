package main

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/kall/mybox-cli/internal/cli"
	"github.com/kall/mybox-cli/internal/fakeserver"
)

func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){"mybox-cli": func() { os.Exit(cli.Main()) }})
}

// TestScript는 testdata/script/*.txtar 시나리오를 가짜 MYBOX 서버로 실행한다.
func TestScript(t *testing.T) {
	testscript.Run(t, testscript.Params{
		Dir: "../../testdata/script",
		Setup: func(env *testscript.Env) error {
			s := fakeserver.New()
			env.Defer(s.Close)
			docs := s.AddFolder("", "문서")
			s.AddFile(docs, "회의록.pdf", []byte("pdf-content"))
			s.AddFile(docs, "메모.txt", []byte("hello memo\n"))
			s.AddFolder(docs, "2026")
			s.AddFolder("", "사진")
			s.AddFile("", "readme.md", []byte("# readme\n"))
			env.Setenv("MYBOX_BASE_URL", s.URL)
			env.Setenv("MYBOX_TOKEN", fakeserver.Token)
			env.Setenv("MYBOX_RETRY_BASE_DELAY", "1ms")
			env.Setenv("MYBOX_CONFIG", env.WorkDir+"/no-config.yaml")
			env.Setenv("ROOT_ID", s.RootID())
			env.Setenv("DOCS_ID", docs)
			return nil
		},
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			// exit-code N 명령 인자... : 종료 코드가 N인지 검사한다.
			"exit-code": func(ts *testscript.TestScript, neg bool, args []string) {
				if len(args) < 2 {
					ts.Fatalf("usage: exit-code N command args...")
				}
				want, _ := strconv.Atoi(args[0])
				err := ts.Exec(args[1], args[2:]...)
				got := 0
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					got = ee.ExitCode()
				} else if err != nil {
					ts.Fatalf("exec: %v", err)
				}
				if got != want {
					ts.Fatalf("exit code %d, want %d", got, want)
				}
			},
			// stdout2env NAME : 직전 stdout(앞뒤 공백 제거)을 환경 변수에 넣는다.
			"stdout2env": func(ts *testscript.TestScript, neg bool, args []string) {
				ts.Setenv(args[0], strings.TrimSpace(ts.ReadFile("stdout")))
			},
		},
	})
}
