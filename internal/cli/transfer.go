package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/kall/mybox-cli/internal/mybox"
)

func (a *App) progress(label string) mybox.Progress {
	if a.quiet {
		return nil
	}
	return func(done, total int64) {
		if total > 0 {
			fmt.Fprintf(a.err, "\r%s %s / %s (%d%%)", label, humanBytes(done), humanBytes(total), done*100/total)
			if done >= total {
				fmt.Fprintln(a.err)
			}
		} else {
			fmt.Fprintf(a.err, "\r%s %s", label, humanBytes(done))
		}
	}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func (a *App) uploadCmd() *cobra.Command {
	var name string
	var overwrite bool
	cmd := &cobra.Command{
		Use:   "upload <로컬 파일> [대상 폴더 경로|ID]",
		Short: "파일 업로드",
		Long: `로컬 파일을 MYBOX 폴더에 올린다. 대상 폴더를 생략하면 루트(/)에 올린다.
같은 이름이 있으면 409 오류다. --overwrite로 덮어쓰면 resourceId는 그대로 유지된다.

동작:
  1. 업로드 URL 발급 (실제 파일 크기 사용)
  2. 스토리지 서버로 스트리밍 전송 (토큰은 보내지 않음)
  3. 서버가 받은 크기와 로컬 크기를 비교

업로드 최대 크기는 요금제마다 다르다('mybox-cli storage get'의 maxFileBytes).
진행률은 stderr에 출력한다(-q로 끔).

API: POST /v1/drive/files + 업로드 URL POST(multipart, Filedata)`,
		Example: examples(
			"mybox-cli upload ./report.pdf /문서/2026",
			"mybox-cli upload ./report.pdf /문서/2026 --name 보고서.pdf --overwrite",
		),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			parentID := ""
			if len(args) == 2 && mybox.CleanPath(args[1]) != "/" {
				it, err := c.ResolveFolder(ctx, args[1])
				if err != nil {
					return err
				}
				parentID = it.ID
			}
			res, err := c.Upload(ctx, mybox.UploadRequest{
				LocalPath: args[0], ParentID: parentID, Name: name, Overwrite: overwrite,
				Progress: a.progress("업로드"),
			})
			if err != nil {
				return err
			}
			return a.p.Print(res)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "MYBOX에 저장할 이름 (기본: 로컬 파일 이름)")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "같은 이름이 있으면 덮어씀")
	return cmd
}

func (a *App) downloadCmd() *cobra.Command {
	var output string
	var force bool
	cmd := &cobra.Command{
		Use:   "download <경로|ID> [로컬 경로]",
		Short: "파일 다운로드",
		Long: `MYBOX 파일을 내려받는다. 로컬 경로를 생략하면 현재 폴더에 원래 이름으로 저장한다.
로컬 경로가 폴더이면 그 안에 원래 이름으로 저장한다. '-'이면 stdout에 내용을 쓴다
(이때 결과 JSON은 stderr에 쓴다). 로컬 파일이 이미 있으면 --force가 필요하다.

임시 파일에 받은 뒤 이름을 바꾸므로 중간에 실패해도 깨진 파일이 남지 않는다.

API: GET /v1/drive/files/{fileId}/download + 다운로드 URL GET`,
		Example: examples(
			"mybox-cli download /문서/2026/report.pdf",
			"mybox-cli download /문서/2026/report.pdf ./out/ --force",
			"mybox-cli download /메모/todo.txt - | head",
		),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 {
				if output != "" {
					return mybox.UsageError("로컬 경로 인자와 -o는 함께 쓸 수 없습니다")
				}
				output = args[1]
			}
			c, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			it, err := c.Resolve(ctx, args[0])
			if err != nil {
				return err
			}
			if it.IsFolder() {
				return mybox.NewError(mybox.CodeNotAFile, mybox.ExitUsage, "폴더는 내려받을 수 없습니다: "+args[0], "폴더 다운로드는 아직 지원하지 않습니다.")
			}
			req := mybox.DownloadRequest{FileID: it.ID, Force: force}
			if output == "-" {
				if a.planLocal("download " + it.ID + " → stdout") {
					return nil
				}
				req.Writer = a.out
			} else {
				dest := output
				if dest == "" {
					dest = "."
				}
				// 끝이 / 이거나 이미 폴더이면 그 안에 원래 이름으로 저장한다.
				dirTarget := strings.HasSuffix(output, "/") || strings.HasSuffix(output, string(os.PathSeparator))
				if !dirTarget {
					if st, err := os.Stat(dest); err == nil && st.IsDir() {
						dirTarget = true
					}
				}
				if dirTarget {
					dest = filepath.Join(dest, safeName(it.Name))
				}
				if a.planLocal("download " + it.ID + " → " + dest) {
					return nil
				}
				if strings.HasSuffix(output, "/") || strings.HasSuffix(output, string(os.PathSeparator)) {
					if err := os.MkdirAll(output, 0o755); err != nil {
						return mybox.NewError(mybox.CodeLocalFile, mybox.ExitUsage, "로컬 폴더를 만들 수 없습니다: "+err.Error(), "")
					}
				}
				req.Dest = dest
				req.Progress = a.progress("다운로드")
			}
			res, err := c.Download(ctx, req)
			if err != nil {
				return err
			}
			if req.Writer != nil {
				// stdout에는 파일 내용만 쓴다.
				pp := *a.p
				pp.Out = a.err
				return pp.Print(mergeJSON(nil, map[string]any{"resourceId": res.ResourceID, "bytes": res.Bytes, "name": it.Name}))
			}
			return a.p.Print(mergeJSON(nil, map[string]any{"resourceId": res.ResourceID, "path": res.Path, "bytes": res.Bytes, "name": it.Name}))
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "저장할 로컬 경로 ('-'이면 stdout)")
	cmd.Flags().BoolVar(&force, "force", false, "로컬 파일이 있으면 덮어씀")
	return cmd
}

