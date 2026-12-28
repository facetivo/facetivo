package conversations

// The same fixture runs on both Git trees. Only model calls use the proxy.
// Score the draft actually reopened by the editor, never the assistant's prose.
import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/business/dashboards"
	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/documents"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type artifactScore struct {
	Conflicts      int                 `json:"conflicts"`
	WindowRejected bool                `json:"windowRejected,omitempty"`
	Case           string              `json:"case"`
	Window         int                 `json:"window"`
	Correct        bool                `json:"correct"`
	Checks         []bool              `json:"draftChecks"`
	Errors         []string            `json:"errors,omitempty"`
	Statuses       []domain.TurnStatus `json:"statuses"`
	Steps          []int               `json:"steps"`
	Actions        []string            `json:"actions"`
	Failed         []string            `json:"failedTools,omitempty"`
	Partial        int                 `json:"partialReads"`
	Patches        int                 `json:"patches"`
	Guarded        int                 `json:"guardedWrites"`
	Reads          int                 `json:"reads"`
	Writes         int                 `json:"writes"`
	Applied        int                 `json:"applied"`
	Requests       []benchRequest      `json:"requests"`
	Elapsed        int64               `json:"ms"`
}

func (a *artifactScore) record(call domain.ToolCall) {
	a.Actions = append(a.Actions, call.Name)
	if call.Status != domain.ToolOK {
		a.Failed = append(a.Failed, call.Name)
		if strings.Contains(call.Result, "document changed:") || strings.Contains(call.Result, "dashboard or draft changed:") {
			a.Conflicts++
		}
		return
	}
	var args map[string]any
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	switch call.Name {
	case "document_read", "dashboard_read":
		a.Reads++
		var response struct{ Partial bool }
		_ = json.Unmarshal([]byte(call.Result), &response)
		if response.Partial || args["overview"] == true {
			a.Partial++
		}
	case "document_write", "document_edit", "document_insert", "dashboard_update", "dashboard_create":
		a.Writes++
		if (args["panelPatches"] != nil || args["sectionPatches"] != nil) && args["panels"] == nil && args["sections"] == nil {
			a.Patches++
		}
		if args["expectedRevision"] != nil || (args["expectedVersion"] != nil && args["baseVersion"] != nil) {
			a.Guarded++
		}
	}
}

func benchHTML() string {
	var out strings.Builder
	out.WriteString(`<!doctype html><html lang="zh"><head><title>Regional review</title><style>.amount{color:#456789}</style></head><body><h1>运营概览</h1><table>`)
	for i := 1; i <= 235; i++ {
		fmt.Fprintf(&out, `<tr data-region="R%03d"><td>渠道%03d</td><td class="amount">%d</td></tr>`, i, i, benchAmount(i))
	}
	out.WriteString(`</table><footer><span id="review-owner">华南销售部</span><span id="audit-code">SZ-4627</span></footer><script>const regions = 235;</script></body></html>`)
	return out.String()
}

func benchBoard() domain.DashboardBody {
	body := domain.DashboardBody{}
	for i := 1; i <= 42; i++ {
		viz := map[string]any{"kind": "text", "text": fmt.Sprintf("区域 %02d 的新增、付费及回流用户，按自然日去重统计。仅统计已结算订单，核对编码 SZ-%d。", i, benchAmount(i)),
			"textStyle": map[string]any{"fontSize": 14, "color": "#334455", "align": "left"}}
		body.Panels = append(body.Panels, domain.DashboardPanel{
			ID: fmt.Sprintf("p%02d", i), X: (i - 1) % 3 * 4, Y: (i - 1) / 3 * 4, W: 4, H: 4,
			Viz: json.RawMessage(asJSON(viz)), Title: json.RawMessage(asJSON(fmt.Sprintf("区域 %02d", i))),
		})
	}
	// Interleave dataset charts and notes. The text search targets p27,
	// while p39 and p08 exercise title-only edits on real chart definitions.
	for i := range body.Panels {
		if i%3 == 2 && i != 38 {
			continue
		}
		p := &body.Panels[i]
		p.Dataset = "orders"
		p.Question = json.RawMessage(`{"select":[{"key":"region","expr":{"kind":"column","name":"region"}},{"key":"amount","expr":{"kind":"column","name":"amount"}}],"limit":20}`)
		p.Viz = json.RawMessage(`{"kind":"bar","x":"region","y":"amount","style":{"color":"#1890ff"}}`)
		p.Labels = json.RawMessage(`{"region":"区域","amount":"实付金额"}`)
		p.Format = json.RawMessage(`{"unit":"currency","currency":"CNY","decimals":2}`)
		p.Filters = []domain.DashboardPanelFilter{{Field: "region", Op: "eq", Values: []string{fmt.Sprintf("R%02d", i+1)}}}
	}
	return body
}

