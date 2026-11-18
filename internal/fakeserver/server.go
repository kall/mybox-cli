// Package fakeserver는 테스트용 가짜 MYBOX Open API 서버다.
// 실측(docs/research/verification-log.md)으로 확인한 동작을 흉내 낸다.
package fakeserver

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Token은 가짜 서버가 받는 토큰이다.
const Token = "mbx_pat_test"

type node struct {
	ID, Parent, Name, Type string
	Content                []byte
	Size                   int64
	Fav                    bool
	Created, Modified      time.Time
	Deleted                bool
	DeletedAt              time.Time
}

// Server는 가짜 서버다.
type Server struct {
	*httptest.Server

	mu        sync.Mutex
	seq       int64
	root      string
	trashDir  string
	nodes     map[string]*node
	uploads   map[string]pendingUpload
	downloads map[string]string
	trashDays int
	failures  []failure
	Calls     []string // "METHOD path" 기록
	MaxFile   int64
}

type pendingUpload struct {
	Parent, Name string
	Size         int64
	Overwrite    string // 덮어쓸 기존 ID
}

type failure struct {
	match  string
	status int
	count  int
}

// New는 서버를 시작한다. 테스트가 끝나면 Close를 부른다.
func New() *Server {
	s := &Server{nodes: map[string]*node{}, uploads: map[string]pendingUpload{}, downloads: map[string]string{}, trashDays: 30, MaxFile: 10 << 30}
	s.root = s.newID("D")
	s.trashDir = s.newID("D")
	s.nodes[s.root] = &node{ID: s.root, Parent: s.newID("D"), Name: "", Type: "folder", Created: time.Now()}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

func (s *Server) newID(kind string) string {
	s.seq++
	return base64.RawStdEncoding.EncodeToString([]byte(fmt.Sprintf("tester|%d|%s|0", 1000+s.seq, kind)))
}

// FailNext는 경로에 match가 들어간 다음 요청 count개를 status로 실패시킨다.
func (s *Server) FailNext(match string, status, count int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = append(s.failures, failure{match, status, count})
}

// RootID는 루트 폴더 ID다.
func (s *Server) RootID() string { return s.root }

// AddFolder는 폴더를 만든다(테스트 준비용). parent가 비면 루트.
func (s *Server) AddFolder(parent, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if parent == "" {
		parent = s.root
	}
	id := s.newID("D")
	now := time.Now()
	s.nodes[id] = &node{ID: id, Parent: parent, Name: name, Type: "folder", Created: now, Modified: now}
	return id
}

// AddFile은 파일을 만든다(테스트 준비용). parent가 비면 루트.
func (s *Server) AddFile(parent, name string, content []byte) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if parent == "" {
		parent = s.root
	}
	id := s.newID("F")
	now := time.Now()
	s.nodes[id] = &node{ID: id, Parent: parent, Name: name, Type: "file", Content: content, Size: int64(len(content)), Created: now, Modified: now}
	return id
}

