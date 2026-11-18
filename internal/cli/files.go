package cli

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/spf13/cobra"

	"github.com/kall/mybox-cli/internal/mybox"
)

func (a *App) lsCmd() *cobra.Command {
	var l listFlags
	cmd := &cobra.Command{
		Use:   "ls [경로|ID]",
		Short: "폴더 내 파일/폴더 목록 조회 (인자가 없으면 루트)",
		Long: `폴더 바로 아래의 파일/폴더 목록을 조회한다. 결과는 폴더가 먼저, 파일이 나중에 온다.
한 페이지는 기본 100개, 최대 1000개다. 모든 항목이 필요하면 --all을 쓴다.

API: GET /v1/drive/resources, GET /v1/drive/folders/{folderId}/resources`,
		Example: examples(
			"mybox-cli ls",
			"mybox-cli ls /문서 --all --jq '.resources[] | {name, type, resourceId}'",
			"mybox-cli ls /사진 --sort modifiedAt,desc --count 20",
			"mybox-cli ls /문서 --format table",
		),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			folderID := ""
			if len(args) == 1 && mybox.CleanPath(args[0]) != "/" {
				it, err := c.ResolveFolder(ctx, args[0])
				if err != nil {
					return err
				}
				folderID = it.ID
			}
			if l.count == 0 && l.all {
				l.count = 1000
			}
			return a.printPages(ctx, &l, func(ctx context.Context, cursor string) (json.RawMessage, error) {
				_, raw, err := c.List(ctx, folderID, mybox.ListOptions{Sort: l.sort, Count: l.count, Cursor: cursor})
				return raw, err
			})
		},
	}
	cmd.Flags().StringVar(&l.sort, "sort", "", "정렬 '기준,순서'. 기준: name|createdAt|modifiedAt|accessedAt, 순서: asc|desc")
	l.register(cmd, "페이지 크기 (기본 100, 최대 1000)")
	return cmd
}

func (a *App) statCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stat <경로|ID>",
		Short: "파일/폴더 속성 조회",
		Long: `파일/폴더 속성을 조회한다. 폴더이면 fileCount, subFolderCount가 추가된다.
주의: 휴지통에 있는 항목도 조회된다. 이때 parentId는 휴지통 내부 폴더 ID다.

API: GET /v1/drive/resources/{resourceId}`,
		Example: examples(
			"mybox-cli stat /문서/회의록.pdf",
			"mybox-cli stat bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww --jq .size",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			id, err := c.ResolveID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			_, raw, err := c.Stat(cmd.Context(), id)
			if err != nil {
				return err
			}
			return a.p.Print(raw)
		},
	}
}

