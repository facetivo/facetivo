package promquery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const (
	queryTimeout           = 15 * time.Second
	maxResultBytes         = 4 << 20
	agentSeriesLimit       = 20
	interactiveSeriesLimit = 50
)

type Sample struct {
	Time  float64 `json:"time"`
	Value string  `json:"value"`
}

type Series struct {
	Labels  map[string]string `json:"labels"`
	Samples []Sample          `json:"samples"`
}

type Result struct {
	Type      string   `json:"type"`
	Series    []Series `json:"series"`
	Truncated bool     `json:"truncated,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

type samplePair Sample

func (s *samplePair) UnmarshalJSON(raw []byte) error {
	var pair []json.RawMessage
	if err := json.Unmarshal(raw, &pair); err != nil || len(pair) != 2 {
		return errors.New("invalid Prometheus sample")
	}
	var timestamp *float64
	var value *string
	if err := json.Unmarshal(pair[0], &timestamp); err != nil || timestamp == nil ||
		math.Abs(*timestamp) > 8.64e12 {
		return errors.New("invalid Prometheus sample time")
	}
	if err := json.Unmarshal(pair[1], &value); err != nil || value == nil {
		return errors.New("invalid Prometheus sample value")
	}
	s.Time, s.Value = *timestamp, *value
	return nil
}

type wireSeries struct {
	Metric     map[string]string `json:"metric"`
	Value      *samplePair       `json:"value"`
	Values     []samplePair      `json:"values"`
	Histogram  json.RawMessage   `json:"histogram"`
	Histograms []json.RawMessage `json:"histograms"`
}

type wireResponse struct {
	Status    string          `json:"status"`
	Error     string          `json:"error"`
	ErrorType string          `json:"errorType"`
	Warnings  []string        `json:"warnings"`
	Data      json.RawMessage `json:"data"`
}

type client struct {
	http           *http.Client
	awsCredentials func(context.Context, string) (aws.Credentials, error)
	now            func() time.Time
}

func newClient() *client {
	var providers sync.Map
	return &client{
		http: &http.Client{
			Timeout:       queryTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		awsCredentials: func(ctx context.Context, region string) (aws.Credentials, error) {
			// Resolve and refresh credentials lazily. The region is also used by the
			// default chain when it has to exchange a Web Identity token with STS.
			provider, ok := providers.Load(region)
			if !ok {
				candidate := aws.NewCredentialsCache(aws.CredentialsProviderFunc(func(ctx context.Context) (aws.Credentials, error) {
					cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
					if err != nil {
						return aws.Credentials{}, err
					}
					return cfg.Credentials.Retrieve(ctx)
				}))
				provider, _ = providers.LoadOrStore(region, candidate)
			}
			return provider.(*aws.CredentialsCache).Retrieve(ctx)
		},
		now: time.Now,
	}
}

func (c *client) request(ctx context.Context, item Connection, credential Credentials, method, endpoint string, args url.Values) (*http.Response, error) {
	address, err := url.JoinPath(item.BaseURL, "api", "v1", endpoint)
	if err != nil {
		return nil, requestError("The Prometheus URL is invalid.")
	}
	form := args.Encode()
	if method == http.MethodGet {
		address += "?" + form
		form = ""
	}
	req, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(form))
	if err != nil {
		return nil, requestError("The Prometheus URL is invalid.")
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")
	switch item.Auth.Mode {
	case authBasic:
		req.SetBasicAuth(item.Auth.Username, credential.Password)
	case authBearer:
		req.Header.Set("Authorization", "Bearer "+credential.Token)
	case authSigV4:
		creds := aws.Credentials{
			AccessKeyID:     credential.AccessKeyID,
			SecretAccessKey: credential.SecretAccessKey,
			SessionToken:    credential.SessionToken,
		}
		if item.Auth.Credentials == awsDefault {
			creds, err = c.awsCredentials(ctx, item.Auth.Region)
			if err != nil {
				return nil, requestError("The server could not obtain AWS credentials.")
			}
		}
		hash := sha256.Sum256([]byte(form))
		hashText := hex.EncodeToString(hash[:])
		req.Header.Set("X-Amz-Content-Sha256", hashText)
		if err := v4.NewSigner().SignHTTP(ctx, creds, req, hashText, item.Auth.Service, item.Auth.Region, c.now()); err != nil {
			return nil, requestError("The request could not be signed with AWS SigV4.")
		}
	}
	response, err := c.http.Do(req)
	if err != nil {
		return nil, requestError("The server could not reach Prometheus. Check the endpoint, TLS, and network access.")
	}
	return response, nil
}

func requestError(message string) error {
	return httpx.NewError(http.StatusUnprocessableEntity, "prometheus_request_failed", message)
}

func (c *client) query(ctx context.Context, item Connection, credential Credentials, input RunInput, limit int, admin bool) (Result, error) {
	endpoint, fields, err := input.parameters()
	if err != nil {
		return Result{}, err
	}
	args := url.Values{"query": {input.Expression}, "timeout": {"12s"}, "limit": {strconv.Itoa(limit + 1)}}
	for key, value := range fields {
		args.Set(key, value)
	}
	payload, err := c.read(ctx, item, credential, http.MethodPost, endpoint, args, admin)
	if err != nil {
		return Result{}, err
	}
	return payload.result(limit)
}

type MetricList struct {
	Names      []string `json:"names"`
	NextCursor string   `json:"nextCursor,omitempty"`
	Truncated  bool     `json:"truncated,omitempty"`
}

func (c *client) metrics(ctx context.Context, item Connection, credential Credentials, search, cursor string, patterns ...string) (MetricList, error) {
	const pageSize = 50
	search = strings.TrimSpace(search)
	if len(search) > 128 {
		return MetricList{}, httpx.ValidationError(map[string]string{"search": "Use a metric search of up to 128 bytes."})
	}
	end := c.now().UTC()
	args := url.Values{
		"start": {end.Add(-24 * time.Hour).Format(time.RFC3339)},
		"end":   {end.Format(time.RFC3339)},
	}
	matchers := make([]string, 0, 3)
	matchers = append(matchers, `__name__!=""`)
	var compiled []*regexp.Regexp
	if len(patterns) > 0 {
		alternatives := make([]string, 0, len(patterns))
		for _, pattern := range patterns {
			matcher, err := compileMetricPattern(pattern)
			if err != nil {
				return MetricList{}, httpx.ValidationError(map[string]string{"pattern": err.Error()})
			}
			compiled = append(compiled, matcher)
			alternatives = append(alternatives, "(?:"+pattern+")")
		}
		matchers = append(matchers, `__name__=~`+strconv.Quote(strings.Join(alternatives, "|")))
	}
	if search != "" {
		matchers = append(matchers, `__name__=~`+strconv.Quote(".*"+regexp.QuoteMeta(search)+".*"))
	}
	if len(matchers) > 1 {
		args.Set("match[]", "{"+strings.Join(matchers, ",")+"}")
	}
	payload, err := c.read(ctx, item, credential, http.MethodGet, "label/__name__/values", args, false)
	if err != nil {
		return MetricList{}, err
	}
	names := []string{}
	if err := json.Unmarshal(payload.Data, &names); err != nil {
		return MetricList{}, requestError("Prometheus returned an invalid metric list.")
	}
	// Label values have no upstream continuation. Filter locally as well because compatible
	// endpoints can ignore matchers, then page in metric-name order.
	slices.Sort(names)
	result := MetricList{Names: make([]string, 0, min(len(names), pageSize))}
	for _, name := range slices.Compact(names) {
		if name <= cursor || !strings.Contains(name, search) || (len(compiled) > 0 &&
			!slices.ContainsFunc(compiled, func(pattern *regexp.Regexp) bool { return pattern.MatchString(name) })) {
			continue
		}
		if len(result.Names) == pageSize {
			result.Truncated = true
			result.NextCursor = result.Names[pageSize-1]
			break
		}
		result.Names = append(result.Names, name)
	}
	return result, nil
}

func (c *client) read(ctx context.Context, item Connection, credential Credentials, method, endpoint string, args url.Values, admin bool) (wireResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	response, err := c.request(ctx, item, credential, method, endpoint, args)
	if err != nil {
		return wireResponse{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return wireResponse{}, requestError(fmt.Sprintf("Prometheus returned HTTP %d. Check the credentials and query permissions.", response.StatusCode))
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return wireResponse{}, requestError("Prometheus redirected the request. Enter the final base URL.")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResultBytes+1))
	if err != nil || len(raw) > maxResultBytes {
		return wireResponse{}, requestError("The Prometheus response is too large or could not be read. Try a narrower query or time range.")
	}
	var payload wireResponse
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Status == "" {
		return wireResponse{}, requestError(fmt.Sprintf("Expected a Prometheus JSON response and received HTTP %d.", response.StatusCode))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 || payload.Status != "success" {
		if (admin || payload.ErrorType == "bad_data") && payload.Status == "error" && payload.Error != "" {
			return wireResponse{}, requestError("Prometheus: " + cleanText(payload.Error))
		}
		return wireResponse{}, requestError(fmt.Sprintf("Prometheus rejected the request (HTTP %d).", response.StatusCode))
	}
	return payload, nil
}

func cleanText(value string) string {
	const max = 512
	runes := []rune(strings.Join(strings.Fields(value), " "))
	if len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return string(runes)
}

func (r wireResponse) result(limit int) (Result, error) {
	var data struct {
		Type   string          `json:"resultType"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(r.Data, &data); err != nil {
		return Result{}, requestError("Prometheus returned an invalid query result.")
	}
	out := Result{Type: data.Type, Series: []Series{}}
	for _, warning := range r.Warnings[:min(len(r.Warnings), 5)] {
		out.Warnings = append(out.Warnings, cleanText(warning))
	}
	switch data.Type {
	case "scalar", "string":
		var sample samplePair
		if err := json.Unmarshal(data.Result, &sample); err != nil {
			return Result{}, requestError("Prometheus returned an invalid sample.")
		}
		out.Series = append(out.Series, Series{Labels: map[string]string{}, Samples: []Sample{Sample(sample)}})
	case "vector", "matrix":
		var series []wireSeries
		if err := json.Unmarshal(data.Result, &series); err != nil {
			return Result{}, requestError("Prometheus returned invalid time series.")
		}
		out.Truncated = len(series) > limit
		skippedHistograms := false
		pointsRemaining := maxEvaluationPoints * 2
		if limit == interactiveSeriesLimit {
			pointsRemaining = maxEvaluationPoints * 20
		}
		for _, wire := range series[:min(len(series), limit)] {
			if len(wire.Histogram) > 0 || len(wire.Histograms) > 0 {
				skippedHistograms = true
			}
			metric := wire.Metric
			if metric == nil {
				metric = map[string]string{}
			}
			samples := wire.Values
			if wire.Value != nil {
				samples = []samplePair{*wire.Value}
			}
			if len(samples) == 0 {
				continue
			}
			size := min(len(samples), pointsRemaining)
			if size < len(samples) {
				out.Truncated = true
			}
			if size == 0 {
				break
			}
			points := make([]Sample, size)
			for i, pair := range samples[:size] {
				points[i] = Sample(pair)
			}
			pointsRemaining -= size
			out.Series = append(out.Series, Series{Labels: metric, Samples: points})
		}
		if skippedHistograms {
			out.Warnings = append(out.Warnings, "Native histogram buckets are omitted. Use histogram_count or histogram_quantile to return numeric samples.")
		}
	default:
		return Result{}, requestError("Prometheus returned an unsupported result type.")
	}
	return out, nil
}
