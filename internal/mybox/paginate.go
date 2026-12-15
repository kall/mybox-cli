package mybox

import (
	"context"
	"encoding/json"
)

// PageFunc는 cursor로 한 페이지를 가져온다. 응답은 resources 배열과
// responseMetaData.nextCursor를 가진 JSON 객체다(목록, 휴지통, 검색 API 공통).
type PageFunc func(ctx context.Context, cursor string) (json.RawMessage, error)

type pageEnvelope struct {
	Resources        []json.RawMessage `json:"resources"`
	ResponseMetaData struct {
		NextCursor string `json:"nextCursor"`
	} `json:"responseMetaData"`
}

// CollectAll은 모든 페이지를 순회한다.
//   - onItem이 nil이면 첫 페이지의 다른 필드(fileCount 등)를 유지하고
//     resources를 모두 합친 JSON을 돌려준다.
//   - onItem이 있으면 항목마다 호출하고(스트리밍) nil을 돌려준다.
//
// maxPages가 0보다 크면 그 수만큼만 가져오고, 남은 cursor를 responseMetaData에 남긴다.
func CollectAll(ctx context.Context, cursor string, maxPages int, fetch PageFunc, onItem func(json.RawMessage) error) (json.RawMessage, error) {
	var first map[string]json.RawMessage
	all := []json.RawMessage{}
	next := cursor
	seen := map[string]bool{}
	if cursor != "" {
		seen[cursor] = true
	}
	for page := 1; ; page++ {
		raw, err := fetch(ctx, next)
		if err != nil {
			return nil, err
		}
		var env pageEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, &Error{Code: CodeBadResponse, Message: "페이지 응답을 해석할 수 없습니다: " + err.Error(), exit: ExitUnknown}
		}
		if first == nil {
			if err := json.Unmarshal(raw, &first); err != nil {
				return nil, &Error{Code: CodeBadResponse, Message: err.Error(), exit: ExitUnknown}
			}
		}
		for _, it := range env.Resources {
			if onItem != nil {
				if err := onItem(it); err != nil {
					return nil, err
				}
			} else {
				all = append(all, it)
			}
		}
		next = env.ResponseMetaData.NextCursor
		if next == "" || (maxPages > 0 && page >= maxPages) {
			break
		}
		if seen[next] {
			return nil, &Error{Code: CodeBadResponse, Message: "페이지 응답의 nextCursor가 반복됩니다: " + next, exit: ExitUnknown}
		}
		seen[next] = true
	}
	if onItem != nil {
		return nil, nil
	}
	if first == nil {
		first = map[string]json.RawMessage{}
	}
	first["resources"], _ = MarshalJSON(all)
	meta := map[string]string{}
	if next != "" {
		meta["nextCursor"] = next
	}
	first["responseMetaData"], _ = MarshalJSON(meta)
	return MarshalJSON(first)
}
