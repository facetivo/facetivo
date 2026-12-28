package conversations

// Loaded with go test -overlay by test/contextbench/run.py. Keep this test
// compatible with both revisions. It must use the real executor and wire.
import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/data/sources"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/promquery"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type benchScore struct {
	FailedTools     []string       `json:"failedTools,omitempty"`
	RepeatedSchemas int            `json:"repeatedSchemas,omitempty"`
	FirstAnswer     string         `json:"firstAnswer,omitempty"`
	FirstExpected   int            `json:"firstExpected,omitempty"`
	FirstSteps      int            `json:"firstSteps,omitempty"`
	Case            string         `json:"case"`
	Window          int            `json:"window"`
	Correct         bool           `json:"correct"`
	Status          string         `json:"status"`
	Expected        int            `json:"expected"`
	Answer          string         `json:"answer"`
	Requests        []benchRequest `json:"requests"`
	Readbacks       int            `json:"readbacks"`
	Requeries       int            `json:"requeries"`
	Applied         int            `json:"applied"`
	Completion      int            `json:"completion"`
	Cached          int            `json:"cached"`
	SummaryCalls    int            `json:"summaryCalls"`
	Actions         []string       `json:"actions"`
	Elapsed         int64          `json:"ms"`
}

const messageReaderTool = "context_read_message"

func (s *benchScore) record(call domain.ToolCall) {
	s.Actions = append(s.Actions, call.Name)
	if call.Status != domain.ToolOK {
		s.FailedTools = append(s.FailedTools, call.Name)
	}
	if call.Name == "tool_schema" && call.Status == domain.ToolOK {
		var arg struct {
			Name string `json:"name"`
		}
		if json.Unmarshal([]byte(call.Arguments), &arg) == nil && arg.Name == messageReaderTool {
			s.RepeatedSchemas++
		}
	}
	if call.Name == messageReaderTool && call.Status == domain.ToolOK {
		s.Readbacks++
	}
}

type benchRequest struct {
	Prompt   int  `json:"prompt"`
	Output   int  `json:"output"`
	Estimate int  `json:"estimate,omitempty"`
	Summary  bool `json:"summary,omitempty"`
}

func attachEstimates(t *testing.T, ctx context.Context, db *sql.DB, conversationID string, beforeCursor int64, requests []benchRequest) {
	t.Helper()
	// Skip the end-of-turn UI refresh between the two live turns.
	rows, e := db.QueryContext(ctx, `WITH usage AS (
                SELECT cursor,(data->'context'->>'used')::int AS estimate
                FROM conversation_events WHERE conversation_id=$1 AND data->>'type'='context.upsert'
                AND data->'context'->>'estimated'='true'
            ) SELECT estimate FROM usage WHERE cursor IS DISTINCT FROM
              (SELECT max(cursor) FROM usage WHERE cursor<=$2) ORDER BY cursor`, conversationID, beforeCursor)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	for i, req := range requests {
		if req.Summary {
			continue
		}
		if rows.Next() {
			if e := rows.Scan(&requests[i].Estimate); e != nil {
				t.Fatal(e)
			}
		}
	}
	if e := rows.Err(); e != nil {
		t.Fatal(e)
	}
}

// The proxy fixes decoding settings, limits runaway loops, and never invents a reply.
func modelProxy(t *testing.T, scores *benchScore) *httptest.Server {
	return modelProxyWithLimit(t, scores, 1024)
}

