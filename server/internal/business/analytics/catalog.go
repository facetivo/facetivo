package analytics

import (
	"regexp"

	"github.com/google/uuid"
)

// Keep in sync with packages/console/src/lib/analyticsCatalog.ts. Only these
// keys may be ingested or used as steps in an aggregate journey.
var pageNames = map[string]bool{
	"conversation_new": true, "conversation": true, "history": true,
	"dataset_list": true, "dataset": true, "dataset_sql": true,
	"dashboard_list": true, "dashboard": true, "dashboard_edit": true,
	"dashboard_preview": true, "panel_editor": true, "prometheus_editor": true,
	"document_list": true, "document": true, "document_edit": true,
	"agent": true, "agent_list": true, "agent_entry": true,
	"connector": true, "trigger": true, "integration_run": true,
	"external_tool": true, "handbook": true, "preset": true,
	"member": true, "settings": true, "help": true,
	"other": true,
}

var uiClickTargets = map[string]bool{
	"chat.send": true, "chat.stop": true, "chat.artifact.open": true,
	"chat.share": true, "dataset.create": true, "dataset.update": true,
	"dataset.delete": true, "dataset.preview": true, "dataset.relation.add": true,
	"dataset.relation.remove": true, "dataset.columns": true, "dataset.measures": true,
	"dataset.definitions": true, "dataset.about": true, "dataset.field": true,
	"dataset.analysis": true, "dataset.analyzeField": true, "analysis.preview": true,
	"analysis.condition": true, "analysis.sql": true, "analysis.dashboard": true,
	"analysis.document": true, "analysis.insert": true, "sql.run": true,
	"sql.cancel": true, "sql.history": true, "sql.insert": true,
	"sql.scope": true, "dashboard.create": true, "dashboard.delete": true,
	"dashboard.save": true, "dashboard.publish": true, "dashboard.export": true,
	"dashboard.filter.add": true, "dashboard.filter.remove": true, "dashboard.filter.apply": true,
	"dashboard.filter.clear": true, "panel.create": true, "panel.update": true,
	"panel.edit": true, "panel.remove": true, "panel.copy": true,
	"panel.paste": true, "document.create": true, "document.delete": true,
	"document.publish": true, "agent.create": true, "agent.update": true,
	"analysis.dimension": true, "analysis.measure": true, "chart.sql": true,
	"chart.refresh": true, "chart.legend": true, "chart.rows": true,
	"chart.csv": true, "chart.image": true, "document.edit": true,
	"document.history": true, "document.read": true, "trigger.create": true,
	"trigger.update": true, "trigger.delete": true, "trigger.test": true,
	"run.retry": true, "delivery.retry": true,
	"agent.run": true, "connector.create": true, "connector.delete": true,
	"connector.createAgent": true, "space.create": true, "member.invite": true,
	"space.settings.save": true, "space.settings.trust": true,
}

var shortID = regexp.MustCompile("^[A-Za-z0-9]{8}$")

func resourceID(id string) string {
	if len(id) == 36 && uuid.Validate(id) == nil {
		return id
	}
	return ""
}

// Rebuild the payload instead of copying arbitrary properties into the trail.
// Old clients do not send a view ID. Their leaves are paired by sequence.
func eventProps(name string, raw map[string]any) (map[string]any, bool) {
	props := make(map[string]any, 3)
	view, _ := raw["viewId"].(string)
	if shortID.MatchString(view) {
		props["viewId"] = view
	}
	switch name {
	case EventPageView:
	case EventClick:
		target, _ := raw["target"].(string)
		if !uiClickTargets[target] {
			return nil, false
		}
		props["target"] = target
		if format, _ := raw["format"].(string); target == "document.create" && (format == "markdown" || format == "html") {
			props["format"] = format
		}
	case EventPageLeave, EventPageStay:
		ms, ok := raw["visibleMs"].(float64)
		if !ok || ms < 0 || ms > 1800000 || ms != float64(int(ms)) || (name == EventPageStay && props["viewId"] == nil) {
			return nil, false
		}
		props["visibleMs"] = int(ms)
		if capped, _ := raw["capped"].(bool); capped {
			props["capped"] = true
		}
	case EventAPIError:
		code, ok := raw["status"].(float64)
		if !ok || code < 400 || code > 599 || code != float64(int(code)) {
			return nil, false
		}
		props["status"] = int(code)
	default:
		return nil, false
	}
	return props, true
}
