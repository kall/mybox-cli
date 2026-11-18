package mybox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// 종료 코드. docs/design/cli-design.md 4.3절과 같게 유지한다.
const (
	ExitOK              = 0
	ExitUnknown         = 1
	ExitUsage           = 2
	ExitAuth            = 3
	ExitForbidden       = 4
	ExitNotFound        = 5
	ExitConflict        = 6
	ExitRateLimited     = 7
	ExitServer          = 8
	ExitStorageFull     = 9
	ExitConfirmRequired = 10
)

// CLI 자체 오류 코드.
const (
	CodeUsage           = "CLI_USAGE"
	CodeInvalidTarget   = "CLI_INVALID_TARGET"
	CodeAmbiguousPath   = "CLI_AMBIGUOUS_PATH"
	CodeNotFoundPath    = "CLI_NOT_FOUND_PATH"
	CodeNotAFolder      = "CLI_NOT_A_FOLDER"
	CodeNotAFile        = "CLI_NOT_A_FILE"
	CodeRootUnknown     = "CLI_ROOT_UNKNOWN"
	CodeNoToken         = "CLI_NO_TOKEN"
	CodeKeyring         = "CLI_KEYRING"
	CodeConfirmRequired = "CLI_CONFIRM_REQUIRED"
	CodeFileTooLarge    = "CLI_FILE_TOO_LARGE"
	CodeLocalFile       = "CLI_LOCAL_FILE"
	CodeLocalExists     = "CLI_LOCAL_EXISTS"
	CodeUploadFailed    = "CLI_UPLOAD_FAILED"
	CodeSizeMismatch    = "CLI_SIZE_MISMATCH"
	CodeFileChanged     = "CLI_FILE_CHANGED"
	CodeDownloadFailed  = "CLI_DOWNLOAD_FAILED"
	CodeNetwork         = "CLI_NETWORK"
	CodeBadResponse     = "CLI_BAD_RESPONSE"
	CodeInternal        = "CLI_INTERNAL"
)

// Error는 API 오류와 CLI 오류를 모두 표현한다. 그대로 JSON으로 출력한다.
type Error struct {
	Code       string `json:"code"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Message    string `json:"message"`
	Hint       string `json:"hint,omitempty"`
	RequestID  string `json:"requestId,omitempty"`
	Retryable  bool   `json:"retryable"`
	Details    any    `json:"details,omitempty"`

	exit int
}

func (e *Error) Error() string {
	s := e.Code + ": " + e.Message
	if e.Hint != "" {
		s += " (" + e.Hint + ")"
	}
	return s
}

// ExitCode는 오류에 맞는 프로세스 종료 코드를 돌려준다.
func (e *Error) ExitCode() int {
	if e.exit != 0 {
		return e.exit
	}
	switch e.HTTPStatus {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return ExitUsage
	case http.StatusUnauthorized:
		return ExitAuth
	case http.StatusForbidden:
		return ExitForbidden
	case http.StatusNotFound:
		return ExitNotFound
	case http.StatusConflict:
		return ExitConflict
	case http.StatusTooManyRequests:
		return ExitRateLimited
	case http.StatusInsufficientStorage:
		return ExitStorageFull
	}
	if e.HTTPStatus >= 500 {
		return ExitServer
	}
	return ExitUnknown
}

// NewError는 CLI 자체 오류를 만든다.
func NewError(code string, exit int, msg, hint string) *Error {
	return &Error{Code: code, Message: msg, Hint: hint, exit: exit}
}

// UsageError는 잘못된 사용법 오류를 만든다.
func UsageError(format string, args ...any) *Error {
	return NewError(CodeUsage, ExitUsage, fmt.Sprintf(format, args...), "")
}

// AsError는 임의의 오류를 *Error로 바꾼다.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Code: CodeInternal, Message: err.Error(), exit: ExitUnknown}
}

var statusHints = map[int]string{
	http.StatusUnauthorized:        "토큰이 없거나 만료되었습니다. MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리에서 새 토큰을 발급한 뒤 MYBOX_TOKEN을 설정하거나 'mybox-cli auth login --token-stdin'을 실행하세요.",
	http.StatusForbidden:           "접근 권한이 없습니다. 암호 폴더와 공유받은 폴더는 Open API로 접근할 수 없습니다. 계정이 용량 초과나 이용 제한 상태인지도 확인하세요.",
	http.StatusNotFound:            "대상이 없습니다. 'mybox-cli ls' 또는 'mybox-cli search'로 경로나 ID를 다시 확인하세요.",
	http.StatusConflict:            "같은 이름이 이미 있습니다. 덮어쓰려면 --overwrite를, 다른 이름을 쓰려면 --name을 사용하세요.",
	http.StatusLocked:              "다른 작업이 대상을 사용 중입니다. 잠시 후 다시 시도하세요.",
	http.StatusTooManyRequests:     "API 사용 한도를 넘었습니다. 검색은 분당 30회, 그 외 API는 분당 240회입니다. 잠시 후 다시 시도하세요.",
	http.StatusInsufficientStorage: "MYBOX 저장 용량이 부족합니다. 'mybox-cli storage get'으로 용량을 확인하세요.",
	http.StatusBadRequest:          "요청 파라미터를 확인하세요. 'mybox-cli <명령> --help'에 사용 예가 있습니다.",
}

func retryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusLocked, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable:
		return true
	}
	return false
}

// apiErrorFromResponse는 HTTP 오류 응답을 *Error로 바꾼다.
func apiErrorFromResponse(status int, header http.Header, body []byte) *Error {
	e := &Error{HTTPStatus: status, Retryable: retryableStatus(status)}
	var payload struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"requestId"`
	}
	if json.Unmarshal(body, &payload) == nil && payload.Code != "" {
		e.Code, e.Message, e.RequestID = payload.Code, payload.Message, payload.RequestID
	} else {
		e.Code = fmt.Sprintf("HTTP-%d", status)
		e.Message = http.StatusText(status)
		if len(body) > 0 && len(body) < 512 {
			e.Details = string(body)
		}
	}
	if e.RequestID == "" {
		e.RequestID = header.Get("X-Request-Id")
	}
	e.Hint = statusHints[status]
	return e
}

// MarshalJSON은 HTML 이스케이프(<, >, &) 없이 JSON을 만든다. 끝 줄바꿈은 없다.
func MarshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