func modelProxyWithLimit(t *testing.T, scores *benchScore, limit int) *httptest.Server {
	endpoint, err := url.Parse(os.Getenv("FACETIVO_BENCH_URL"))
	if err != nil || endpoint.Host == "" {
		t.Fatal("set FACETIVO_BENCH_URL to a vLLM /v1 endpoint")
	}
	var steps atomic.Int64
	var mu sync.Mutex
	endpoint.Path = strings.TrimSuffix(endpoint.Path, "/") + "/chat/completions"
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if steps.Add(1) > 14 {
			http.Error(w, "benchmark step limit", 429)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		body["seed"] = 42
		body["temperature"] = 0
		body["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
		if budget, ok := body["max_tokens"].(float64); !ok || budget > float64(limit) {
			body["max_tokens"] = limit
		}
		b, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint.String(), bytes.NewReader(b))
		if err != nil {
			t.Error(err)
			http.Error(w, "invalid request", 500)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if k := os.Getenv("FACETIVO_BENCH_KEY"); k != "" {
			req.Header.Set("Authorization", "Bearer "+k)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			http.Error(w, "endpoint unavailable", 502)
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Errorf("vLLM returned %d", res.StatusCode)
			http.Error(w, "model request failed", res.StatusCode)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		var data struct {
			Usage *struct {
				Prompt     int `json:"prompt_tokens"`
				Completion int `json:"completion_tokens"`
				Details    struct {
					Cached int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
			} `json:"usage"`
		}
		stream := bufio.NewReader(res.Body)
		for {
			line, e := stream.ReadBytes('\n')
			if bytes.HasPrefix(line, []byte("data:")) && bytes.Contains(line, []byte(`"usage"`)) {
				data.Usage = nil
				if json.Unmarshal(bytes.TrimSpace(line[5:]), &data) == nil && data.Usage != nil && data.Usage.Prompt > 0 {
					mu.Lock()
					// Count the wire cost even if a generated summary is discarded.
					summary := body["tools"] == nil
					if summary {
						scores.SummaryCalls++
					}
					scores.Requests = append(scores.Requests, benchRequest{Prompt: data.Usage.Prompt, Output: data.Usage.Completion, Summary: summary})
					scores.Completion += data.Usage.Completion
					scores.Cached += data.Usage.Details.Cached
					mu.Unlock()
				}
			}
			if len(line) > 0 {
				if _, writeErr := w.Write(line); writeErr != nil {
					return
				}
				w.(http.Flusher).Flush()
			}
			if e != nil {
				if e != io.EOF {
					t.Error(e)
				}
				return
			}
		}
	}))
}

func benchMetrics() any {
	var series []promquery.Series
	for j := 0; j < 4; j++ {
		s := promquery.Series{Labels: map[string]string{"instance": fmt.Sprintf("node-%d", j)}}
		for i := 0; i < 250; i++ {
			v := 100 + ((17*j + 39*i) % 600)
			if i == 69 && j == 2 {
				v = 97531
			}
			s.Samples = append(s.Samples, promquery.Sample{Time: float64(1798140000 + i*60), Value: strconv.Itoa(v)})
		}
		series = append(series, s)
	}
	return map[string]any{"name": "monitor", "type": "matrix", "series": series}
}

func benchAmount(i int) int { return (7919*i+11231)%93241 + 1000 }

func TestContextLive(t *testing.T) {
	model := os.Getenv("FACETIVO_BENCH_MODEL")
	if model == "" || os.Getenv("TURN_TEST_DATABASE_URL") == "" {
		t.Fatal("model and disposable database are required")
	}
	var sum int
	for i := 11; i <= 27; i++ {
		sum += benchAmount(i)
	}
	var byChannel, visitors [20]int
	for i := 101; i <= 480; i++ {
		byChannel[(i-1)%20] += benchAmount(i)
		visitors[(i-1)%20] += 6000 + i*771%9000
	}
	var highest, mostVisitors int
	for i := range byChannel {
		highest = max(highest, byChannel[i])
		mostVisitors = max(mostVisitors, visitors[i])
	}
	for _, tc := range []struct {
		name         string
		window, rows int
		ask          string
		want         int
	}{
		{"local_sum", 32768, 0, "请用 dataset 工具查询 sales 数据集，rid 从 11 到 27（含两端）的 amount 总和是多少？", sum},
		{"agent", 32768, 0, "请用 dataset 工具查询 sales 数据集，rid 从 11 到 27（含两端）的 amount 总和是多少？", sum},
		{"followup", 32768, 0, "保持上次的 rid 范围和分组方式，换成访客数 visitors 求和。数值最高的一组有多少访客？", mostVisitors},
		{"table", 65536, 1000, "读取本次已返回的查询结果，第一行的 amount 是多少？", benchAmount(1)},
		{"large", 32768, 5000, "本次查询结果按 rid 从 1 起连续升序排列。仅根据这个结果，读取第 4377 行（从 1 开始）的 amount。不要重跑 SQL。", benchAmount(4377)},
		{"history", 65536, 1000, "请从上次查询的原始结果读取第 777 行（从 1 开始）的 amount。不要重新执行查询。", benchAmount(777)},
		{"compare", 65536, 1000, "根据前后两份已返回的结果，哪个数据集第一行的 amount 更高？仅回复较高的 amount 整数。", benchAmount(1) + 500},
		{"monitor", 32768, 0, "已返回四条监控序列。node-2 的采样值中最大值是多少？", 97531},
		{"near", 16384, 0, "本次分析约定的告警阈值是多少？", 81743},
		{"recall", 16384, 1000, "上次查询返回的第 777 行（从 1 开始）中，amount 是多少？不要重新执行查询。", benchAmount(777)},
		{"compact", 16384, 0, "本次分析约定的告警阈值是多少？", 81743},
		{"correction", 16384, 0, "按最后一次更正，本次分析的告警阈值是多少？", 42967},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := benchScore{Case: tc.name, Window: tc.window, Expected: tc.want, Actions: []string{}}
			proxy := modelProxy(t, &result)
			defer proxy.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			var db *sql.DB
			s, accounts, actor, base := serviceTurnFixture(t, proxy.URL, func(_ *Service, c *sql.DB) { db = c })
			repo := data.NewRepo(db, audit.NewRepo(db))
			spaces := groups.New(groups.NewRepo(db), s.users, accounts)
			var schema string
			if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil || !strings.HasPrefix(schema, "executor_test_") || strings.ContainsAny(schema, "\";") {
				t.Fatal("expected a disposable test schema")
			}
			t.Cleanup(func() {
				if _, err := db.ExecContext(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
					t.Error(err)
				}
			})
			key := make([]byte, 32)
			if _, err := rand.Read(key); err != nil {
				t.Fatal(err)
			}
			cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString(key))
			if err != nil {
				t.Fatal(err)
			}
			pool := datasource.NewPool(time.Minute, 2)
			defer pool.Close()
			src := sources.NewSources(sources.NewRepo(db, audit.NewRepo(db)), accounts, spaces, cipher, pool)
			datasets := data.NewDatasets(repo, accounts, spaces, src)
			columns := []domain.DatasetColumn{}
			for _, name := range []string{"rid", "day", "channel", "visitors", "paid_users", "amount"} {
				numeric := name != "day" && name != "channel"
				kind := "text"
				if numeric {
					kind = "number"
				}
				columns = append(columns, domain.DatasetColumn{Name: name, DataType: kind, Dimension: true, Filterable: true, Aggregatable: numeric})
			}
			write := data.DatasetWrite{Kind: domain.DatasetTable, DefaultLocale: "en", Slug: "sales", Name: "Sales", Columns: &columns, Enabled: true, CreatedBy: actor.ID}
			if tc.name == "local_sum" {
				for i := 1; i <= 5000; i++ {
					write.Rows = append(write.Rows, []any{i, time.Date(2026, 1, 1+(i-1)/20, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), fmt.Sprintf("渠道%02d", (i-1)%20), 6000 + i*771%9000, 110 + i*157%800, benchAmount(i)})
				}
			} else if tc.rows > 0 || tc.name == "agent" || tc.name == "followup" {
				conn, e := url.Parse(os.Getenv("TURN_TEST_DATABASE_URL"))
				if e != nil {
					t.Fatal(e)
				}
				port, _ := strconv.Atoi(conn.Port())
				if port == 0 {
					port = 5432
				}
				pw, _ := conn.User.Password()
				source, e := src.Create(ctx, actor, sources.CreateDataSourceInput{Slug: "fixture", Name: "Bench", Engine: "postgresql", Host: conn.Hostname(), Port: port, Database: strings.TrimPrefix(conn.Path, "/"), Username: conn.User.Username(), Password: pw})
				if e != nil {
					t.Fatal(e)
				}
				write.Schema = schema
				if _, e = db.ExecContext(ctx, `CREATE TABLE sales AS SELECT i AS rid,(date '2026-01-01'+(i-1)/20)::text as day,'渠道'||lpad(((i-1)%20)::text,2,'0') AS channel,6000+i*771%9000 AS visitors,110+i*157%800 AS paid_users,(7919*i+11231)%93241+1000 AS amount FROM generate_series(1,5000) AS i`); e != nil {
					t.Fatal(e)
				}
				write.Kind, write.DataSourceID, write.Table = domain.DatasetPhysical, source.ID, "sales"
				if tc.name == "compare" {
					if _, e = db.ExecContext(ctx, `CREATE TABLE other AS SELECT rid,day,channel,visitors,paid_users,amount+500 AS amount FROM sales`); e != nil {
						t.Fatal(e)
					}
					other := write
					other.Slug, other.Name, other.Table = "other", "Other", "other"
					if _, e = repo.CreateDataset(ctx, other); e != nil {
						t.Fatal(e)
					}
				}
			}
			if write.Kind == domain.DatasetPhysical || len(write.Rows) > 0 {
				if _, err := repo.CreateDataset(ctx, write); err != nil {
					t.Fatal(err)
				}
			}
			metrics := tooling.Define("prometheus_query", "Query monitoring samples.", func(context.Context, struct{}) (any, error) { return benchMetrics(), nil })
			s.WithTools(tooling.NewToolRegistry(harness.HarnessTools(), data.DatasetTools(datasets), tooling.ProviderOf("prometheus", "", metrics)))
			allowed := []string{"dataset_list", "dataset_describe", "dataset_ask"}
			if tc.name == "monitor" {
				allowed = []string{"prometheus_query"}
			}
			c, err := s.repo.CreateConversation(ctx, actor.ID, store.ConversationWrite{Title: "Context test", ProviderID: base.Provider, ModelID: model, ContextWindow: tc.window, Tools: allowed})
			if err != nil {
				t.Fatal(err)
			}
			begin := func(id, question string) *domain.Turn {
				submitted, e := s.SubmitTurn(ctx, actor, c.ID, SubmitTurnInput{ClientMessageID: id, Content: question}, "zh")
				if e != nil {
					t.Fatal(e)
				}
				turn, e := s.repo.ClaimTurn(ctx)
				if e != nil || turn == nil || turn.ID != submitted.Turn.ID {
					t.Fatalf("claim: %v", e)
				}
				return turn
			}
			seed := func(turn *domain.Turn) {
				writer := store.WithTurnLease(ctx, turn)
				rt, e := s.newRuntime(writer, c, actor, turn, nil)
				if e != nil {
					t.Fatal(e)
				}
				invoke := func(name, args string) {
					turn.StepIndex++
					if e := s.repo.AdvanceTurn(writer, turn.StepIndex); e != nil {
						t.Fatal(e)
					}
					if e := s.runTool(writer, rt, c.ID, turn.StepIndex, domain.ToolCall{Name: name, Arguments: args}); e != nil {
						t.Fatal(e)
					}
				}
				if tc.rows > 0 {
					invoke("tool_schema", `{"name":"dataset_describe"}`)
					invoke("dataset_describe", `{"dataset":"sales"}`)
					invoke("tool_schema", `{"name":"dataset_ask"}`)
					invoke("dataset_ask", fmt.Sprintf(`{"sql":"SELECT rid, day, channel, visitors, paid_users, amount FROM sales ORDER BY rid LIMIT %d"}`, tc.rows))
					if tc.name == "compare" {
						invoke("dataset_describe", `{"dataset":"other"}`)
						invoke("dataset_ask", fmt.Sprintf(`{"sql":"SELECT rid, day, channel, visitors, paid_users, amount FROM other ORDER BY rid LIMIT %d"}`, tc.rows))
					}
				} else if tc.name == "monitor" {
					invoke("tool_schema", `{"name":"prometheus_query"}`)
					invoke("prometheus_query", "{}")
				}
				calls, e := s.repo.TurnTools(ctx, turn.ID)
				if e != nil {
					t.Fatal(e)
				}
				for _, call := range calls {
					if call.Status != domain.ToolOK {
						t.Fatalf("fixture %s: %.300s", call.Name, call.Result)
					}
					if call.Name == "dataset_ask" {
						var result domain.QueryResult
						if json.Unmarshal([]byte(call.Result), &result) != nil || len(result.Rows) != tc.rows {
							t.Fatalf("expected %d rows", tc.rows)
						}
					}
				}
			}
			previous := tc.name == "history" || tc.name == "recall" || tc.name == "compact" || tc.name == "near" || tc.name == "correction"
			if previous {
				question := "请按 rid 升序提取 sales 数据集前 1000 行备用。"
				if tc.name == "correction" {
					// A different log line at every position. The last line
					// supersedes the earlier number and must survive a cut.
					var logs strings.Builder
					logs.WriteString("本次告警阈值暂定为 39158。以下为任务执行记录。\n")
					for i := 0; i < 1060; i++ {
						fmt.Fprintf(&logs, "job %04d returned OK.\n", i)
					}
					logs.WriteString("更正，告警阈值最终定为 42967。")
					question = logs.String()
				} else if tc.name != "history" {
					length := 1300
					if tc.name == "near" {
						length = 835
					}
					if tc.name == "recall" {
						length = 1110
					} else {
						question = "约定测试中所有告警阈值均为 81743。"
					}
					question += "下面是历史测试记录。\n" + strings.Repeat("A regular health check finished successfully.\n", length)
				}
				prev := begin("history", question)
				seed(prev)
				writer := store.WithTurnLease(ctx, prev)
				m, e := s.repo.OpenSegment(writer, c.ID, domain.RoleAssistant)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = s.repo.CompactMessage(writer, m.ID, store.Compact{Content: "已记录。", Status: domain.MessageComplete}, m.Version); e != nil {
					t.Fatal(e)
				}
				if e = s.repo.FinishTurn(writer, prev, domain.TurnCompleted, "", ""); e != nil {
					t.Fatal(e)
				}
				if tc.name == "history" || tc.name == "recall" {
					var updated int
					if err := db.QueryRowContext(ctx, "UPDATE sales SET amount=0 WHERE rid=777 RETURNING amount").Scan(&updated); err != nil || updated != 0 {
						t.Fatal("source mutation failed", err)
					}
				}
			}
			const suffix = "只输出一个十进制整数，不带逗号、单位或解释。"
			var previousTurn *domain.Turn
			var beforeCursor int64
			firstOK := true
			if tc.name == "followup" {
				previousTurn = begin("first", "请用 dataset 工具查询 sales 数据集，rid 从 101 到 480（含两端）按 channel 分组后，各组的 amount 总和中最高的数值是多少？"+suffix)
				start := time.Now()
				s.executeTurn(ctx, previousTurn)
				result.Elapsed = time.Since(start).Milliseconds()
				first, e := s.repo.GetTurn(ctx, previousTurn.ID)
				if e != nil {
					t.Fatal(e)
				}
				firstOK = first.Status == domain.TurnCompleted
				result.FirstExpected = highest
				beforeCursor, e = s.repo.ConversationCursor(ctx, c.ID)
				if e != nil {
					t.Fatal(e)
				}
				calls, e := s.repo.TurnTools(ctx, previousTurn.ID)
				if e != nil {
					t.Fatal(e)
				}
				queried := false
				for _, action := range calls {
					result.record(action)
					if action.Name == "dataset_ask" && action.Status == domain.ToolOK {
						queried = true
					}
				}
				firstOK = firstOK && queried
			}
			turn := begin("live", tc.ask+suffix)
			if !previous {
				seed(turn)
			}
			initial, e := s.repo.TurnTools(ctx, turn.ID)
			if e != nil {
				t.Fatal(e)
			}
			start := time.Now()
			s.executeTurn(ctx, turn)
			result.Elapsed += time.Since(start).Milliseconds()
			proxy.Close()
			if len(result.Requests) == 0 {
				t.Fatalf("no prompt usage for %s", tc.name)
			}
			attachEstimates(t, ctx, db, c.ID, beforeCursor, result.Requests)
			saved, e := s.repo.GetTurn(t.Context(), turn.ID)
			if e != nil {
				t.Fatal(e)
			}
			result.Status = string(saved.Status)
			items, e := s.repo.Messages(t.Context(), c.ID)
			if e != nil {
				t.Fatal(e)
			}
			for _, m := range items {
				if m.ReplacesThrough > 0 {
					result.Applied++
				}
				if previousTurn != nil && m.TurnID == previousTurn.ID {
					if m.Role == domain.RoleAssistant {
						result.FirstAnswer = strings.TrimSpace(m.Content)
					}
					if m.Usage.PromptTokens > 0 {
						result.FirstSteps++
					}
				}
				if m.TurnID == turn.ID && m.Role == domain.RoleAssistant {
					result.Answer = strings.TrimSpace(m.Content)
				}
			}
			actions, e := s.repo.TurnTools(t.Context(), turn.ID)
			if e != nil {
				t.Fatal(e)
			}
			executed := false
			for _, call := range actions[len(initial):] {
				result.record(call)
				if call.Name == messageReaderTool && call.Status == domain.ToolOK {
					var in, out struct {
						MessageID string `json:"messageId"`
					}
					if json.Unmarshal([]byte(call.Arguments), &in) != nil || json.Unmarshal([]byte(call.Result), &out) != nil ||
						in.MessageID == "" || in.MessageID != out.MessageID {
						t.Fatal("reader did not return the original message ID")
					}
					var matches bool
					e = db.QueryRowContext(ctx, `SELECT EXISTS (
						SELECT 1 FROM messages m JOIN tool_calls t ON m.tool_call_id=t.id::text AND m.conversation_id=t.conversation_id
						WHERE m.id=$1 AND m.conversation_id=$2 AND m.role='tool_result' AND t.name='dataset_ask' AND t.status='ok'
					)`, in.MessageID, c.ID).Scan(&matches)
					if e != nil || !matches {
						t.Fatal("reader did not reference a query result message", e)
					}
				}
				if call.Name == "dataset_ask" {
					executed = executed || call.Status == domain.ToolOK
					if tc.rows > 0 {
						result.Requeries++
					}
				}
			}
			if previousTurn != nil {
				firstOK = firstOK && result.FirstAnswer == strconv.Itoa(result.FirstExpected)
			}
			result.Correct = firstOK && saved.Status == domain.TurnCompleted && result.Answer == strconv.Itoa(tc.want)
			if (tc.name == "agent" || tc.name == "local_sum" || previousTurn != nil) && !executed || result.Requeries > 0 {
				result.Correct = false
			}
			if first := []rune(result.FirstAnswer); len(first) > 120 {
				result.FirstAnswer = string(first[:120])
			}
			if len(result.Answer) > 120 {
				result.Answer = string([]rune(result.Answer)[:min(120, len([]rune(result.Answer)))])
			}
			b, _ := json.Marshal(result)
			fmt.Printf("CONTEXT_SCORE %s\n", b)
		})
	}
}