func (a *App) mkdirCmd() *cobra.Command {
	var parents bool
	var parent string
	cmd := &cobra.Command{
		Use:   "mkdir <경로>",
		Short: "폴더 생성",
		Long: `폴더를 만든다. 같은 이름이 있으면 409(CONFLICT) 오류다.
-p를 쓰면 중간 폴더도 만들고, 이미 있으면 오류 없이 그 폴더를 돌려준다.
--parent로 상위 폴더를 지정하면 인자는 폴더 이름이다.

API: POST /v1/drive/folders`,
		Example: examples(
			"mybox-cli mkdir /업무자료",
			"mybox-cli mkdir -p /업무자료/2026/11",
			"mybox-cli mkdir 보고서 --parent bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if parent != "" {
				if parents {
					return mybox.UsageError("-p와 --parent는 함께 쓸 수 없습니다")
				}
				pit, err := c.ResolveFolder(ctx, parent)
				if err != nil {
					return err
				}
				r, _, err := c.CreateFolder(ctx, args[0], pit.ID)
				if err != nil {
					return err
				}
				return a.p.Print(okResult("mkdir", "resourceId", r.ResourceId, "name", r.Name, "parentId", pit.ID, "created", true))
			}
			kind, p, err := mybox.ParseTarget(args[0])
			if err != nil {
				return err
			}
			if kind != mybox.TargetPath || p == "/" {
				return mybox.NewError(mybox.CodeInvalidTarget, mybox.ExitUsage, "mkdir 인자는 /로 시작하는 경로여야 합니다: "+args[0], "상위 폴더를 ID로 지정하려면 --parent를 쓰세요.")
			}
			if parents {
				it, created, err := c.MkdirAll(ctx, p)
				if err != nil {
					return err
				}
				return a.p.Print(okResult("mkdir", "resourceId", it.ID, "name", it.Name, "parentId", it.ParentID, "path", it.Path, "created", created))
			}
			dir, name := mybox.SplitParent(p)
			parentID := ""
			if dir != "/" {
				pit, err := c.ResolveFolder(ctx, dir)
				if err != nil {
					return err
				}
				parentID = pit.ID
			}
			r, _, err := c.CreateFolder(ctx, name, parentID)
			if err != nil {
				return err
			}
			return a.p.Print(okResult("mkdir", "resourceId", r.ResourceId, "name", r.Name, "path", p, "created", true))
		},
	}
	cmd.Flags().BoolVarP(&parents, "parents", "p", false, "중간 폴더도 만들고, 이미 있으면 그대로 사용")
	cmd.Flags().StringVar(&parent, "parent", "", "상위 폴더 (경로 또는 ID). 지정하면 인자는 폴더 이름")
	return cmd
}

func (a *App) cpCmd() *cobra.Command {
	var name string
	var overwrite bool
	cmd := &cobra.Command{
		Use:   "cp <원본 경로|ID> <대상 폴더 경로|ID>",
		Short: "파일/폴더 복사",
		Long: `파일/폴더를 대상 폴더에 복사한다. 대상 폴더는 꼭 지정해야 한다(루트는 /).
같은 이름이 있으면 409 오류다. --name으로 다른 이름을 주거나 --overwrite로 덮어쓴다.

API: POST /v1/drive/resources/{resourceId}/copy`,
		Example: examples(
			"mybox-cli cp /문서/회의록.pdf /백업",
			"mybox-cli cp /문서/회의록.pdf /문서 --name 회의록-사본.pdf",
		),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			src, err := c.ResolveID(ctx, args[0])
			if err != nil {
				return err
			}
			dst, err := c.ResolveFolder(ctx, args[1])
			if err != nil {
				return err
			}
			r, _, err := c.Copy(ctx, src, dst.ID, name, overwrite)
			if err != nil {
				return err
			}
			return a.p.Print(okResult("copy", "sourceId", src, "resourceId", r.ResourceId, "name", r.Name, "parentId", dst.ID))
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "복사본 이름 (확장자 포함)")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "같은 이름이 있으면 덮어씀")
	return cmd
}

func (a *App) mvCmd() *cobra.Command {
	var overwrite bool
	cmd := &cobra.Command{
		Use:   "mv <원본 경로|ID> <대상 폴더 경로|ID>",
		Short: "파일/폴더 이동",
		Long: `파일/폴더를 대상 폴더로 옮긴다. 이름을 바꾸려면 rename을 쓴다.

API: POST /v1/drive/resources/{resourceId}/move`,
		Example: examples(
			"mybox-cli mv /받은파일/보고서.pdf /문서/2026",
			"mybox-cli mv bnZfZHJpdmUwNDN8MjU1Nzg1MzIxMjU0NTJ8RHww / --overwrite",
		),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			src, err := c.ResolveID(ctx, args[0])
			if err != nil {
				return err
			}
			dst, err := c.ResolveFolder(ctx, args[1])
			if err != nil {
				return err
			}
			if err := c.Move(ctx, src, dst.ID, overwrite); err != nil {
				return err
			}
			return a.p.Print(okResult("move", "resourceId", src, "parentId", dst.ID))
		},
	}
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "같은 이름이 있으면 덮어씀")
	return cmd
}

