package promquery

import (
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type Window struct {
	At          string `json:"at,omitempty" desc:"Instant evaluation time in RFC3339. Defaults to now."`
	Start       string `json:"start,omitempty" desc:"Range start in RFC3339. Supply start, end, and stepSeconds together."`
	End         string `json:"end,omitempty" desc:"Range end in RFC3339."`
	StepSeconds int    `json:"stepSeconds,omitempty" desc:"Positive range step in seconds. At most 500 evaluation times over at most 31 days."`
}

type RunInput struct {
	Expression string `json:"expression" desc:"Native PromQL expression to evaluate."`
	Window
}

const maxExpression = 16 << 10
const maxEvaluationPoints = 500

func ValidExpression(expression string) bool {
	return strings.TrimSpace(expression) != "" && len(expression) <= maxExpression
}

func (in Window) parameters() (endpoint string, values map[string]string, err error) {
	if in.Start == "" && in.End == "" && in.StepSeconds == 0 {
		values = make(map[string]string)
		if in.At != "" {
			when, err := time.Parse(time.RFC3339Nano, in.At)
			if err != nil {
				return "", nil, httpx.ValidationError(map[string]string{"at": "Use an RFC3339 time."})
			}
			values["time"] = when.UTC().Format(time.RFC3339Nano)
		}
		return "query", values, nil
	}
	start, startErr := time.Parse(time.RFC3339Nano, in.Start)
	end, endErr := time.Parse(time.RFC3339Nano, in.End)
	elapsed := end.Sub(start)
	if in.At != "" || startErr != nil || endErr != nil || !end.After(start) ||
		elapsed > 31*24*time.Hour || in.StepSeconds <= 0 || in.StepSeconds > 31*86400 ||
		elapsed/(time.Duration(in.StepSeconds)*time.Second) >= maxEvaluationPoints {
		return "", nil, httpx.ValidationError(map[string]string{"range": "Set start, end, and a positive step in seconds for a range of up to 31 days and 500 evaluation times."})
	}
	return "query_range", map[string]string{
		"start": start.UTC().Format(time.RFC3339Nano),
		"end":   end.UTC().Format(time.RFC3339Nano),
		"step":  strconv.Itoa(in.StepSeconds),
	}, nil
}
