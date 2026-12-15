// Package mybox는 생성 클라이언트(apiclient)를 감싸서 인증, 재시도, 오류 변환,
// 페이지 순회, 경로 변환, 업로드·다운로드를 제공한다.
package mybox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/kall/mybox-cli/internal/apiclient"
)

// DefaultBaseURL은 MYBOX Open API 주소다.
const DefaultBaseURL = "https://open-api.mybox.naver.com"

// Options는 Client 설정이다.
type Options struct {
	BaseURL   string
	Token     string
	Timeout   time.Duration // API 요청 1건의 제한 시간. 업로드·다운로드 전송에는 적용하지 않음
	Retry     RetryPolicy
	UserAgent string
	DryRun    *DryRunRecorder // nil이 아니면 쓰기 요청을 보내지 않고 기록
	Logf      func(format string, args ...any)
	// Transport는 테스트에서 바꿀 수 있다. nil이면 http.DefaultTransport.
	Transport http.RoundTripper
}

// Client는 MYBOX Open API 클라이언트다.
type Client struct {
	api      *apiclient.Client
	transfer *http.Client // 업로드·다운로드 URL용. Authorization 헤더를 보내지 않음
	opts     Options
	search   *rate.Limiter

	mu       sync.Mutex
	rootID   string
	storage  *apiclient.Storage
	children map[string][]apiclient.ResourceItem // 폴더 ID → 하위 항목 (한 번 실행하는 동안만 캐시)
}

// New는 Client를 만든다.
func New(o Options) (*Client, error) {
	if o.BaseURL == "" {
		o.BaseURL = DefaultBaseURL
	}
	if o.Timeout == 0 {
		o.Timeout = 60 * time.Second
	}
	if o.Retry.MaxAttempts == 0 {
		o.Retry = DefaultRetryPolicy
	}
	if o.UserAgent == "" {
		o.UserAgent = "mybox-cli"
	}
	tr := o.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	var doer Doer = &http.Client{Timeout: o.Timeout, Transport: tr}
	doer = &retryDoer{next: doer, policy: o.Retry, logf: o.Logf, sleep: sleepCtx}
	if o.DryRun != nil {
		doer = &dryRunDoer{next: doer, rec: o.DryRun}
	}
	token, ua := o.Token, o.UserAgent
	api, err := apiclient.NewClient(strings.TrimRight(o.BaseURL, "/"),
		apiclient.WithHTTPClient(doer),
		apiclient.WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			req.Header.Set("User-Agent", ua)
			req.Header.Set("Accept", "application/json")
			return nil
		}))
	if err != nil {
		return nil, err
	}
	return &Client{
		api:      api,
		transfer: &http.Client{Transport: tr},
		opts:     o,
		// 검색 API 한도(분당 30회)를 넘지 않도록 2초에 1회, 처음 5회는 바로 허용.
		search:   rate.NewLimiter(rate.Every(2*time.Second), 5),
		children: map[string][]apiclient.ResourceItem{},
	}, nil
}

// call은 생성 클라이언트 호출 결과를 읽고 오류를 변환한다.
// 본문이 없는 성공 응답(204 등)이면 nil을 돌려준다.
func (c *Client) call(resp *http.Response, err error) (json.RawMessage, error) {
	if err != nil {
		if errors.Is(err, ErrDryRun) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, &Error{Code: CodeNetwork, Message: err.Error(), Retryable: true, exit: ExitServer,
			Hint: "네트워크 연결을 확인하세요."}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &Error{Code: CodeNetwork, Message: err.Error(), Retryable: true, exit: ExitServer}
	}
	if resp.StatusCode >= 400 {
		return nil, apiErrorFromResponse(resp.StatusCode, resp.Header, body)
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil, nil
	}
	if !json.Valid(body) {
		return nil, &Error{Code: CodeBadResponse, Message: "API 응답이 JSON이 아닙니다", Details: truncate(string(body), 300), exit: ExitUnknown}
	}
	return body, nil
}