func (a *App) renameCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <경로|ID> <새 이름>",
		Short: "파일/폴더 이름 변경",
		Long: `이름을 바꾼다. resourceId는 바뀌지 않는다. 확장자를 유지하려면 새 이름에 확장자까지 쓴다.

API: POST /v1/drive/resources/{resourceId}/rename`,
		Example: examples("mybox-cli rename /문서/draft.pdf final.pdf"),
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			id, err := c.ResolveID(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			raw, err := c.Rename(cmd.Context(), id, args[1])
			if err != nil {
				return err
			}
			return a.p.Print(mergeJSON(raw, map[string]any{"ok": true, "action": "rename", "resourceId": id}))
		},
	}
}

func (a *App) rmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <경로|ID>...",
		Short: "파일/폴더를 휴지통으로 이동",
		Long: `파일/폴더를 휴지통으로 옮긴다. 'mybox-cli trash restore'로 되돌릴 수 있다.
대상이 여러 개이면 항목별 결과를 results에 담는다. 하나라도 실패하면 첫 실패의 종료 코드를 돌려준다.

API: DELETE /v1/drive/resources/{resourceId}`,
		Example: examples(
			"mybox-cli rm /임시/a.txt /임시/b.txt",
			"mybox-cli rm /임시 --dry-run",
		),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			return a.forEach(cmd.Context(), "delete", args, func(ctx context.Context, arg string) (string, error) {
				id, err := c.ResolveID(ctx, arg)
				if err != nil {
					return "", err
				}
				return id, c.Delete(ctx, id)
			})
		},
	}
}

func (a *App) favCmd(on bool) *cobra.Command {
	use, short, api, action := "fav <경로|ID>...", "즐겨찾기 표시", "POST /v1/drive/resources/{resourceId}/favorite", "favorite"
	if !on {
		use, short, api, action = "unfav <경로|ID>...", "즐겨찾기 해제", "POST /v1/drive/resources/{resourceId}/unfavorite", "unfavorite"
	}
	return &cobra.Command{
		Use:     use,
		Short:   short,
		Long:    short + "한다. 이미 같은 상태여도 성공이다.\n\nAPI: " + api,
		Example: examples("mybox-cli " + use[:len(use)-len(" <경로|ID>...")] + " /문서/회의록.pdf"),
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.Client()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				id, err := c.ResolveID(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				raw, err := c.SetFavorite(cmd.Context(), id, on)
				if err != nil {
					return err
				}
				return a.p.Print(raw)
			}
			return a.forEach(cmd.Context(), action, args, func(ctx context.Context, arg string) (string, error) {
				id, err := c.ResolveID(ctx, arg)
				if err != nil {
					return "", err
				}
				_, err = c.SetFavorite(ctx, id, on)
				return id, err
			})
		},
	}
}

// forEach는 대상마다 작업을 실행하고 항목별 결과를 출력한다.
func (a *App) forEach(ctx context.Context, action string, args []string, fn func(context.Context, string) (string, error)) error {
	type result struct {
		Target     string       `json:"target"`
		ResourceID string       `json:"resourceId,omitempty"`
		OK         bool         `json:"ok"`
		Error      *mybox.Error `json:"error,omitempty"`
	}
	results := make([]result, 0, len(args))
	var firstErr *mybox.Error
	for _, arg := range args {
		id, err := fn(ctx, arg)
		r := result{Target: arg, ResourceID: id, OK: err == nil}
		if err != nil {
			if errors.Is(err, mybox.ErrDryRun) {
				continue
			}
			if errors.Is(err, context.Canceled) {
				return err
			}
			r.Error = mybox.AsError(err)
			if firstErr == nil {
				firstErr = r.Error
			}
		}
		results = append(results, r)
	}
	if a.dryRun {
		return nil
	}
	if err := a.p.Print(map[string]any{"ok": firstErr == nil, "action": action, "results": results}); err != nil {
		return err
	}
	if firstErr != nil {
		// 항목별 결과는 stdout에, 첫 오류는 stderr에 출력되고 그 종료 코드로 끝난다.
		return firstErr
	}
	return nil
}
