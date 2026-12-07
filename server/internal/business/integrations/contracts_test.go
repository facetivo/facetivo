package integrations

import (
	"encoding/json"
	"testing"
	"time"
)

func TestScheduleCivilTimeAndCalendar(t *testing.T) {
	for _, c := range []struct{ cron, zone, start, want string }{
		{"30 9 * * 3,5", "Asia/Shanghai", "2026-12-02T01:30:00Z", "2026-12-04T01:30:00Z"},
		{"30 9 31 * *", "Asia/Shanghai", "2026-04-01T00:00:00Z", "2026-05-31T01:30:00Z"},
		{"30 9 15 * MON", "Asia/Shanghai", "2026-12-13T00:00:00Z", "2026-12-14T01:30:00Z"},
		{"30 1 * * *", "America/New_York", "2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z"},
		{"30 2 * * *", "America/New_York", "2026-03-08T05:00:00Z", "2026-03-09T06:30:00Z"},
		{"0 0 29 FEB *", "UTC", "2025-01-01T00:00:00Z", "2028-02-29T00:00:00Z"},
	} {
		t.Run(c.cron+" "+c.start, func(t *testing.T) {
			plan, err := compileSchedule(Schedule{Mode: "cron", Cron: c.cron, Timezone: c.zone})
			if err != nil {
				t.Fatal(err)
			}
			start, _ := time.Parse(time.RFC3339, c.start)
			want, _ := time.Parse(time.RFC3339, c.want)
			got := plan.next(start, 1)
			if len(got) != 1 || !want.Equal(got[0]) || !plan.matches(got[0]) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
	for _, bad := range []string{"@weekly", "* 0 * * 8", "0 0 0 * *", "61 0 * * *", "*/0 * * * *", "0 9 * * SAT-SUN"} {
		if _, err := compileSchedule(Schedule{Mode: "cron", Cron: bad, Timezone: "UTC"}); err == nil {
			t.Errorf("accepted invalid %q", bad)
		}
	}
}

func TestWebhookContract(t *testing.T) {
	b := Binding{Input: "Region {{order.region}}, quoted {{items.0.text}}",
		Schema:    json.RawMessage(`{"type":"object","additionalProperties":false,"required":["order","items","value"],"properties":{"order":{"type":"object","properties":{"region":{"type":"string"}},"required":["region"]},"items":{"type":"array","items":{"type":"object","properties":{"text":{"type":"string"}}}},"value":{"type":"integer","enum":[1000,2000]}}}`),
		Condition: &Condition{Field: "value", Equals: json.RawMessage("1e3")}}
	if err := validateContract(b); err != nil {
		t.Fatal(err)
	}
	source := json.RawMessage(`{"order":{"region":"华东"},"items":[{"text":"{{literal}} $0"}],"value":1000.00}`)
	out, matched, err := prepareInput(b, source)
	if err != nil || !matched || out != "Region 华东, quoted {{literal}} $0" {
		t.Fatalf("input %q, matched %v, err %v", out, matched, err)
	}
	_, matched, err = prepareInput(b, json.RawMessage(`{"order":{"region":"华东"},"items":[],"value":2000}`))
	if err != nil || matched {
		t.Fatalf("false condition must skip without replacing fields: %v %v", matched, err)
	}
	if _, _, err = prepareInput(b, json.RawMessage(`{"order":{"region":"华东"},"items":[],"value":1000}`)); err == nil {
		t.Error("matched event was missing template field")
	}
	b.Input = "{{constructor}}"
	if err = validateContract(b); err == nil {
		t.Error("accepted unsafe path")
	}
}

func TestWeComChatTypeFilterUsesProtocolValues(t *testing.T) {
	b := Binding{Kind: "wecom", Schema: defaultSchemas["wecom"], Input: "{{text}}",
		Condition: &Condition{Field: "chatType", Equals: json.RawMessage(`"Group chat"`)}}
	if err := validateContract(b); err == nil {
		t.Fatal("accepted a display label as a chat type")
	}
	b.Condition.Equals = json.RawMessage(`"group"`)
	if err := validateContract(b); err != nil {
		t.Fatal(err)
	}
	input, matched, err := prepareInput(b, json.RawMessage(`{"chatType":"group","text":"group report"}`))
	if err != nil || !matched || input != "group report" {
		t.Fatalf("group event: %q %v %v", input, matched, err)
	}
	_, matched, err = prepareInput(b, json.RawMessage(`{"chatType":"single","text":"direct report"}`))
	if err != nil || matched {
		t.Fatalf("direct event: %v %v", matched, err)
	}
}

func TestPrepareWeComInputKeepsQuoteSeparateFromTriggerFields(t *testing.T) {
	b := Binding{Kind: "wecom", Schema: defaultSchemas["wecom"], Input: "请处理：{{text}}",
		Condition: &Condition{Field: "text", Equals: json.RawMessage(`"请总结"`)}}
	input, matched, err := PrepareWeComInput(b, "请总结", "group", "第一行\r\n{{literal}}\r第三行")
	if want := "引用的企业微信消息\n\n> 第一行\n> {{literal}}\n> 第三行\n\n请处理：请总结"; err != nil || !matched || input != want {
		t.Fatalf("quoted reply: %q %v %v", input, matched, err)
	}
	_, matched, err = PrepareWeComInput(b, "别处理", "group", "请总结")
	if err != nil || matched {
		t.Fatalf("quote matched a condition on the reply text: %v %v", matched, err)
	}
	input, matched, err = PrepareWeComInput(b, "请总结", "group", "")
	if err != nil || !matched || input != "请处理：请总结" {
		t.Fatalf("plain reply: %q %v %v", input, matched, err)
	}
	b.Input, b.Condition = "{{text}}", nil
	input, matched, err = PrepareWeComInput(b, "", "single", "引用内容")
	if err != nil || !matched || input != "引用的企业微信消息\n\n> 引用内容" {
		t.Fatalf("quote-only reply: %q %v %v", input, matched, err)
	}
}
