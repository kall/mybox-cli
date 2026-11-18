//go:build e2e

// 실서버 E2E 테스트. 실제 MYBOX 계정의 /mybox-cli-test 폴더 안에서만 작업한다.
//
//	MYBOX_E2E_TOKEN=... go test -tags e2e ./internal/cli/ -run E2E -v
//
// MYBOX_E2E_TOKEN이 없으면 저장소 루트 .env의 NAVER_TOKEN을 읽는다.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const e2eRoot = "/mybox-cli-test"

func e2eToken(t *testing.T) string {
	if v := os.Getenv("MYBOX_E2E_TOKEN"); v != "" {
		return v
	}
	f, err := os.Open("../../.env")
	if err != nil {
		t.Skip("MYBOX_E2E_TOKEN 또는 .env의 NAVER_TOKEN이 필요합니다")
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "NAVER_TOKEN="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	t.Skip("NAVER_TOKEN이 없습니다")
	return ""
}

type e2e struct {
	t     *testing.T
	token string
}

func (e *e2e) run(want int, args ...string) map[string]any {
	e.t.Helper()
	var out, errb bytes.Buffer
	e.t.Setenv("MYBOX_TOKEN", e.token)
	e.t.Setenv("MYBOX_CONFIG", filepath.Join(e.t.TempDir(), "none.yaml"))
	code := Run(context.Background(), append([]string{"-q"}, args...), strings.NewReader(""), &out, &errb)
	if code != want {
		e.t.Fatalf("mybox-cli %s: exit %d (want %d)\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, want, out.String(), errb.String())
	}
	m := map[string]any{}
	if want == 0 {
		_ = json.Unmarshal(out.Bytes(), &m)
	} else {
		_ = json.Unmarshal(errb.Bytes(), &m)
	}
	return m
}

func TestE2E(t *testing.T) {
	e := &e2e{t: t, token: e2eToken(t)}
	dir := fmt.Sprintf("%s/e2e-%d", e2eRoot, time.Now().Unix())

	e.run(0, "mkdir", "-p", dir+"/sub")
	defer func() {
		// 정리: 테스트 폴더를 휴지통으로 옮긴 뒤 그 항목만 영구 삭제한다.
		var out, errb bytes.Buffer
		Run(context.Background(), []string{"-q", "stat", dir, "-r", "--jq", ".resourceId"}, nil, &out, &errb)
		id := strings.TrimSpace(out.String())
		if id == "" {
			return
		}
		e.run(0, "rm", id)
		e.run(0, "trash", "rm", id, "--yes")
	}()

	local := filepath.Join(t.TempDir(), "e2e.txt")
	content := []byte("mybox-cli e2e 테스트\n")
	if err := os.WriteFile(local, content, 0o644); err != nil {
		t.Fatal(err)
	}

	up := e.run(0, "upload", local, dir)
	if int(up["fileSize"].(float64)) != len(content) {
		t.Fatalf("upload size: %v", up)
	}
	e.run(6, "upload", local, dir) // 같은 이름 409
	e.run(0, "upload", local, dir, "--overwrite")

	st := e.run(0, "stat", dir+"/e2e.txt")
	if st["type"] != "file" || st["category"] != "document" {
		t.Fatalf("stat: %v", st)
	}

	dl := filepath.Join(t.TempDir(), "dl.txt")
	e.run(0, "download", dir+"/e2e.txt", dl)
	if got, _ := os.ReadFile(dl); !bytes.Equal(got, content) {
		t.Fatalf("download content: %q", got)
	}

	e.run(0, "cp", dir+"/e2e.txt", dir+"/sub", "--name", "copy.txt")
	e.run(0, "rename", dir+"/sub/copy.txt", "renamed.txt")
	e.run(0, "mv", dir+"/sub/renamed.txt", dir)
	fav := e.run(0, "fav", dir+"/renamed.txt")
	if fav["isFavorite"] != true {
		t.Fatalf("fav: %v", fav)
	}
	e.run(0, "unfav", dir+"/renamed.txt")

	ls := e.run(0, "ls", dir, "--all")
	if n := len(ls["resources"].([]any)); n != 3 {
		t.Fatalf("ls: %d items %v", n, ls)
	}

	// 휴지통 왕복
	idOut := e.run(0, "stat", dir+"/renamed.txt")
	id := idOut["resourceId"].(string)
	e.run(0, "rm", dir+"/renamed.txt")
	e.run(5, "stat", dir+"/renamed.txt")
	e.run(0, "trash", "restore", id)
	e.run(0, "stat", dir+"/renamed.txt")

	// 검색 (분당 30회 한도 안에서 2회)
	sf := e.run(0, "search", "folders", "--path", dir)
	if len(sf["resources"].([]any)) != 1 {
		t.Fatalf("search folders: %v", sf)
	}
	e.run(0, "search", "files", "e2e", "--in", dir)

	e.run(0, "url", "download", dir+"/e2e.txt")
	e.run(0, "storage", "get")
	e.run(0, "auth", "status")
	e.run(10, "trash", "empty") // --yes 없이 확인 요구만 (실행 안 함)
}
