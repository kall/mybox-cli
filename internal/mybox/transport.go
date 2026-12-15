package mybox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Doer는 생성 클라이언트(apiclient)가 쓰는 HTTP 인터페이스와 같다.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// RetryPolicy는 재시도 규칙이다.
type RetryPolicy struct {
	MaxAttempts int           // 첫 시도 포함. 1이면 재시도하지 않음
	BaseDelay   time.Duration // 첫 대기 시간. 시도마다 2배
	MaxDelay    time.Duration
}

// DefaultRetryPolicy는 기본 재시도 규칙이다.
var DefaultRetryPolicy = RetryPolicy{MaxAttempts: 4, BaseDelay: time.Second, MaxDelay: 30 * time.Second}

type retryDoer struct {
	next   Doer
	policy RetryPolicy
	logf   func(format string, args ...any)
	sleep  func(ctx context.Context, d time.Duration) error
}

// idempotent는 같은 요청을 다시 보내도 결과가 같은지 판단한다.
// POST 중에서는 즐겨찾기 표시/해제만 멱등이다.
func idempotent(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete, http.MethodPatch:
		return true
	case http.MethodPost:
		p := req.URL.Path
		return strings.HasSuffix(p, "/favorite") || strings.HasSuffix(p, "/unfavorite")
	}
	return false
}

func (d *retryDoer) Do(req *http.Request) (*http.Response, error) {
	max := d.policy.MaxAttempts
	if max < 1 {
		max = 1
	}
	for attempt := 1; ; attempt++ {
		// Body를 다시 만들 수 없으면 재시도해도 빈 본문이 전송된다. 이때는 재시도하지 않는다.
		replayable := req.Body == nil || req.GetBody != nil
		if attempt > 1 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req.Body = body
		}
		resp, err := d.next.Do(req)

		retry := false
		switch {
		case err != nil:
			// 네트워크 오류는 서버가 처리했는지 알 수 없으므로 멱등 요청만 재시도한다.
			retry = replayable && idempotent(req) && req.Context().Err() == nil
		case resp.StatusCode == http.StatusTooManyRequests:
			// 429는 서버가 처리하지 않았으므로 모든 요청을 재시도한다.
			retry = replayable
		case retryableStatus(resp.StatusCode):
			retry = replayable && idempotent(req)
		}
		if !retry || attempt >= max {
			return resp, err
		}

		wait := d.backoff(attempt, resp)
		if resp != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
		}
		if d.logf != nil {
			reason := "네트워크 오류"
			if resp != nil {
				reason = strconv.Itoa(resp.StatusCode)
			}
			d.logf("재시도 %d/%d (%s): %s 후 %s %s", attempt, max-1, reason, wait.Round(100*time.Millisecond), req.Method, req.URL.Path)
		}
		if err := d.sleep(req.Context(), wait); err != nil {
			return nil, err
		}
	}
}

func (d *retryDoer) backoff(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		if s := resp.Header.Get("Retry-After"); s != "" {
			// Retry-After는 초 단위 정수 또는 HTTP 날짜다.
			if sec, err := strconv.Atoi(s); err == nil && sec >= 0 {
				return time.Duration(sec) * time.Second
			}
			if at, err := http.ParseTime(s); err == nil {
				if wait := time.Until(at); wait > 0 {
					return wait
				}
			}
		}
	}
	base := d.policy.BaseDelay
	if base <= 0 {
		base = time.Second
	}
	wait := base << (attempt - 1)
	if d.policy.MaxDelay > 0 && wait > d.policy.MaxDelay {
		wait = d.policy.MaxDelay
	}
	// 0~25% 지터
	return wait + time.Duration(rand.Int64N(int64(wait)/4+1))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ErrDryRun은 --dry-run에서 쓰기 요청을 보내지 않고 멈췄다는 뜻이다.
var ErrDryRun = errors.New("dry run: request not sent")

// PlannedRequest는 --dry-run에서 기록한 요청이다. 토큰은 넣지 않는다.
type PlannedRequest struct {
	Method string          `json:"method"`
	URL    string          `json:"url"`
	Body   json.RawMessage `json:"body,omitempty"`
}

// DryRunRecorder는 보내지 않은 쓰기 요청과 로컬 작업 계획을 모은다.
type DryRunRecorder struct {
	mu       sync.Mutex
	requests []PlannedRequest
	actions  []string
}

// Requests는 기록한 요청 목록을 돌려준다.
func (r *DryRunRecorder) Requests() []PlannedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]PlannedRequest(nil), r.requests...)
}

// Actions는 API 요청 없이 실행하려던 로컬 쓰기 작업(keyring, 파일) 목록을 돌려준다.
func (r *DryRunRecorder) Actions() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.actions...)
}

// Add는 요청을 기록한다.
func (r *DryRunRecorder) Add(p PlannedRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, p)
}

// AddAction은 로컬 쓰기 작업 계획을 기록한다.
func (r *DryRunRecorder) AddAction(action string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actions = append(r.actions, action)
}

// dryRunDoer는 GET은 그대로 보내고(경로 변환 등 조회에 필요) 나머지는 기록만 한다.
type dryRunDoer struct {
	next Doer
	rec  *DryRunRecorder
}

func (d *dryRunDoer) Do(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		return d.next.Do(req)
	}
	p := PlannedRequest{Method: req.Method, URL: req.URL.String()}
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if len(bytes.TrimSpace(b)) > 0 {
			if json.Valid(b) {
				p.Body = b
			} else {
				p.Body, _ = json.Marshal(string(b))
			}
		}
	}
	d.rec.Add(p)
	return nil, ErrDryRun
}
