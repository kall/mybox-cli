package mybox

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/kall/mybox-cli/internal/apiclient"
)

// TargetKind는 인자가 경로인지 ID인지 나타낸다.
type TargetKind int

const (
	TargetPath TargetKind = iota
	TargetID
)

// idPattern은 resourceId 형식이다. 실측상 표준 base64(끝 = 없음)이지만
// 형식이 바뀔 수 있으므로 base64 계열 문자를 모두 허용한다.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9+/=_-]+$`)

// ParseTarget은 인자를 해석한다.
//   - "/"로 시작: 경로
//   - "id:"로 시작: 나머지가 ID
//   - base64 문자로만 구성: ID
//   - 그 외: 오류 (예: "문서/a.pdf"처럼 / 를 빠뜨린 경로)
func ParseTarget(arg string) (TargetKind, string, error) {
	switch {
	case arg == "":
		return 0, "", NewError(CodeInvalidTarget, ExitUsage, "대상이 비어 있습니다", "경로는 /로 시작하고, ID는 API 응답의 resourceId를 그대로 쓰세요.")
	case strings.HasPrefix(arg, "/"):
		return TargetPath, CleanPath(arg), nil
	case strings.HasPrefix(arg, "id:"):
		id := strings.TrimPrefix(arg, "id:")
		if !idPattern.MatchString(id) {
			return 0, "", NewError(CodeInvalidTarget, ExitUsage, "ID 형식이 아닙니다: "+arg, "")
		}
		return TargetID, id, nil
	case idPattern.MatchString(arg) && !strings.Contains(arg, "/"):
		return TargetID, arg, nil
	}
	return 0, "", NewError(CodeInvalidTarget, ExitUsage, "경로도 ID도 아닙니다: "+arg,
		fmt.Sprintf("경로는 /로 시작해야 합니다 (예: /%s).", strings.TrimLeft(arg, "./")))
}

// CleanPath는 경로를 정규화한다. 결과는 "/" 또는 "/a/b" 형식이다.
func CleanPath(p string) string {
	return path.Clean("/" + strings.TrimSpace(p))
}