func decode[T any](raw json.RawMessage, err error) (*T, json.RawMessage, error) {
	if err != nil {
		return nil, nil, err
	}
	var v T
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, raw, &Error{Code: CodeBadResponse, Message: "API 응답을 해석할 수 없습니다: " + err.Error(), exit: ExitUnknown}
		}
	}
	return &v, raw, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func ptr[T any](v T) *T { return &v }

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optInt(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func optBool(b bool) *bool {
	if !b {
		return nil
	}
	return &b
}

func (c *Client) invalidate(folderIDs ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range folderIDs {
		delete(c.children, id)
	}
}

// ---- 드라이브 ----

// Storage는 내 파일 속성을 조회한다. [API 1]
func (c *Client) Storage(ctx context.Context) (*apiclient.Storage, json.RawMessage, error) {
	s, raw, err := decode[apiclient.Storage](c.call(c.api.GetStorage(ctx)))
	if err == nil {
		c.mu.Lock()
		c.storage = s
		c.mu.Unlock()
	}
	return s, raw, err
}

func (c *Client) cachedStorage(ctx context.Context) (*apiclient.Storage, error) {
	c.mu.Lock()
	s := c.storage
	c.mu.Unlock()
	if s != nil {
		return s, nil
	}
	s, _, err := c.Storage(ctx)
	return s, err
}

// TrashDaysValues는 휴지통 자동 삭제 주기로 쓸 수 있는 값이다.
var TrashDaysValues = []int{0, 5, 15, 30, 50}

// SetTrashAutoDeleteDays는 휴지통 자동 삭제 주기를 설정한다. [API 2]
func (c *Client) SetTrashAutoDeleteDays(ctx context.Context, days int) (json.RawMessage, error) {
	ok := false
	for _, v := range TrashDaysValues {
		ok = ok || v == days
	}
	if !ok {
		return nil, UsageError("휴지통 자동 삭제 주기는 0, 5, 15, 30, 50 중 하나여야 합니다: %d", days)
	}
	return c.call(c.api.UpdateTrashAutoDeleteDays(ctx, apiclient.UpdateTrashAutoDeleteDaysJSONRequestBody{
		TrashAutoDeleteDays: apiclient.UpdateTrashAutoDeleteDaysJSONBodyTrashAutoDeleteDays(days),
	}))
}

// ---- 목록, 속성 ----

// ListOptions는 목록 조회 옵션이다.
type ListOptions struct {
	Sort   string
	Count  int
	Cursor string
}

// List는 폴더 내 목록을 조회한다. folderID가 비어 있으면 루트를 조회한다. [API 3, 4]
func (c *Client) List(ctx context.Context, folderID string, o ListOptions) (*apiclient.ResourceList, json.RawMessage, error) {
	if folderID == "" {
		return decode[apiclient.ResourceList](c.call(c.api.ListRootResources(ctx, &apiclient.ListRootResourcesParams{
			Sort: optStr(o.Sort), Count: optInt(o.Count), Cursor: optStr(o.Cursor),
		})))
	}
	return decode[apiclient.ResourceList](c.call(c.api.ListFolderResources(ctx, folderID, &apiclient.ListFolderResourcesParams{
		Sort: optStr(o.Sort), Count: optInt(o.Count), Cursor: optStr(o.Cursor),
	})))
}

// Stat은 개별 파일/폴더 속성을 조회한다. [API 5]
func (c *Client) Stat(ctx context.Context, id string) (*apiclient.ResourceDetail, json.RawMessage, error) {
	return decode[apiclient.ResourceDetail](c.call(c.api.GetResource(ctx, id)))
}

// ---- 쓰기 ----

// CreateFolder는 폴더를 만든다. parentID가 비어 있으면 루트에 만든다. [API 6]
func (c *Client) CreateFolder(ctx context.Context, name, parentID string) (*apiclient.NamedResource, json.RawMessage, error) {
	r, raw, err := decode[apiclient.NamedResource](c.call(c.api.CreateFolder(ctx, apiclient.CreateFolderJSONRequestBody{
		FolderName: name, ParentId: optStr(parentID),
	})))
	if err == nil {
		c.invalidate(parentID)
	}
	return r, raw, err
}

// UploadURLRequest는 업로드 URL 발급 요청이다.
type UploadURLRequest struct {
	FileName     string
	FileSize     int64
	ParentID     string
	Overwrite    bool
	Resume       bool
	ModifiedTime string
}

// UploadURLResponse는 업로드 URL 발급 응답이다.
type UploadURLResponse struct {
	UploadURL string `json:"uploadUrl"`
	Offset    int64  `json:"offset"`
}

// CreateUploadURL은 업로드 URL을 발급한다. [API 7]
func (c *Client) CreateUploadURL(ctx context.Context, r UploadURLRequest) (*UploadURLResponse, json.RawMessage, error) {
	if r.FileName == "" {
		return nil, nil, UsageError("파일 이름이 필요합니다")
	}
	if r.FileSize < 0 {
		return nil, nil, UsageError("파일 크기는 0 이상이어야 합니다")
	}
	return decode[UploadURLResponse](c.call(c.api.CreateUploadUrl(ctx, apiclient.CreateUploadUrlJSONRequestBody{
		FileName: r.FileName, FileSize: r.FileSize, ParentId: optStr(r.ParentID),
		IsOverwrite: optBool(r.Overwrite), Resume: optBool(r.Resume), ModifiedTime: optStr(r.ModifiedTime),
	})))
}

// DownloadURLResponse는 다운로드 URL 발급 응답이다.
type DownloadURLResponse struct {
	DownloadURL string `json:"downloadUrl"`
	ExpiresIn   int    `json:"expiresIn"`
}

// CreateDownloadURL은 다운로드 URL을 발급한다. [API 8]
func (c *Client) CreateDownloadURL(ctx context.Context, fileID string) (*DownloadURLResponse, json.RawMessage, error) {
	return decode[DownloadURLResponse](c.call(c.api.CreateDownloadUrl(ctx, fileID)))
}

// Copy는 파일/폴더를 복사한다. parentID는 반드시 넣는다.
// 바디가 비면 서버가 루트에 복사하므로(실측) 여기서 막는다. [API 9]
func (c *Client) Copy(ctx context.Context, id, parentID, name string, overwrite bool) (*apiclient.NamedResource, json.RawMessage, error) {
	if parentID == "" {
		return nil, nil, UsageError("복사할 대상 폴더가 필요합니다")
	}
	r, raw, err := decode[apiclient.NamedResource](c.call(c.api.CopyResource(ctx, id, apiclient.CopyResourceJSONRequestBody{
		ParentId: &parentID, Name: optStr(name), IsOverwrite: ptr(overwrite),
	})))
	if err == nil {
		c.invalidate(parentID)
	}
	return r, raw, err
}

// Delete는 파일/폴더를 휴지통으로 옮긴다. [API 10]
func (c *Client) Delete(ctx context.Context, id string) error {
	_, err := c.call(c.api.DeleteResource(ctx, id))
	if err == nil {
		c.clearCache()
	}
	return err
}

// Move는 파일/폴더를 옮긴다. [API 11]
func (c *Client) Move(ctx context.Context, id, parentID string, overwrite bool) error {
	if parentID == "" {
		return UsageError("이동할 대상 폴더가 필요합니다")
	}
	_, err := c.call(c.api.MoveResource(ctx, id, apiclient.MoveResourceJSONRequestBody{
		ParentId: parentID, IsOverwrite: ptr(overwrite),
	}))
	if err == nil {
		c.clearCache()
	}
	return err
}

// Rename은 이름을 바꾼다. [API 12]
func (c *Client) Rename(ctx context.Context, id, name string) (json.RawMessage, error) {
	if name == "" {
		return nil, UsageError("새 이름이 필요합니다")
	}
	raw, err := c.call(c.api.RenameResource(ctx, id, apiclient.RenameResourceJSONRequestBody{Name: name}))
	if err == nil {
		c.clearCache()
	}
	return raw, err
}

// SetFavorite는 즐겨찾기를 표시하거나 해제한다. [API 13, 14]
func (c *Client) SetFavorite(ctx context.Context, id string, on bool) (json.RawMessage, error) {
	if on {
		return c.call(c.api.FavoriteResource(ctx, id))
	}
	return c.call(c.api.UnfavoriteResource(ctx, id))
}

// ---- 검색 ----

// SearchOptions는 검색 옵션이다.
type SearchOptions struct {
	Query      string
	Category   string // 파일 검색만
	Path       string // 폴더 검색만
	StartDate  *time.Time
	EndDate    *time.Time
	DateField  string
	ParentPath string
	Count      int
	Cursor     string
}

// SearchCategories는 파일 검색 category 값이다.
var SearchCategories = []string{"image", "video", "audio", "document", "archive", "executable", "etc"}

// SearchFiles는 파일을 검색한다. [API 15]
func (c *Client) SearchFiles(ctx context.Context, o SearchOptions) (json.RawMessage, error) {
	if o.Query == "" && o.Category == "" && o.StartDate == nil && o.EndDate == nil {
		return nil, UsageError("검색어, --category, --from/--to 중 하나 이상이 필요합니다")
	}
	if err := validSearchCount(o.Count); err != nil {
		return nil, err
	}
	if err := c.search.Wait(ctx); err != nil {
		return nil, err
	}
	p := &apiclient.SearchFilesParams{
		Q: optStr(o.Query), StartDate: o.StartDate, EndDate: o.EndDate,
		ParentPath: optStr(o.ParentPath), Count: optInt(o.Count), Cursor: optStr(o.Cursor),
	}
	if o.Category != "" {
		p.Category = ptr(apiclient.SearchFilesParamsCategory(o.Category))
	}
	if o.DateField != "" {
		p.DateField = ptr(apiclient.SearchFilesParamsDateField(o.DateField))
	}
	return c.call(c.api.SearchFiles(ctx, p))
}

// SearchFolders는 폴더를 검색한다. [API 16]
func (c *Client) SearchFolders(ctx context.Context, o SearchOptions) (json.RawMessage, error) {
	if o.Query == "" && o.Path == "" && o.StartDate == nil && o.EndDate == nil {
		return nil, UsageError("검색어, --path, --from/--to 중 하나 이상이 필요합니다")
	}
	if err := validSearchCount(o.Count); err != nil {
		return nil, err
	}
	if err := c.search.Wait(ctx); err != nil {
		return nil, err
	}
	p := &apiclient.SearchFoldersParams{
		Q: optStr(o.Query), Path: optStr(o.Path), StartDate: o.StartDate, EndDate: o.EndDate,
		ParentPath: optStr(o.ParentPath), Count: optInt(o.Count), Cursor: optStr(o.Cursor),
	}
	if o.DateField != "" {
		p.DateField = ptr(apiclient.SearchFoldersParamsDateField(o.DateField))
	}
	return c.call(c.api.SearchFolders(ctx, p))
}

func validSearchCount(n int) error {
	if n != 0 && (n < 20 || n > 200) {
		return UsageError("검색 --count는 20~200이어야 합니다: %d", n)
	}
	return nil
}

// ---- 휴지통 ----

// ListTrash는 휴지통 목록을 조회한다. [API 17]
func (c *Client) ListTrash(ctx context.Context, o ListOptions) (json.RawMessage, error) {
	return c.call(c.api.ListTrash(ctx, &apiclient.ListTrashParams{
		Sort: optStr(o.Sort), Count: optInt(o.Count), Cursor: optStr(o.Cursor),
	}))
}

// RestoreTrash는 휴지통 항목을 원래 위치로 복원한다. [API 18]
func (c *Client) RestoreTrash(ctx context.Context, id string, overwrite bool) error {
	_, err := c.call(c.api.RestoreTrashResource(ctx, id, apiclient.RestoreTrashResourceJSONRequestBody{IsOverwrite: ptr(overwrite)}))
	if err == nil {
		c.clearCache()
	}
	return err
}

// DeleteTrash는 휴지통 항목을 영구 삭제한다. [API 19]
func (c *Client) DeleteTrash(ctx context.Context, id string) error {
	_, err := c.call(c.api.DeleteTrashResource(ctx, id))
	return err
}

// EmptyTrash는 휴지통을 비운다(영구 삭제). [API 20]
func (c *Client) EmptyTrash(ctx context.Context) error {
	_, err := c.call(c.api.EmptyTrash(ctx))
	return err
}

// ---- 원시 호출 ----

// Raw는 임의의 API를 호출한다. 인증, 재시도, 오류 변환은 같게 적용한다.
func (c *Client) Raw(ctx context.Context, method, path string, body []byte) (json.RawMessage, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, UsageError("경로는 /로 시작해야 합니다 (예: /v1/drive/storage): %s", path)
	}
	method = strings.ToUpper(method)
	var rd io.Reader
	if len(body) > 0 {
		if !json.Valid(body) {
			return nil, UsageError("--data는 올바른 JSON이어야 합니다")
		}
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.opts.BaseURL, "/")+path, rd)
	if err != nil {
		return nil, UsageError("요청을 만들 수 없습니다: %v", err)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// 생성 클라이언트와 같게 등록된 편집기를 모두 적용한다(인증, User-Agent, Accept).
	for _, ed := range c.api.RequestEditors {
		if err := ed(ctx, req); err != nil {
			return nil, err
		}
	}
	return c.call(c.api.Client.Do(req))
}

func (c *Client) clearCache() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.children = map[string][]apiclient.ResourceItem{}
}

// String은 디버깅용이다. 토큰을 출력하지 않는다.
func (c *Client) String() string { return fmt.Sprintf("mybox.Client{base=%s}", c.opts.BaseURL) }
