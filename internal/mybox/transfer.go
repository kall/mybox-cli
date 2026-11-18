package mybox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Progress는 전송 진행률 콜백이다. total을 모르면 -1이다.
type Progress func(done, total int64)

// UploadRequest는 업로드 요청이다.
type UploadRequest struct {
	LocalPath string
	ParentID  string // 비어 있으면 루트
	Name      string // 비어 있으면 로컬 파일 이름
	Overwrite bool
	Progress  Progress
}

// UploadResult는 업로드 결과다. 스토리지 응답에 parentId를 더한 것이다.
type UploadResult struct {
	ResourceID string `json:"resourceId"`
	Name       string `json:"name"`
	FileSize   int64  `json:"fileSize"`
	ParentID   string `json:"parentId,omitempty"`
}

// Upload는 파일을 올린다.
//  1. 실제 파일 크기로 업로드 URL을 발급한다. 크기를 작게 보내면 서버가 내용을 잘라 저장하므로(실측)
//     반드시 os.Stat 결과를 쓴다.
//  2. 업로드 URL에 multipart/form-data(필드 이름 Filedata)로 스트리밍 전송한다. 토큰은 보내지 않는다.
//  3. 응답 fileSize가 로컬 크기와 다르면 오류로 처리한다.
func (c *Client) Upload(ctx context.Context, r UploadRequest) (*UploadResult, error) {
	f, err := os.Open(r.LocalPath)
	if err != nil {
		return nil, NewError(CodeLocalFile, ExitUsage, "로컬 파일을 열 수 없습니다: "+err.Error(), "")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, NewError(CodeLocalFile, ExitUsage, err.Error(), "")
	}
	if !st.Mode().IsRegular() {
		return nil, NewError(CodeLocalFile, ExitUsage, "일반 파일이 아닙니다: "+r.LocalPath, "폴더 업로드는 아직 지원하지 않습니다.")
	}
	name := r.Name
	if name == "" {
		name = filepath.Base(r.LocalPath)
	}
	size := st.Size()

	if c.opts.DryRun == nil {
		if s, err := c.cachedStorage(ctx); err == nil && s.MaxFileBytes > 0 && size > s.MaxFileBytes {
			return nil, NewError(CodeFileTooLarge, ExitUsage,
				fmt.Sprintf("파일이 업로드 최대 크기보다 큽니다: %d > %d bytes", size, s.MaxFileBytes),
				"업로드 최대 크기는 요금제마다 다릅니다. 'mybox-cli storage get'의 maxFileBytes를 확인하세요.")
		}
	}

	u, _, err := c.CreateUploadURL(ctx, UploadURLRequest{
		FileName: name, FileSize: size, ParentID: r.ParentID, Overwrite: r.Overwrite,
	})
	if err != nil {
		return nil, err
	}
	if u.UploadURL == "" {
		return nil, &Error{Code: CodeBadResponse, Message: "업로드 URL이 비어 있습니다", exit: ExitUnknown}
	}

	// multipart 본문 길이를 미리 계산해서 Content-Length를 보낸다(청크 전송을 피함).
	var head bytes.Buffer
	mw := multipart.NewWriter(&head)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="Filedata"; filename="%s"`, escapeQuotes(name)))
	h.Set("Content-Type", "application/octet-stream")
	if _, err := mw.CreatePart(h); err != nil {
		return nil, err
	}
	headLen := head.Len()
	if err := mw.Close(); err != nil {
		return nil, err
	}
	tail := append([]byte(nil), head.Bytes()[headLen:]...)
	head.Truncate(headLen)
	tail = append([]byte("\r\n"), bytes.TrimPrefix(tail, []byte("\r\n"))...)

	body := io.LimitReader(f, size)
	if r.Progress != nil {
		body = &progressReader{r: body, total: size, fn: r.Progress}
	}
	full := io.MultiReader(bytes.NewReader(head.Bytes()), body, bytes.NewReader(tail))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.UploadURL, full)
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(head.Len()) + size + int64(len(tail))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", c.opts.UserAgent)

	resp, err := c.transfer.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, NewError(CodeUploadFailed, ExitServer, "업로드 전송 실패: "+err.Error(), "다시 실행하면 처음부터 올립니다.")
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		e := NewError(CodeUploadFailed, ExitServer, fmt.Sprintf("스토리지 서버 오류 %d", resp.StatusCode), "다시 실행하면 업로드 URL을 새로 발급해서 처음부터 올립니다.")
		e.HTTPStatus = resp.StatusCode
		e.Details = truncate(string(rb), 300)
		if resp.StatusCode < 500 {
			e.exit = ExitUnknown
		}
		return nil, e
	}
	var res UploadResult
	if err := json.Unmarshal(rb, &res); err != nil || res.ResourceID == "" {
		return nil, &Error{Code: CodeBadResponse, Message: "스토리지 응답을 해석할 수 없습니다", Details: truncate(string(rb), 300), exit: ExitUnknown}
	}
	res.ParentID = r.ParentID
	c.invalidate(r.ParentID)

	if res.FileSize != size {
		e := NewError(CodeSizeMismatch, ExitUnknown,
			fmt.Sprintf("업로드한 크기가 다릅니다: 로컬 %d bytes, 서버 %d bytes", size, res.FileSize),
			"서버에 저장된 파일이 불완전할 수 있습니다. --overwrite로 다시 올리세요.")
		e.Details = res
		return nil, e
	}
	if st2, err := os.Stat(r.LocalPath); err == nil && (st2.Size() != size || !st2.ModTime().Equal(st.ModTime())) {
		e := NewError(CodeFileChanged, ExitUnknown, "전송 중 로컬 파일이 바뀌었습니다", "파일 변경이 끝난 뒤 --overwrite로 다시 올리세요.")
		e.Details = res
		return nil, e
	}
	return &res, nil
}

func escapeQuotes(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "").Replace(s)
}

// DownloadRequest는 다운로드 요청이다.
type DownloadRequest struct {
	FileID   string
	Dest     string    // 로컬 경로. Writer가 있으면 무시
	Writer   io.Writer // stdout 등
	Force    bool      // Dest가 있으면 덮어씀
	Progress Progress
}

// DownloadResult는 다운로드 결과다.
type DownloadResult struct {
	ResourceID string `json:"resourceId"`
	Path       string `json:"path,omitempty"`
	Bytes      int64  `json:"bytes"`
}

// Download는 파일을 내려받는다. 다운로드 URL은 1회용이므로 실패하면 새로 발급해야 한다.
// 로컬 파일은 임시 파일에 받은 뒤 이름을 바꾼다(중간 실패 시 깨진 파일을 남기지 않음).
func (c *Client) Download(ctx context.Context, r DownloadRequest) (*DownloadResult, error) {
	if r.Writer == nil && r.Dest == "" {
		return nil, UsageError("저장할 경로가 필요합니다")
	}
	if r.Writer == nil && !r.Force {
		if _, err := os.Stat(r.Dest); err == nil {
			return nil, NewError(CodeLocalExists, ExitConflict, "로컬 파일이 이미 있습니다: "+r.Dest, "덮어쓰려면 --force를 사용하세요.")
		}
	}
	u, _, err := c.CreateDownloadURL(ctx, r.FileID)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.DownloadURL, nil)
	if err != nil {
		return nil, &Error{Code: CodeBadResponse, Message: "다운로드 URL이 올바르지 않습니다", exit: ExitUnknown}
	}
	req.Header.Set("User-Agent", c.opts.UserAgent)
	resp, err := c.transfer.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, NewError(CodeDownloadFailed, ExitServer, "다운로드 실패: "+err.Error(), "다시 실행하세요.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		e := NewError(CodeDownloadFailed, ExitServer, fmt.Sprintf("스토리지 서버 오류 %d", resp.StatusCode), "다시 실행하세요.")
		e.HTTPStatus, e.Details = resp.StatusCode, truncate(string(b), 300)
		return nil, e
	}
	var src io.Reader = resp.Body
	if r.Progress != nil {
		src = &progressReader{r: src, total: resp.ContentLength, fn: r.Progress}
	}

	res := &DownloadResult{ResourceID: r.FileID}
	if r.Writer != nil {
		n, err := io.Copy(r.Writer, src)
		res.Bytes = n
		if err != nil {
			return nil, NewError(CodeDownloadFailed, ExitServer, "다운로드 중단: "+err.Error(), "")
		}
		return res, checkLength(resp.ContentLength, n)
	}

	dir := filepath.Dir(r.Dest)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(r.Dest)+".part-*")
	if err != nil {
		return nil, NewError(CodeLocalFile, ExitUsage, "임시 파일을 만들 수 없습니다: "+err.Error(), "")
	}
	n, err := io.Copy(tmp, src)
	cerr := tmp.Close()
	if err == nil {
		err = cerr
	}
	if err == nil {
		err = checkLength(resp.ContentLength, n)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		var me *Error
		if errors.As(err, &me) {
			return nil, me
		}
		return nil, NewError(CodeDownloadFailed, ExitServer, "다운로드 중단: "+err.Error(), "")
	}
	if err := os.Rename(tmp.Name(), r.Dest); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, NewError(CodeLocalFile, ExitUsage, "파일 이름을 바꿀 수 없습니다: "+err.Error(), "")
	}
	_ = os.Chmod(r.Dest, 0o644)
	abs, _ := filepath.Abs(r.Dest)
	res.Path, res.Bytes = abs, n
	return res, nil
}

func checkLength(want, got int64) error {
	if want >= 0 && want != got {
		return NewError(CodeDownloadFailed, ExitServer, fmt.Sprintf("받은 크기가 다릅니다: %d / %d bytes", got, want), "다시 실행하세요.")
	}
	return nil
}

type progressReader struct {
	r     io.Reader
	done  int64
	total int64
	fn    Progress
	last  time.Time
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	if now := time.Now(); err != nil || now.Sub(p.last) > 200*time.Millisecond {
		p.last = now
		p.fn(p.done, p.total)
	}
	return n, err
}