// Item은 경로 변환 결과다.
type Item struct {
	ID       string `json:"resourceId"`
	ParentID string `json:"parentId,omitempty"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Path     string `json:"path,omitempty"`
}

// IsFolder는 폴더인지 알려 준다.
func (i *Item) IsFolder() bool { return i.Type == "folder" }

// RootID는 루트 폴더 ID를 돌려준다. 루트 항목의 parentId가 루트 폴더 ID다(실측).
func (c *Client) RootID(ctx context.Context) (string, error) {
	c.mu.Lock()
	id := c.rootID
	c.mu.Unlock()
	if id != "" {
		return id, nil
	}
	list, _, err := c.List(ctx, "", ListOptions{Count: 1})
	if err != nil {
		return "", err
	}
	if len(list.Resources) == 0 {
		return "", NewError(CodeRootUnknown, ExitUnknown, "루트 폴더가 비어 있어 루트 폴더 ID를 알 수 없습니다",
			"루트를 대상으로 하는 대신 'mybox-cli mkdir /폴더'로 폴더를 만든 뒤 그 폴더를 사용하세요.")
	}
	id = list.Resources[0].ParentId
	c.mu.Lock()
	c.rootID = id
	c.mu.Unlock()
	return id, nil
}

// childrenOf는 폴더의 모든 하위 항목을 가져온다(캐시 사용). folderID가 비면 루트.
func (c *Client) childrenOf(ctx context.Context, folderID string) ([]apiclient.ResourceItem, error) {
	c.mu.Lock()
	items, ok := c.children[folderID]
	c.mu.Unlock()
	if ok {
		return items, nil
	}
	items = nil
	cursor := ""
	seen := map[string]bool{}
	for {
		list, _, err := c.List(ctx, folderID, ListOptions{Count: 1000, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		items = append(items, list.Resources...)
		if folderID == "" && len(list.Resources) > 0 {
			c.mu.Lock()
			c.rootID = list.Resources[0].ParentId
			c.mu.Unlock()
		}
		if list.ResponseMetaData.NextCursor == nil || *list.ResponseMetaData.NextCursor == "" {
			break
		}
		next := *list.ResponseMetaData.NextCursor
		if seen[next] {
			return nil, &Error{Code: CodeBadResponse, Message: "목록 응답의 nextCursor가 반복됩니다: " + next, exit: ExitUnknown}
		}
		seen[next] = true
		cursor = next
	}
	c.mu.Lock()
	c.children[folderID] = items
	c.mu.Unlock()
	return items, nil
}

// ResolvePath는 경로를 Item으로 바꾼다. 루트부터 한 단계씩 목록을 조회한다.
func (c *Client) ResolvePath(ctx context.Context, p string) (*Item, error) {
	p = CleanPath(p)
	if p == "/" {
		id, err := c.RootID(ctx)
		if err != nil {
			return nil, err
		}
		return &Item{ID: id, Name: "", Type: "folder", Path: "/"}, nil
	}
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	parentID := "" // 루트
	var cur *Item
	for i, seg := range segs {
		items, err := c.childrenOf(ctx, parentID)
		if err != nil {
			return nil, err
		}
		var matches []apiclient.ResourceItem
		for _, it := range items {
			if it.Name == seg {
				matches = append(matches, it)
			}
		}
		sofar := "/" + strings.Join(segs[:i+1], "/")
		switch len(matches) {
		case 0:
			e := NewError(CodeNotFoundPath, ExitNotFound, "경로를 찾을 수 없습니다: "+sofar,
				"'mybox-cli ls "+path.Dir(sofar)+"'로 이름을 확인하세요. 이름은 대소문자와 확장자까지 정확히 같아야 합니다.")
			e.Details = map[string]string{"path": p, "missing": sofar}
			return nil, e
		case 1:
		default:
			ids := make([]string, len(matches))
			for k, m := range matches {
				ids[k] = m.ResourceId
			}
			e := NewError(CodeAmbiguousPath, ExitUsage, "같은 이름이 여러 개 있습니다: "+sofar, "ID로 지정하세요.")
			e.Details = map[string]any{"path": sofar, "candidates": ids}
			return nil, e
		}
		m := matches[0]
		cur = &Item{ID: m.ResourceId, ParentID: m.ParentId, Name: m.Name, Type: string(m.Type), Path: sofar}
		if i < len(segs)-1 && !cur.IsFolder() {
			return nil, NewError(CodeNotAFolder, ExitUsage, "폴더가 아닙니다: "+sofar, "")
		}
		parentID = m.ResourceId
	}
	return cur, nil
}

// Resolve는 경로 또는 ID 인자를 Item으로 바꾼다. ID이면 속성을 조회한다.
func (c *Client) Resolve(ctx context.Context, arg string) (*Item, error) {
	kind, v, err := ParseTarget(arg)
	if err != nil {
		return nil, err
	}
	if kind == TargetPath {
		return c.ResolvePath(ctx, v)
	}
	d, _, err := c.Stat(ctx, v)
	if err != nil {
		return nil, err
	}
	return &Item{ID: d.ResourceId, ParentID: d.ParentId, Name: d.Name, Type: string(d.Type)}, nil
}

// ResolveID는 인자를 ID로 바꾼다. ID 인자는 조회 없이 그대로 돌려준다.
func (c *Client) ResolveID(ctx context.Context, arg string) (string, error) {
	kind, v, err := ParseTarget(arg)
	if err != nil {
		return "", err
	}
	if kind == TargetID {
		return v, nil
	}
	it, err := c.ResolvePath(ctx, v)
	if err != nil {
		return "", err
	}
	return it.ID, nil
}

// ResolveFolder는 인자를 폴더 Item으로 바꾼다. 폴더가 아니면 오류다.
func (c *Client) ResolveFolder(ctx context.Context, arg string) (*Item, error) {
	it, err := c.Resolve(ctx, arg)
	if err != nil {
		return nil, err
	}
	if !it.IsFolder() {
		return nil, NewError(CodeNotAFolder, ExitUsage, "폴더가 아닙니다: "+arg, "")
	}
	return it, nil
}

// MkdirAll은 경로의 폴더를 모두 만든다(이미 있으면 그대로 사용). 마지막 폴더를 돌려준다.
func (c *Client) MkdirAll(ctx context.Context, p string) (*Item, bool, error) {
	p = CleanPath(p)
	if p == "/" {
		it, err := c.ResolvePath(ctx, "/")
		return it, false, err
	}
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	parentID := ""
	created := false
	var cur *Item
	for i, seg := range segs {
		sofar := "/" + strings.Join(segs[:i+1], "/")
		items, err := c.childrenOf(ctx, parentID)
		if err != nil {
			return nil, false, err
		}
		var found *apiclient.ResourceItem
		for k := range items {
			if items[k].Name == seg {
				if found != nil {
					return nil, false, NewError(CodeAmbiguousPath, ExitUsage, "같은 이름이 여러 개 있습니다: "+sofar, "ID로 지정하세요.")
				}
				found = &items[k]
			}
		}
		if found != nil {
			if found.Type != apiclient.ResourceItemTypeFolder {
				return nil, false, NewError(CodeNotAFolder, ExitConflict, "같은 이름의 파일이 있습니다: "+sofar, "")
			}
			cur = &Item{ID: found.ResourceId, ParentID: found.ParentId, Name: found.Name, Type: "folder", Path: sofar}
		} else {
			r, _, err := c.CreateFolder(ctx, seg, parentID)
			if err != nil {
				return nil, false, err
			}
			created = true
			cur = &Item{ID: r.ResourceId, ParentID: parentID, Name: r.Name, Type: "folder", Path: sofar}
		}
		parentID = cur.ID
	}
	return cur, created, nil
}

// SplitParent는 "/a/b/c"를 ("/a/b", "c")로 나눈다.
func SplitParent(p string) (string, string) {
	p = CleanPath(p)
	return path.Dir(p), path.Base(p)
}
