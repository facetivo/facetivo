package domain

// HandbookDefaults selects material that a workspace or agent makes available by default.
type HandbookDefaults struct {
	PlaybookID   string   `json:"playbookId,omitempty"`
	GuidelineIDs []string `json:"guidelineIds"`
	BriefIDs     []string `json:"briefIds"`
}

type HandbookPlaybookMode string

const (
	HandbookInheritPlaybook HandbookPlaybookMode = "inherit"
	HandbookReplacePlaybook HandbookPlaybookMode = "replace"
	HandbookRemovePlaybook  HandbookPlaybookMode = "remove"
)

// HandbookOverrides adjusts a live group selection without making a copy of it.
type HandbookOverrides struct {
	PlaybookMode        HandbookPlaybookMode `json:"playbookMode"`
	PlaybookID          string               `json:"playbookId,omitempty"`
	AddedGuidelineIDs   []string             `json:"addedGuidelineIds"`
	RemovedGuidelineIDs []string             `json:"removedGuidelineIds"`
	AddedBriefIDs       []string             `json:"addedBriefIds"`
	RemovedBriefIDs     []string             `json:"removedBriefIds"`
}