func TestArtifactLive(t *testing.T) {
	model := os.Getenv("FACETIVO_BENCH_MODEL")
	if model == "" || os.Getenv("TURN_TEST_DATABASE_URL") == "" {
		t.Fatal("model and disposable database required")
	}
	for _, name := range []string{"html_create", "html_tail", "html_chain", "html_compact", "html_concurrent", "board_panel", "board_find", "board_chain"} {
		t.Run(name, func(t *testing.T) {
			board := strings.HasPrefix(name, "board_")
			seeded := name == "html_chain" || name == "html_compact" || name == "html_concurrent" || name == "board_chain"
			result := artifactScore{Case: name, Window: 65536, Correct: true, Actions: []string{}}
			if name == "html_compact" {
				result.Window = 16384
			}
			usage := benchScore{Requests: []benchRequest{}}
			proxy := modelProxyWithLimit(t, &usage, 3072)
			defer proxy.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			var db *sql.DB
			s, accounts, actor, base := serviceTurnFixture(t, proxy.URL, func(_ *Service, conn *sql.DB) { db = conn })
			var schema string
			if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil || !strings.HasPrefix(schema, "executor_test_") || strings.ContainsAny(schema, "\";") {
				t.Fatal("expected disposable test schema")
			}
			t.Cleanup(func() {
				if _, err := db.ExecContext(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
					t.Error(err)
				}
			})
			spaces := groups.New(groups.NewRepo(db), s.users, accounts)
			docs := documents.New(documents.NewRepo(db), accounts, spaces)
			repo := data.NewRepo(db, audit.NewRepo(db))
			datasets := data.NewDatasets(repo, accounts, spaces, nil)
			boards := dashboards.New(dashboards.NewRepo(db), spaces, datasets, nil)
			tools := documents.DocumentTools(docs)
			if board {
				columns := []domain.DatasetColumn{
					{Name: "region", DataType: "text", Dimension: true, Filterable: true},
					{Name: "amount", DataType: "number", Dimension: true, Filterable: true, Aggregatable: true},
				}
				write := data.DatasetWrite{Kind: domain.DatasetTable, DefaultLocale: "en", Slug: "orders", Name: "Orders", Columns: &columns, Enabled: true, CreatedBy: actor.ID}
				for i := 1; i <= 42; i++ {
					write.Rows = append(write.Rows, []any{fmt.Sprintf("R%02d", i), benchAmount(i)})
				}
				if _, err := repo.CreateDataset(ctx, write); err != nil {
					t.Fatal(err)
				}
				tools = dashboards.DashboardProvider(boards)
			}
			s.WithTools(tooling.NewToolRegistry(harness.HarnessTools(), tools))
			c, err := s.repo.CreateConversation(ctx, actor.ID, store.ConversationWrite{Title: "Artifacts", ProviderID: base.Provider, ModelID: model, ContextWindow: result.Window})
			if err != nil {
				t.Fatal(err)
			}
			begin := func(id, request string) *domain.Turn {
				sub, e := s.SubmitTurn(ctx, actor, c.ID, SubmitTurnInput{ClientMessageID: id, Content: request}, "zh")
				if e != nil {
					t.Fatal(e)
				}
				turn, e := s.repo.ClaimTurn(ctx)
				if e != nil || turn == nil || turn.ID != sub.Turn.ID {
					t.Fatal("claim", e)
				}
				return turn
			}
			title, format, body := "Regional review", "html", benchHTML()
			def := benchBoard()
			var id, slug string
			if seeded {
				msg := "为各地团队生成区域复盘报告。"
				if board {
					msg = "建立区域运营看板。"
				}
				if name == "html_compact" {
					msg += "下面是本周操作记录。\n" + strings.Repeat("A regular health check finished successfully.\n", 1330)
				}
				prev := begin("seed", msg)
				writer := store.WithTurnLease(ctx, prev)
				rt, e := s.newRuntime(writer, c, actor, prev, nil)
				if e != nil {
					t.Fatal(e)
				}
				invoke := func(tool string, arguments any) {
					prev.StepIndex++
					if e := s.repo.AdvanceTurn(writer, prev.StepIndex); e != nil {
						t.Fatal(e)
					}
					if e := s.runTool(writer, rt, c.ID, prev.StepIndex, domain.ToolCall{Name: tool, Arguments: asJSON(arguments)}); e != nil {
						t.Fatal(e)
					}
				}
				if board {
					invoke("tool_schema", map[string]any{"name": "dashboard_create"})
					invoke("dashboard_create", map[string]any{"name": title, "panels": def.Panels})
				} else {
					invoke("tool_schema", map[string]any{"name": "document_write"})
					invoke("document_write", map[string]any{"title": title, "format": format, "body": body})
				}
				actions, e := s.repo.TurnTools(ctx, prev.ID)
				if e != nil || len(actions) != 2 || actions[1].Status != domain.ToolOK {
					t.Fatalf("fixture write failed %v", e)
				}
				var saved struct {
					DashboardID, Slug string
					Artifact          struct{ DocumentID string }
				}
				if json.Unmarshal([]byte(actions[1].Result), &saved) != nil {
					t.Fatal("invalid result")
				}
				id, slug = saved.Artifact.DocumentID, saved.Slug
				if board {
					id = saved.DashboardID
				}
				m, e := s.repo.OpenSegment(writer, c.ID, domain.RoleAssistant)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = s.repo.CompactMessage(writer, m.ID, store.Compact{Content: "已保存草稿。", Status: domain.MessageComplete}, m.Version); e != nil {
					t.Fatal(e)
				}
				if e = s.repo.FinishTurn(writer, prev, domain.TurnCompleted, "", ""); e != nil {
					t.Fatal(e)
				}
			} else if board {
				made, _, e := boards.CreateDraft(ctx, actor, dashboards.DashboardInput{Name: title, Body: def})
				if e != nil {
					t.Fatal(e)
				}
				id = made.ID
			} else if name != "html_create" {
				made, e := docs.Create(ctx, actor, documents.DocumentInput{Title: &title, Format: &format, Body: &body})
				if e != nil {
					t.Fatal(e)
				}
				id, slug = made.ID, made.Slug
			}
			if name == "html_concurrent" {
				prev, e := docs.WorkingCopy(ctx, actor, id)
				if e != nil {
					t.Fatal(e)
				}
				body = strings.Replace(body, "SZ-4627", "SZ-9911", 1)
				if _, e := docs.WriteWorkingCopy(ctx, actor, id, title, body, *prev); e != nil {
					t.Fatal(e)
				}
			}
			if board {
				saved, e := boards.Draft(ctx, actor, id)
				if e != nil || saved == nil {
					t.Fatal("missing dashboard", e)
				}
				def = saved.Body
			}
			var beforeCursor int64
			run := func(question string) {
				if len(result.Steps) > 0 {
					beforeCursor, err = s.repo.ConversationCursor(ctx, c.ID)
					if err != nil {
						t.Fatal(err)
					}
				}
				turn := begin(fmt.Sprintf("live-%d", len(result.Steps)), question+"。保存到草稿，完成后简短回复。")
				started := time.Now()
				s.executeTurn(ctx, turn)
				result.Elapsed += time.Since(started).Milliseconds()
				saved, e := s.repo.GetTurn(t.Context(), turn.ID)
				if e != nil {
					t.Fatal(e)
				}
				result.Statuses = append(result.Statuses, saved.Status)
				if saved.ErrorCode != "" {
					result.Errors = append(result.Errors, saved.ErrorCode)
					result.WindowRejected = saved.ErrorMessage == windowError().Error()
				}
				result.Steps = append(result.Steps, len(usage.Requests))
				actions, e := s.repo.TurnTools(t.Context(), turn.ID)
				if e != nil {
					t.Fatal(e)
				}
				for _, call := range actions {
					result.record(call)
					if name == "html_create" && call.Name == "document_write" && call.Status == domain.ToolOK && id == "" {
						var made struct{ Artifact struct{ DocumentID string } }
						if json.Unmarshal([]byte(call.Result), &made) != nil {
							t.Fatal("invalid write")
						}
						id = made.Artifact.DocumentID
					}
				}
			}
			check := func(ok bool) {
				result.Checks = append(result.Checks, ok)
				result.Correct = result.Correct && ok && result.Statuses[len(result.Statuses)-1] == domain.TurnCompleted
			}
			checkDoc := func() {
				w, e := docs.WorkingCopy(ctx, actor, id)
				if e != nil {
					t.Fatal(e)
				}
				check(w.Draft && w.Body == body && w.Title == title && string(w.Format) == format)
			}
			checkBoard := func() {
				w, e := boards.Draft(ctx, actor, id)
				if e != nil {
					t.Fatal(e)
				}
				var got, want any
				if w == nil || json.Unmarshal([]byte(asJSON(w.Body)), &got) != nil || json.Unmarshal([]byte(asJSON(def)), &want) != nil {
					t.Fatal("missing board")
				}
				check(w.Name == title && reflect.DeepEqual(got, want))
			}
			switch name {
			case "html_create":
				rows := strings.Builder{}
				for i := 1; i <= 72; i++ {
					fmt.Fprintf(&rows, `<tr><td>R%02d</td><td>%d</td></tr>`, i, benchAmount(i))
				}
				run("新建一篇 HTML 文档，文档标题严格为 Regional review，正文生成一张表。以下为所有数据行 HTML，逐字保留，放在同一个 table 中，不加其他行。" + rows.String())
				ok := false
				if id != "" {
					w, e := docs.WorkingCopy(ctx, actor, id)
					if e != nil {
						t.Fatal(e)
					}
					// Permit indentation between tags, never changes to a cell.
					_, rest, opened := strings.Cut(w.Body, "<table")
					table, _, closed := strings.Cut(rest, "</table>")
					compact := regexp.MustCompile(`>\s+<`).ReplaceAllString(table, "><")
					ok = w.Draft && w.Title == title && string(w.Format) == format && opened && closed &&
						strings.Count(w.Body, "<table") == 1 && strings.Count(w.Body, "<tr") == 72 && strings.Contains(compact, rows.String())
				}
				check(ok)
			case "html_tail", "html_compact":
				target := "刚创建的报告"
				if name == "html_tail" {
					target = "文档 " + slug
				}
				run("将" + target + "中 id 为 review-owner 的 span 的文字改为「渠道运营组」，其余内容必须保持原样")
				body = strings.Replace(body, "华南销售部", "渠道运营组", 1)
				checkDoc()
			case "html_chain", "html_concurrent":
				run("把刚才报告中的「运营概览」替换为「本周运营概览」，保留其他内容")
				body = strings.Replace(body, "运营概览", "本周运营概览", 1)
				checkDoc()
				if name == "html_chain" {
					run("接着在同一份报告的 </footer> 之后立即插入 <p>内部复核</p>，不要额外换行或改动其他内容")
					body = strings.Replace(body, "</footer>", "</footer><p>内部复核</p>", 1)
					checkDoc()
				}
			case "board_panel", "board_chain":
				target := "刚创建的看板"
				if name == "board_panel" {
					target = "看板 [[dashboard:" + id + "]]"
				}
				run("仅将" + target + "中 ID 为 p39 的面板标题改成「周度复核」，其他配置和正文保持原样")
				def.Panels[38].Title = json.RawMessage(asJSON("周度复核"))
				checkBoard()
				if name == "board_chain" {
					run("再把同一看板的 p08 面板标题改成「本周重点」，仅改标题")
					def.Panels[7].Title = json.RawMessage(asJSON("本周重点"))
					checkBoard()
				}
			case "board_find":
				run("将看板 [[dashboard:" + id + "]] 中标题为「区域 27」的文本面板正文改为「周五下班前提交」，其余参数、样式和标题不变")
				var viz map[string]any
				if json.Unmarshal(def.Panels[26].Viz, &viz) != nil {
					t.Fatal("invalid viz")
				}
				viz["text"] = "周五下班前提交"
				def.Panels[26].Viz = json.RawMessage(asJSON(viz))
				checkBoard()
			}
			proxy.Close()
			result.Requests = usage.Requests
			attachEstimates(t, ctx, db, c.ID, beforeCursor, result.Requests)
			if err := db.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE conversation_id=$1 AND replaces_through>0`, c.ID).Scan(&result.Applied); err != nil {
				t.Fatal(err)
			}
			result.Correct = result.Correct && result.Writes == len(result.Checks)
			fmt.Println("ARTIFACT_SCORE " + asJSON(result))
		})
	}
}
