package analytics

import (
	"testing"
	"time"
)

func TestEventProperties(t *testing.T) {
	for _, item := range []struct {
		name  string
		input map[string]any
		want  int
	}{
		{EventPageView, map[string]any{"viewId": "ABCD1234", "sql": "ignored"}, 1},
		{EventClick, map[string]any{"target": "chart.legend", "value": "ignored", "format": "html"}, 1},
		{EventClick, map[string]any{"target": "document.create", "format": "markdown", "title": "ignored"}, 2},
		{EventAPIError, map[string]any{"status": float64(401), "body": "ignored"}, 1},
		{EventPageStay, map[string]any{"viewId": "1234abcd", "visibleMs": float64(100)}, 2},
		{EventPageLeave, map[string]any{"visibleMs": float64(1_800_000), "capped": true}, 2},
		{EventPageLeave, map[string]any{"visibleMs": float64(1_800_001)}, -1},
		{EventPageLeave, map[string]any{"visibleMs": -0.2}, -1},
		{EventPageStay, map[string]any{"visibleMs": float64(12)}, -1},
		{EventClick, map[string]any{"target": "anything-goes"}, -1},
		{EventAPIError, map[string]any{"status": float64(200)}, -1},
		{EventSessionInit, nil, -1},
	} {
		props, ok := eventProps(item.name, item.input)
		if ok != (item.want >= 0) || (ok && len(props) != item.want) {
			t.Errorf("%s: %v, ok=%t", item.name, props, ok)
		}
	}
}

func TestWindowBounds(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2025, 10, 1, 0, 0, 0, 0, zone)
	base := Window{From: from.UTC(), To: from.AddDate(0, 0, 90).UTC(), Zone: zone.String(), Path: "dataset>dataset.analysis"}
	if err := base.validate(); err != nil {
		t.Fatalf("90 calendar days spanning end of daylight saving time: %v", err)
	}
	for _, change := range []func(*Window){
		func(w *Window) { w.To = w.To.Add(time.Second) },
		func(w *Window) { w.To = w.From },
		func(w *Window) { w.Zone = "NoSuch/Zone" },
		func(w *Window) { w.Actor = "bad" },
		func(w *Window) { w.Path = "unknown" },
		func(w *Window) { w.Path = "dataset>>dataset" },
		func(w *Window) { w.Path = "dataset>dataset>dataset>dataset>dataset>dataset>dataset>dataset>dataset" },
		func(w *Window) { w.Path = ""; w.End = true },
	} {
		w := base
		change(&w)
		if w.validate() == nil {
			t.Errorf("accepted invalid scope: %+v", w)
		}
	}
}