// safeName은 로컬 파일 이름으로 쓸 수 없는 문자를 바꾼다.
func safeName(name string) string {
	if name == "" || name == "." || name == ".." {
		return "download"
	}
	out := []rune(name)
	for i, r := range out {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', 0:
			out[i] = '_'
		}
	}
	return string(out)
}

func (a *App) urlCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "url",
		Short: "업로드/다운로드 URL만 발급 (전송은 하지 않음)",
		Long:  "업로드·다운로드 URL을 발급한다. 다른 도구로 직접 전송할 때 쓴다. 보통은 upload, download 명령을 쓴다.",
	}

	var name, parent, modified string
	var size int64
	var overwrite, resume bool
	up := &cobra.Command{
		Use:   "upload",
		Short: "업로드 URL 발급",
		Long: `업로드 URL을 발급한다. URL은 48시간 유효하고 1회만 쓸 수 있다.
URL에 multipart/form-data로 POST하고 파일 필드 이름은 Filedata다. Authorization 헤더는 필요 없다.
주의: --size를 실제보다 작게 주면 서버가 내용을 잘라서 저장한다.

API: POST /v1/drive/files`,
		Example: examples(
			"mybox-cli url upload --name report.pdf --size 1048576 --parent /문서",
			"curl -F \"Filedata=@report.pdf\" \"$(mybox-cli url upload --name report.pdf --size $(stat -c %s report.pdf) -r --jq .uploadUrl)\"",
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" || !cmd.Flags().Changed("size") {
				return mybox.UsageError("--name과 --size가 필요합니다")
			}
			c, err := a.Client()
			if err != nil {
				return err
			}
			parentID := ""
			if parent != "" && mybox.CleanPath(parent) != "/" {
				it, err := c.ResolveFolder(cmd.Context(), parent)
				if err != nil {
					return err
				}
				parentID = it.ID
			}
			if resume && modified == "" {
				modified = time.Now().Format(time.RFC3339)
			}
			_, raw, err := c.CreateUploadURL(cmd.Context(), mybox.UploadURLRequest{
				FileName: name, FileSize: size, ParentID: parentID, Overwrite: overwrite, Resume: resume, ModifiedTime: modified,
			})
			if err != nil {
				return err
			}
			return a.p.Print(raw)
		},
	}
	up.Flags().StringVar(&name, "name", "", "파일 이름 (확장자 포함, 필수)")
	up.Flags().Int64Var(&size, "size", 0, "파일 크기 bytes (필수, 정확한 값)")
	up.Flags().StringVar(&parent, "parent", "", "대상 폴더 경로 또는 ID (기본: 루트)")
	up.Flags().BoolVar(&overwrite, "overwrite", false, "같은 이름이 있으면 덮어씀")
	up.Flags().BoolVar(&resume, "resume", false, "이어올리기 요청 (실측에서 동작을 확인하지 못함)")
	up.Flags().StringVar(&modified, "modified-time", "", "파일 수정 일시 RFC 3339 (--resume과 함께)")

	down := &cobra.Command{
		Use:   "download <경로|ID>",
		Short: "다운로드 URL 발급",
		Long: `다운로드 URL을 발급한다. URL은 10분 유효하고 1회만 쓸 수 있다. Authorization 헤더는 필요 없다.

API: GET /v1/drive/files/{fileId}/download`,
		Example: examples("curl -o a.pdf \"$(mybox-cli url download /문서/a.pdf -r --jq .downloadUrl)\""),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			id, err := c.ResolveID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			_, raw, err := c.CreateDownloadURL(cmd.Context(), id)
			if err != nil {
				return err
			}
			return a.p.Print(raw)
		},
	}
	cmd.AddCommand(up, down)
	return cmd
}
