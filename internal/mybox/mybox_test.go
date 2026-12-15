package mybox_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kall/mybox-cli/internal/fakeserver"
	"github.com/kall/mybox-cli/internal/mybox"
)

func newClient(t *testing.T, s *fakeserver.Server, rec *mybox.DryRunRecorder) *mybox.Client {
	t.Helper()
	c, err := mybox.New(mybox.Options{
		BaseURL: s.URL, Token: fakeserver.Token, DryRun: rec,
		Retry: mybox.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestParseTarget(t *testing.T) {
	cases := []struct {
		in   string
		kind mybox.TargetKind
		val  string
		err  bool
	}{
		{"/", mybox.TargetPath, "/", false},
		{"/문서//a.pdf/", mybox.TargetPath, "/문서/a.pdf", false},
		{"/a/../b", mybox.TargetPath, "/b", false},
		{"bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww", mybox.TargetID, "bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww", false},
		{"id:ab/c+d=", mybox.TargetID, "ab/c+d=", false},
		{"문서/a.pdf", 0, "", true},
		{"docs/a", 0, "", true}, // / 를 포함한 상대 경로는 ID로 보지 않음
		{"a b", 0, "", true},
		{"", 0, "", true},
	}
	for _, tc := range cases {
		kind, val, err := mybox.ParseTarget(tc.in)
		if (err != nil) != tc.err {
			t.Errorf("%q: err=%v", tc.in, err)
			continue
		}
		if err == nil && (kind != tc.kind || val != tc.val) {
			t.Errorf("%q: got (%v,%q) want (%v,%q)", tc.in, kind, val, tc.kind, tc.val)
		}
		if err != nil && mybox.AsError(err).ExitCode() != mybox.ExitUsage {
			t.Errorf("%q: exit code %d", tc.in, mybox.AsError(err).ExitCode())
		}
	}
}

func TestResolvePathAndRoot(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	docs := s.AddFolder("", "문서")
	sub := s.AddFolder(docs, "2026")
	f := s.AddFile(sub, "a.pdf", []byte("x"))
	s.AddFile("", "dup", nil)
	s.AddFile("", "dup", nil)
	c := newClient(t, s, nil)
	ctx := context.Background()

	it, err := c.ResolvePath(ctx, "/문서/2026/a.pdf")
	if err != nil || it.ID != f || it.Type != "file" {
		t.Fatalf("resolve: %+v %v", it, err)
	}
	root, err := c.ResolvePath(ctx, "/")
	if err != nil || root.ID != s.RootID() {
		t.Fatalf("root: %+v %v", root, err)
	}
	_, err = c.ResolvePath(ctx, "/문서/없음/a.pdf")
	if e := mybox.AsError(err); e.Code != mybox.CodeNotFoundPath || e.ExitCode() != mybox.ExitNotFound {
		t.Fatalf("not found: %v", err)
	}
	_, err = c.ResolvePath(ctx, "/dup")
	if e := mybox.AsError(err); e.Code != mybox.CodeAmbiguousPath {
		t.Fatalf("ambiguous: %v", err)
	}
	_, err = c.ResolvePath(ctx, "/문서/2026/a.pdf/x")
	if e := mybox.AsError(err); e.Code != mybox.CodeNotAFolder {
		t.Fatalf("not a folder: %v", err)
	}
}

func TestMkdirAll(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	s.AddFolder("", "a")
	c := newClient(t, s, nil)
	it, created, err := c.MkdirAll(context.Background(), "/a/b/c")
	if err != nil || !created || it.Path != "/a/b/c" {
		t.Fatalf("%+v %v %v", it, created, err)
	}
	it2, created, err := c.MkdirAll(context.Background(), "/a/b/c")
	if err != nil || created || it2.ID != it.ID {
		t.Fatalf("second: %+v %v %v", it2, created, err)
	}
}

func TestRetry(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	c := newClient(t, s, nil)
	ctx := context.Background()

	// GET은 503을 재시도한다.
	s.FailNext("/v1/drive/storage", 503, 2)
	if _, _, err := c.Storage(ctx); err != nil {
		t.Fatalf("GET should succeed after retry: %v", err)
	}
	// 폴더 생성(POST)은 503을 재시도하지 않는다(중복 생성 위험).
	s.FailNext("/v1/drive/folders", 503, 1)
	_, _, err := c.CreateFolder(ctx, "x", "")
	if e := mybox.AsError(err); e.HTTPStatus != 503 || !e.Retryable || e.ExitCode() != mybox.ExitServer {
		t.Fatalf("POST 503 should not retry: %v", err)
	}
	// 429는 POST도 재시도한다.
	s.FailNext("/v1/drive/folders", 429, 1)
	if _, _, err := c.CreateFolder(ctx, "y", ""); err != nil {
		t.Fatalf("POST 429 should retry: %v", err)
	}
	// 재시도 횟수를 넘으면 마지막 오류를 돌려준다.
	s.FailNext("/v1/drive/storage", 429, 5)
	_, _, err = c.Storage(ctx)
	if e := mybox.AsError(err); e.ExitCode() != mybox.ExitRateLimited || e.Hint == "" {
		t.Fatalf("429 exhausted: %v", err)
	}
}

func TestPathEscapeOfID(t *testing.T) {
	var gotRaw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRaw = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"resourceId":"a/b+c","parentId":"p","name":"n","type":"file","size":1,"isFavorite":false,"isHidden":false,"lastModifiedBy":"","createdAt":"2026-01-01T00:00:00+09:00","modifiedAt":"2026-01-01T00:00:00+09:00","accessedAt":"2026-01-01T00:00:00+09:00"}`))
	}))
	defer srv.Close()
	c, _ := mybox.New(mybox.Options{BaseURL: srv.URL, Token: "t"})
	if _, _, err := c.Stat(context.Background(), "a/b+c"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotRaw, "a%2Fb") {
		t.Fatalf("ID의 / 는 %%2F로 인코딩해야 합니다: %s", gotRaw)
	}
}

func TestUploadDownload(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	c := newClient(t, s, nil)
	ctx := context.Background()
	dir := t.TempDir()
	local := filepath.Join(dir, "hello.txt")
	content := []byte("hello mybox-cli 안녕\n")
	if err := os.WriteFile(local, content, 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := c.Upload(ctx, mybox.UploadRequest{LocalPath: local})
	if err != nil {
		t.Fatal(err)
	}
	if res.FileSize != int64(len(content)) || res.Name != "hello.txt" {
		t.Fatalf("upload result: %+v", res)
	}
	if got, _ := s.Content(res.ResourceID); string(got) != string(content) {
		t.Fatalf("stored content: %q", got)
	}
	// 같은 이름은 409, --overwrite면 같은 ID 유지
	if _, err := c.Upload(ctx, mybox.UploadRequest{LocalPath: local}); mybox.AsError(err).HTTPStatus != 409 {
		t.Fatalf("expected 409: %v", err)
	}
	res2, err := c.Upload(ctx, mybox.UploadRequest{LocalPath: local, Overwrite: true})
	if err != nil || res2.ResourceID != res.ResourceID {
		t.Fatalf("overwrite: %+v %v", res2, err)
	}

	dest := filepath.Join(dir, "out.txt")
	dres, err := c.Download(ctx, mybox.DownloadRequest{FileID: res.ResourceID, Dest: dest})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != string(content) || dres.Bytes != int64(len(content)) {
		t.Fatalf("download: %q %+v", got, dres)
	}
	// 로컬 파일이 있으면 --force 없이 실패
	if _, err := c.Download(ctx, mybox.DownloadRequest{FileID: res.ResourceID, Dest: dest}); mybox.AsError(err).Code != mybox.CodeLocalExists {
		t.Fatalf("expected local exists: %v", err)
	}
	// 중간 파일이 남지 않아야 함
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".part-") {
			t.Fatalf("temp file left: %s", e.Name())
		}
	}
}

func TestUploadTooLarge(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	s.MaxFile = 3
	c := newClient(t, s, nil)
	local := filepath.Join(t.TempDir(), "big.bin")
	_ = os.WriteFile(local, []byte("12345"), 0o644)
	_, err := c.Upload(context.Background(), mybox.UploadRequest{LocalPath: local})
	if mybox.AsError(err).Code != mybox.CodeFileTooLarge {
		t.Fatalf("expected too large: %v", err)
	}
}

func TestCopyRequiresParent(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	c := newClient(t, s, nil)
	f := s.AddFile("", "a.txt", []byte("a"))
	if _, _, err := c.Copy(context.Background(), f, "", "", false); mybox.AsError(err).Code != mybox.CodeUsage {
		t.Fatalf("copy without parent must fail locally: %v", err)
	}
}

func TestDryRunRecordsWrites(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	rec := &mybox.DryRunRecorder{}
	c := newClient(t, s, rec)
	ctx := context.Background()
	if _, _, err := c.Storage(ctx); err != nil { // GET은 보냄
		t.Fatal(err)
	}
	_, _, err := c.CreateFolder(ctx, "x", "")
	if !errors.Is(err, mybox.ErrDryRun) {
		t.Fatalf("expected ErrDryRun: %v", err)
	}
	reqs := rec.Requests()
	if len(reqs) != 1 || reqs[0].Method != "POST" || !strings.HasSuffix(reqs[0].URL, "/v1/drive/folders") {
		t.Fatalf("recorded: %+v", reqs)
	}
	var body map[string]any
	_ = json.Unmarshal(reqs[0].Body, &body)
	if body["folderName"] != "x" {
		t.Fatalf("body: %s", reqs[0].Body)
	}
	for _, call := range s.Calls {
		if strings.HasPrefix(call, "POST") {
			t.Fatalf("POST must not be sent in dry run: %v", s.Calls)
		}
	}
}

func TestCollectAll(t *testing.T) {
	s := fakeserver.New()
	defer s.Close()
	for i := 0; i < 5; i++ {
		s.AddFile("", string(rune('a'+i))+".txt", nil)
	}
	c := newClient(t, s, nil)
	fetch := func(ctx context.Context, cursor string) (json.RawMessage, error) {
		_, raw, err := c.List(ctx, "", mybox.ListOptions{Count: 2, Cursor: cursor})
		return raw, err
	}
	raw, err := mybox.CollectAll(context.Background(), "", 0, fetch, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		FileCount        int               `json:"fileCount"`
		Resources        []json.RawMessage `json:"resources"`
		ResponseMetaData map[string]string `json:"responseMetaData"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.Resources) != 5 || out.FileCount != 5 || out.ResponseMetaData["nextCursor"] != "" {
		t.Fatalf("collect: %s", raw)
	}
	raw, _ = mybox.CollectAll(context.Background(), "", 2, fetch, nil)
	_ = json.Unmarshal(raw, &out)
	if len(out.Resources) != 4 || out.ResponseMetaData["nextCursor"] == "" {
		t.Fatalf("maxPages: %s", raw)
	}
}

func TestCollectAllRepeatedCursor(t *testing.T) {
	calls := 0
	fetch := func(ctx context.Context, cursor string) (json.RawMessage, error) {
		calls++
		return json.RawMessage(`{"resources":[],"responseMetaData":{"nextCursor":"same"}}`), nil
	}
	_, err := mybox.CollectAll(context.Background(), "", 0, fetch, nil)
	if e := mybox.AsError(err); e.Code != mybox.CodeBadResponse {
		t.Fatalf("반복 cursor는 오류여야 합니다: %v", err)
	}
	if calls != 2 {
		t.Fatalf("두 번째 페이지에서 멈춰야 합니다: %d회", calls)
	}
}
