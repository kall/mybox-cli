package mybox

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBackoffRetryAfter(t *testing.T) {
	d := &retryDoer{policy: DefaultRetryPolicy}

	// 초 단위 정수
	resp := &http.Response{Header: http.Header{"Retry-After": []string{"3"}}}
	if got := d.backoff(1, resp); got != 3*time.Second {
		t.Fatalf("Retry-After 초: %s", got)
	}

	// HTTP 날짜
	at := time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat)
	resp = &http.Response{Header: http.Header{"Retry-After": []string{at}}}
	if got := d.backoff(1, resp); got <= 0 || got > 3*time.Second {
		t.Fatalf("Retry-After 날짜: %s", got)
	}

	// 헤더가 없으면 지수 백오프(1s + 0~25% 지터)
	if got := d.backoff(1, nil); got < time.Second || got > 1250*time.Millisecond {
		t.Fatalf("지수 백오프: %s", got)
	}
}

type countingDoer struct {
	calls  int
	status int
}

func (d *countingDoer) Do(req *http.Request) (*http.Response, error) {
	d.calls++
	return &http.Response{
		StatusCode: d.status,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader("")),
	}, nil
}

func TestRetrySkipsNonReplayableBody(t *testing.T) {
	next := &countingDoer{status: http.StatusServiceUnavailable}
	d := &retryDoer{
		next:   next,
		policy: RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond},
		sleep:  func(context.Context, time.Duration) error { return nil },
	}
	// io.NopCloser는 GetBody를 만들 수 없으므로 재시도하면 빈 본문이 전송된다.
	req, err := http.NewRequest(http.MethodPut, "http://example.test/x", io.NopCloser(strings.NewReader("body")))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := d.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if next.calls != 1 {
		t.Fatalf("재시도하면 안 됩니다: %d회 호출", next.calls)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status: %d", resp.StatusCode)
	}
}