// Content는 파일 내용을 돌려준다.
func (s *Server) Content(id string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.nodes[id]
	if !ok {
		return nil, false
	}
	return n.Content, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func plat(w http.ResponseWriter, status int) {
	id := randHex(8)
	w.Header().Set("X-Request-Id", id)
	writeJSON(w, status, map[string]string{
		"code": fmt.Sprintf("PLAT-%d", status), "message": strings.ToUpper(strings.ReplaceAll(http.StatusText(status), " ", "_")),
		"requestId": id, "timestamp": time.Now().Format(time.RFC3339),
	})
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls = append(s.Calls, r.Method+" "+r.URL.Path)
	for i := range s.failures {
		f := &s.failures[i]
		if f.count > 0 && strings.Contains(r.URL.Path, f.match) {
			f.count--
			plat(w, f.status)
			return
		}
	}

	path := r.URL.Path
	if strings.HasPrefix(path, "/v1/storage/") {
		s.handleStorage(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+Token {
		plat(w, 401)
		return
	}
	seg := strings.Split(strings.Trim(path, "/"), "/")
	// RawPath로 인코딩된 ID(%2F 등)를 복원한다.
	if r.URL.RawPath != "" {
		raw := strings.Split(strings.Trim(r.URL.RawPath, "/"), "/")
		if len(raw) == len(seg) {
			for i := range raw {
				seg[i], _ = unescape(raw[i])
			}
		}
	}
	m := r.Method
	if len(seg) > 1 && seg[1] == "search" {
		if m == "GET" && strings.HasPrefix(path, "/v1/search/resources/") {
			s.search(w, r, strings.TrimPrefix(path, "/v1/search/resources/"))
		} else {
			plat(w, 404)
		}
		return
	}
	switch {
	case m == "GET" && path == "/v1/drive/storage":
		s.storage(w)
	case m == "PATCH" && path == "/v1/drive/storage":
		var b struct{ TrashAutoDeleteDays int }
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch b.TrashAutoDeleteDays {
		case 0, 5, 15, 30, 50:
			s.trashDays = b.TrashAutoDeleteDays
			writeJSON(w, 200, map[string]int{"trashAutoDeleteDays": s.trashDays})
		default:
			plat(w, 400)
		}
	case m == "GET" && path == "/v1/drive/resources":
		s.list(w, r, s.root, false)
	case m == "GET" && len(seg) == 5 && seg[2] == "folders" && seg[4] == "resources":
		s.list(w, r, seg[3], false)
	case m == "GET" && len(seg) == 4 && seg[2] == "resources":
		n, ok := s.nodes[seg[3]]
		if !ok {
			plat(w, 404)
			return
		}
		writeJSON(w, 200, s.detail(n))
	case m == "DELETE" && len(seg) == 4 && seg[2] == "resources":
		n := s.live(seg[3])
		if n == nil {
			plat(w, 404)
			return
		}
		s.trash(n)
		w.WriteHeader(204)
	case m == "POST" && path == "/v1/drive/folders":
		var b struct{ FolderName, ParentId string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		parent := orDefault(b.ParentId, s.root)
		if b.FolderName == "" || s.folder(parent) == nil {
			plat(w, map[bool]int{true: 400, false: 404}[b.FolderName == ""])
			return
		}
		if s.child(parent, b.FolderName) != nil {
			plat(w, 409)
			return
		}
		id := s.newID("D")
		now := time.Now()
		s.nodes[id] = &node{ID: id, Parent: parent, Name: b.FolderName, Type: "folder", Created: now, Modified: now}
		writeJSON(w, 201, map[string]string{"resourceId": id, "name": b.FolderName})
	case m == "POST" && path == "/v1/drive/files":
		var b struct {
			FileName    string
			FileSize    *int64
			ParentId    string
			IsOverwrite bool
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		parent := orDefault(b.ParentId, s.root)
		if b.FileName == "" || b.FileSize == nil || *b.FileSize < 0 {
			plat(w, 400)
			return
		}
		if s.folder(parent) == nil {
			plat(w, 404)
			return
		}
		p := pendingUpload{Parent: parent, Name: b.FileName, Size: *b.FileSize}
		if ex := s.child(parent, b.FileName); ex != nil {
			if !b.IsOverwrite {
				plat(w, 409)
				return
			}
			p.Overwrite = ex.ID
		}
		tok := randHex(16)
		s.uploads[tok] = p
		writeJSON(w, 201, map[string]any{"uploadUrl": s.URL + "/v1/storage/upload?auth=4&stoken=" + tok, "offset": 0})
	case m == "GET" && len(seg) == 5 && seg[2] == "files" && seg[4] == "download":
		n := s.live(seg[3])
		if n == nil || n.Type != "file" {
			plat(w, 404)
			return
		}
		tok := randHex(16)
		s.downloads[tok] = n.ID
		writeJSON(w, 200, map[string]any{"downloadUrl": s.URL + "/v1/storage/download?auth=3&resourceKey=" + n.ID + "&atoken=" + tok, "expiresIn": 600})
	case m == "POST" && len(seg) == 5 && seg[2] == "resources":
		s.resourceAction(w, r, seg[3], seg[4])
	case m == "GET" && path == "/v1/drive/trash":
		s.list(w, r, "", true)
	case m == "DELETE" && path == "/v1/drive/trash":
		for id, n := range s.nodes {
			if n.Deleted {
				delete(s.nodes, id)
			}
		}
		w.WriteHeader(204)
	case m == "DELETE" && len(seg) == 4 && seg[2] == "trash":
		n, ok := s.nodes[seg[3]]
		if !ok || !n.Deleted {
			plat(w, 404)
			return
		}
		delete(s.nodes, n.ID)
		w.WriteHeader(204)
	case m == "POST" && len(seg) == 5 && seg[2] == "trash" && seg[4] == "restore":
		n, ok := s.nodes[seg[3]]
		if !ok || !n.Deleted {
			plat(w, 404)
			return
		}
		var b struct{ IsOverwrite bool }
		_ = json.NewDecoder(r.Body).Decode(&b)
		orig := n.Parent
		if ex := s.child(orig, n.Name); ex != nil {
			if !b.IsOverwrite {
				plat(w, 409)
				return
			}
			delete(s.nodes, ex.ID)
		}
		n.Deleted = false
		w.WriteHeader(200)
	default:
		plat(w, 404)
	}
}

func unescape(s string) (string, error) {
	return strings.NewReplacer("%2F", "/", "%2f", "/", "%2B", "+", "%2b", "+", "%3D", "=", "%3d", "=").Replace(s), nil
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func (s *Server) live(id string) *node {
	n, ok := s.nodes[id]
	if !ok || n.Deleted || id == s.root {
		return nil
	}
	return n
}

func (s *Server) folder(id string) *node {
	n, ok := s.nodes[id]
	if !ok || n.Deleted || n.Type != "folder" {
		return nil
	}
	return n
}

func (s *Server) child(parent, name string) *node {
	for _, n := range s.nodes {
		if n.Parent == parent && n.Name == name && !n.Deleted {
			return n
		}
	}
	return nil
}

func (s *Server) trash(n *node) {
	n.Deleted = true
	n.DeletedAt = time.Now()
}

func (s *Server) storage(w http.ResponseWriter) {
	var used int64
	counts := map[string]int{"total": 0, "image": 0, "video": 0, "audio": 0, "document": 0, "archive": 0, "executable": 0, "etc": 0}
	for _, n := range s.nodes {
		if n.Type == "file" {
			used += n.Size
			counts["total"]++
			counts[category(n.Name)]++
		}
	}
	writeJSON(w, 200, map[string]any{"usedBytes": used, "quotaBytes": int64(80) << 30, "maxFileBytes": s.MaxFile, "trashAutoDeleteDays": s.trashDays, "fileCounts": counts})
}

func category(name string) string {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return "etc"
	}
	switch strings.ToLower(name[i+1:]) {
	case "jpg", "jpeg", "png", "gif", "heic":
		return "image"
	case "mp4", "mov", "avi":
		return "video"
	case "mp3", "wav", "flac":
		return "audio"
	case "txt", "pdf", "doc", "docx", "hwp", "xlsx", "md":
		return "document"
	case "zip", "tar", "gz", "7z":
		return "archive"
	case "exe", "app":
		return "executable"
	}
	return "etc"
}

func (s *Server) item(n *node) map[string]any {
	parent := n.Parent
	if n.Deleted {
		parent = s.trashDir
	}
	m := map[string]any{
		"resourceId": n.ID, "parentId": parent, "name": n.Name, "type": n.Type, "size": n.Size,
		"isFavorite": n.Fav, "isHidden": false, "lastModifiedBy": "tester",
		"createdAt": n.Created.Format(time.RFC3339), "modifiedAt": n.Modified.Format(time.RFC3339), "accessedAt": n.Modified.Format(time.RFC3339),
	}
	if n.Type == "file" {
		m["category"] = category(n.Name)
	}
	return m
}

func (s *Server) detail(n *node) map[string]any {
	m := s.item(n)
	if n.Type == "folder" {
		f, d := 0, 0
		for _, c := range s.nodes {
			if c.Parent == n.ID && !c.Deleted {
				if c.Type == "file" {
					f++
				} else {
					d++
				}
			}
		}
		m["fileCount"], m["subFolderCount"] = f, d
	}
	return m
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, folder string, trash bool) {
	if !trash && s.folder(folder) == nil {
		plat(w, 404)
		return
	}
	var items []*node
	for _, n := range s.nodes {
		if trash && n.Deleted || !trash && n.Parent == folder && !n.Deleted {
			items = append(items, n)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Type != items[j].Type {
			return items[i].Type == "folder"
		}
		return items[i].Name < items[j].Name
	})
	count, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if count == 0 {
		count = 100
	}
	if count > 1000 {
		plat(w, 400)
		return
	}
	page, next := paginate(items, r.URL.Query().Get("cursor"), count)
	res := []map[string]any{}
	files, folders := 0, 0
	for _, n := range items {
		if n.Type == "file" {
			files++
		} else {
			folders++
		}
	}
	for _, n := range page {
		m := s.item(n)
		if trash {
			delete(m, "isFavorite")
			delete(m, "isHidden")
			m["deletedAt"] = n.DeletedAt.Format(time.RFC3339)
			m["parentId"] = n.Parent
		}
		res = append(res, m)
	}
	meta := map[string]string{}
	if next != "" {
		meta["nextCursor"] = next
	}
	writeJSON(w, 200, map[string]any{"fileCount": files, "subFolderCount": folders, "resources": res, "responseMetaData": meta})
}

func paginate(items []*node, cursor string, count int) ([]*node, string) {
	start := 0
	if cursor != "" {
		b, _ := base64.RawStdEncoding.DecodeString(cursor)
		start, _ = strconv.Atoi(string(b))
	}
	if start > len(items) {
		start = len(items)
	}
	end := start + count
	if end >= len(items) {
		return items[start:], ""
	}
	return items[start:end], base64.RawStdEncoding.EncodeToString([]byte(strconv.Itoa(end)))
}

func (s *Server) pathOf(n *node) string {
	var parts []string
	for cur := n; cur != nil && cur.ID != s.root; cur = s.nodes[cur.Parent] {
		parts = append([]string{cur.Name}, parts...)
	}
	p := "/" + strings.Join(parts, "/")
	if n.Type == "folder" && p != "/" {
		p += "/"
	}
	return p
}

func (s *Server) search(w http.ResponseWriter, r *http.Request, kind string) {
	q := r.URL.Query()
	count, _ := strconv.Atoi(q.Get("count"))
	if count == 0 {
		count = 20
	}
	if count < 20 || count > 200 {
		plat(w, 400)
		return
	}
	words := strings.Fields(strings.ToLower(q.Get("q")))
	cat, path, parentPath := q.Get("category"), q.Get("path"), q.Get("parentPath")
	if len(words) == 0 && cat == "" && path == "" && q.Get("startDate") == "" && q.Get("endDate") == "" {
		plat(w, 400)
		return
	}
	norm := func(p string) string {
		if p == "" {
			return ""
		}
		return strings.TrimRight(p, "/") + "/"
	}
	var items []*node
	for _, n := range s.nodes {
		if n.Deleted || n.ID == s.root || (kind == "files") != (n.Type == "file") {
			continue
		}
		np := s.pathOf(n)
		if path != "" {
			if np == norm(path) {
				items = append(items, n)
			}
			continue
		}
		if parentPath != "" && !strings.HasPrefix(np, norm(parentPath)) {
			continue
		}
		if cat != "" && category(n.Name) != cat {
			continue
		}
		ok := true
		for _, wd := range words {
			ok = ok && strings.Contains(strings.ToLower(n.Name), wd)
		}
		if ok {
			items = append(items, n)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	page, next := paginate(items, q.Get("cursor"), count)
	res := []map[string]any{}
	for _, n := range page {
		np := s.pathOf(n)
		parentPath := s.pathOf(s.nodes[n.Parent])
		m := map[string]any{"resourceId": n.ID, "parentId": n.Parent, "name": n.Name, "path": np, "parentPath": parentPath,
			"createdAt": n.Created.Format(time.RFC3339), "modifiedAt": n.Modified.Format(time.RFC3339)}
		if n.Type == "file" {
			m["category"], m["size"] = category(n.Name), n.Size
		}
		res = append(res, m)
	}
	meta := map[string]string{}
	if next != "" {
		meta["nextCursor"] = next
	}
	writeJSON(w, 200, map[string]any{"resources": res, "responseMetaData": meta})
}

func (s *Server) resourceAction(w http.ResponseWriter, r *http.Request, id, action string) {
	n := s.live(id)
	if n == nil {
		plat(w, 404)
		return
	}
	var b struct {
		ParentId    *string
		Name        string
		IsOverwrite bool
	}
	_ = json.NewDecoder(r.Body).Decode(&b)
	switch action {
	case "favorite", "unfavorite":
		n.Fav = action == "favorite"
		writeJSON(w, 200, map[string]any{"resourceId": n.ID, "isFavorite": n.Fav})
	case "rename":
		if b.Name == "" {
			plat(w, 400)
			return
		}
		if ex := s.child(n.Parent, b.Name); ex != nil && ex != n {
			plat(w, 409)
			return
		}
		n.Name, n.Modified = b.Name, time.Now()
		writeJSON(w, 200, map[string]string{"name": n.Name})
	case "move", "copy":
		parent := s.root // 바디가 비면 루트 (실측)
		if b.ParentId != nil && *b.ParentId != "" {
			parent = *b.ParentId
		} else if action == "move" {
			plat(w, 400)
			return
		}
		if s.folder(parent) == nil {
			plat(w, 404)
			return
		}
		name := n.Name
		if action == "copy" && b.Name != "" {
			name = b.Name
		}
		if ex := s.child(parent, name); ex != nil && ex != n {
			if !b.IsOverwrite {
				plat(w, 409)
				return
			}
			delete(s.nodes, ex.ID)
		}
		if action == "move" {
			n.Parent = parent
			w.WriteHeader(200)
			return
		}
		cp := *n
		cp.ID = s.newID(map[string]string{"file": "F", "folder": "D"}[n.Type])
		cp.Parent, cp.Name, cp.Created = parent, name, time.Now()
		s.nodes[cp.ID] = &cp
		writeJSON(w, 201, map[string]string{"resourceId": cp.ID, "name": cp.Name})
	default:
		plat(w, 404)
	}
}

func (s *Server) handleStorage(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/storage/upload":
		tok := r.URL.Query().Get("stoken")
		p, ok := s.uploads[tok]
		if !ok || r.Method != "POST" {
			writeJSON(w, 400, map[string]string{"message": "Param Not Exist"})
			return
		}
		f, _, err := r.FormFile("Filedata")
		if err != nil {
			writeJSON(w, 400, map[string]string{"message": "Param Not Exist"})
			return
		}
		data, _ := io.ReadAll(f)
		delete(s.uploads, tok)
		// 신고한 크기보다 길면 잘라서 저장한다 (실측).
		if int64(len(data)) > p.Size {
			data = data[:p.Size]
		}
		id := p.Overwrite
		now := time.Now()
		if id == "" {
			id = s.newID("F")
			s.nodes[id] = &node{ID: id, Parent: p.Parent, Name: p.Name, Type: "file", Created: now}
		}
		n := s.nodes[id]
		n.Content, n.Size, n.Modified = data, int64(len(data)), now
		writeJSON(w, 200, map[string]any{"resourceId": id, "name": n.Name, "fileSize": n.Size})
	case "/v1/storage/download":
		tok := r.URL.Query().Get("atoken")
		id, ok := s.downloads[tok]
		if !ok {
			w.WriteHeader(403)
			return
		}
		delete(s.downloads, tok)
		n := s.nodes[id]
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(n.Content)))
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, n.Name))
		_, _ = w.Write(n.Content)
	default:
		w.WriteHeader(404)
	}
}
