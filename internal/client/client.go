package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	BaseURL                string
	Token                  string
	HTTPClient             *http.Client
	waitBeforeSendingAgain func(ctx context.Context, wait time.Duration) error
}

func New(baseURL, token string) *Client {
	return &Client{
		BaseURL:                strings.TrimRight(baseURL, "/"),
		Token:                  token,
		HTTPClient:             http.DefaultClient,
		waitBeforeSendingAgain: waitUnlessCanceled,
	}
}

func waitUnlessCanceled(ctx context.Context, wait time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

// APIError represents a non-2xx response from the ConfigDirector API.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("configdirector API returned status %d: %s", e.StatusCode, e.Body)
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var encodedBody []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encoding request body: %w", err)
		}
		encodedBody = b
	}

	for waitsMade := 0; ; waitsMade++ {
		answer, err := c.receiveAnswer(ctx, method, path, encodedBody)
		if err != nil {
			return err
		}

		switch verdict := requestRateLimitVerdictOn(answer, waitsMade).(type) {
		case notRefusedByARequestRateLimit:
			return answer.decodeInto(out)
		case stopAtTheRequestRateLimit:
			return verdict.err
		case sendAgainAfter:
			if err := c.waitBeforeSendingAgain(ctx, verdict.wait); err != nil {
				return fmt.Errorf("waiting to send the request again: %w", err)
			}
		}
	}
}

type apiAnswer struct {
	statusCode int
	header     http.Header
	body       []byte
}

func (c *Client) receiveAnswer(ctx context.Context, method, path string, encodedBody []byte) (apiAnswer, error) {
	resp, err := c.send(ctx, method, path, encodedBody)
	if err != nil {
		return apiAnswer{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return apiAnswer{}, fmt.Errorf("reading response body: %w", err)
	}
	return apiAnswer{statusCode: resp.StatusCode, header: resp.Header, body: body}, nil
}

func (answer apiAnswer) decodeInto(out any) error {
	if answer.statusCode < 200 || answer.statusCode >= 300 {
		return &APIError{StatusCode: answer.statusCode, Body: string(answer.body)}
	}

	if out != nil && len(answer.body) > 0 {
		if err := json.Unmarshal(answer.body, out); err != nil {
			return fmt.Errorf("decoding response body: %w", err)
		}
	}

	return nil
}

func (c *Client) send(ctx context.Context, method, path string, encodedBody []byte) (*http.Response, error) {
	for attemptsMade := 1; ; attemptsMade++ {
		req, err := c.newRequest(ctx, method, path, encodedBody)
		if err != nil {
			return nil, err
		}

		resp, err := c.HTTPClient.Do(req)
		if err == nil {
			return resp, nil
		}
		wait, retry := retryWaitAfter(method, err, attemptsMade)
		if !retry {
			return nil, fmt.Errorf("performing request: %w", err)
		}
		if c.waitBeforeSendingAgain(ctx, wait) != nil {
			return nil, fmt.Errorf("performing request: %w", err)
		}
	}
}

func (c *Client) newRequest(ctx context.Context, method, path string, encodedBody []byte) (*http.Request, error) {
	var reqBody io.Reader
	if encodedBody != nil {
		reqBody = bytes.NewReader(encodedBody)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reqBody)
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-SourceClient", "terraform")
	if encodedBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	return req, nil
}

func pathEscape(s string) string {
	return url.PathEscape(s)
}

// --- Projects ---

type Project struct {
	ID                 string        `json:"id"`
	Name               string        `json:"name"`
	Slug               string        `json:"slug"`
	OrganizationID     string        `json:"organizationId"`
	DeletionProtection bool          `json:"deletionProtection"`
	CreatedAt          string        `json:"createdAt"`
	UpdatedAt          string        `json:"updatedAt"`
	Environments       []Environment `json:"environments,omitempty"`
}

type CreateProjectRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (c *Client) CreateProject(ctx context.Context, req CreateProjectRequest) (*Project, error) {
	var out Project
	if err := c.do(ctx, http.MethodPost, "/v1/projects", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetProject(ctx context.Context, projectID string) (*Project, error) {
	var out Project
	if err := c.do(ctx, http.MethodGet, "/v1/projects/"+pathEscape(projectID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	var out []Project
	if err := c.do(ctx, http.MethodGet, "/v1/projects", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) DeleteProject(ctx context.Context, projectID string) error {
	return c.do(ctx, http.MethodDelete, "/v1/projects/"+pathEscape(projectID), nil, nil)
}

type UpdateProjectRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// UpdateProject responds 204 No Content on success (no updated project in
// the body, unlike UpdateEnvironment), so the fresh project is fetched with
// a follow-up GetProject.
func (c *Client) UpdateProject(ctx context.Context, projectID string, req UpdateProjectRequest) (*Project, error) {
	if err := c.do(ctx, http.MethodPut, "/v1/projects/"+pathEscape(projectID), req, nil); err != nil {
		return nil, err
	}
	return c.GetProject(ctx, projectID)
}

// --- Environments ---

type Environment struct {
	ID                 string `json:"id"`
	Slug               string `json:"slug"`
	Name               string `json:"name"`
	Color              string `json:"color"`
	ProjectID          string `json:"projectId"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
	Live               bool   `json:"live"`
	DeletionProtection bool   `json:"deletionProtection"`
}

type CreateEnvironmentRequest struct {
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Color string `json:"color"`
	Live  bool   `json:"live"`
}

type UpdateEnvironmentRequest struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Color string `json:"color"`
	Live  bool   `json:"live"`
}

func (c *Client) CreateEnvironment(ctx context.Context, projectID string, req CreateEnvironmentRequest) (*Environment, error) {
	var out Environment
	path := fmt.Sprintf("/v1/projects/%s/environments", pathEscape(projectID))
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetEnvironment(ctx context.Context, projectID, environmentID string) (*Environment, error) {
	var out Environment
	path := fmt.Sprintf("/v1/projects/%s/environments/%s", pathEscape(projectID), pathEscape(environmentID))
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateEnvironment(ctx context.Context, projectID, environmentID string, req UpdateEnvironmentRequest) (*Environment, error) {
	var out Environment
	path := fmt.Sprintf("/v1/projects/%s/environments/%s", pathEscape(projectID), pathEscape(environmentID))
	if err := c.do(ctx, http.MethodPut, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListEnvironments(ctx context.Context, projectID string) ([]Environment, error) {
	var out []Environment
	path := fmt.Sprintf("/v1/projects/%s/environments", pathEscape(projectID))
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) DeleteEnvironment(ctx context.Context, projectID, environmentID string) error {
	path := fmt.Sprintf("/v1/projects/%s/environments/%s", pathEscape(projectID), pathEscape(environmentID))
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// --- Configs ---

type DeprecatedKey struct {
	ID        string `json:"id"`
	ConfigID  string `json:"configId"`
	Key       string `json:"key"`
	IsPrimary bool   `json:"isPrimary"`
}

// Variation is a config's per-variation value, valid only for "experiment"
// role configs. Value is a boolean|string|number union - the same kind of
// polymorphic field as typeOptions - and is modeled as `any` here, with the
// provider representing it as Terraform's dynamic type (see dynamicFromJSON/
// jsonFromDynamic in the provider package).
type Variation struct {
	Name  *string `json:"name"`
	Value any     `json:"value"`
}

// ConfigTargetEnvironment is the environment summary embedded in each of a
// config's "targets" entries.
type ConfigTargetEnvironment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// ConfigTarget is a config's per-environment targeting state: its default
// value and targeting rules for one specific environment. DefaultValue is
// always a string here regardless of what type was written (confirmed
// empirically: sending a bool or number back gets you a stringified version
// on read). Rules is a deeply-nested discriminated union (conditional-vs-
// percentage rules, each with their own condition/bucket shapes) that
// doesn't map onto a static Go struct any more than typeOptions/variations
// do, so it's modeled as `any` here, with the provider representing it as
// Terraform's dynamic type (see dynamicFromJSON/jsonFromDynamic in the
// provider package).
type ConfigTarget struct {
	ID                       string                  `json:"id"`
	DefaultValue             *string                 `json:"defaultValue"`
	Rules                    any                     `json:"rules"`
	Environment              ConfigTargetEnvironment `json:"environment"`
	Prerequisites            []Prerequisite          `json:"prerequisites"`
	PrerequisitesNotMetValue *string                 `json:"prerequisitesNotMetValue"`
}

type Prerequisite struct {
	ConfigID     string   `json:"configId"`
	Operator     string   `json:"operator"`
	TargetValues []string `json:"targetValues"`
}

// Config is the API representation of a config. defaultValue is intentionally
// not modeled here: it's a polymorphic/union-typed field in the OpenAPI spec
// that doesn't map onto a static Go struct, so the resource treats it as a
// write-only, JSON-encoded string (see ConfigResourceModel in the provider
// package). typeOptions and variations are the same kind of polymorphic
// union, but they're modeled here (decoded from/encoded to arbitrary JSON)
// since the provider represents them with Terraform's dynamic type instead of
// a string - see dynamicFromJSON/jsonFromDynamic in the provider package.
type Config struct {
	ID             string             `json:"id"`
	ProjectID      string             `json:"projectId"`
	Key            string             `json:"key"`
	Description    *string            `json:"description"`
	Role           string             `json:"role"`
	Lifetime       string             `json:"lifetime"`
	Type           string             `json:"type"`
	TypeOptions    any                `json:"typeOptions"`
	State          string             `json:"state"`
	Client         bool               `json:"client"`
	Server         bool               `json:"server"`
	Variations     []Variation        `json:"variations"`
	Targets        []ConfigTarget     `json:"targets"`
	CreatedAt      string             `json:"createdAt"`
	UpdatedAt      string             `json:"updatedAt"`
	DeprecatedKeys []DeprecatedKey    `json:"deprecatedKeys"`
	Tags           []AssignedTag      `json:"tags"`
	Metrics        []MetricAttachment `json:"metrics"`
	Hypothesis     *string            `json:"hypothesis"`
}

type MetricAttachment struct {
	MetricID    string  `json:"metricId"`
	Role        string  `json:"role"`
	PrimaryKind *string `json:"primaryKind"`
}

type AssignedTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateConfigRequest struct {
	Key          string      `json:"key"`
	Description  *string     `json:"description,omitempty"`
	Role         string      `json:"role"`
	Lifetime     string      `json:"lifetime,omitempty"`
	Type         string      `json:"type"`
	TypeOptions  any         `json:"typeOptions,omitempty"`
	Server       *bool       `json:"server,omitempty"`
	Client       *bool       `json:"client,omitempty"`
	Variations   []Variation `json:"variations,omitempty"`
	DefaultValue any         `json:"defaultValue"`
	TagIDs       *[]string   `json:"tagIds,omitempty"`
	Hypothesis   *string     `json:"hypothesis,omitempty"`
}

type updateConfigAvailability struct {
	Server bool `json:"server"`
	Client bool `json:"client"`
}

type updateConfigRequest struct {
	Key          string                    `json:"key,omitempty"`
	Description  *string                   `json:"description,omitempty"`
	Role         string                    `json:"role,omitempty"`
	Lifetime     string                    `json:"lifetime,omitempty"`
	Type         string                    `json:"type,omitempty"`
	TypeOptions  any                       `json:"typeOptions,omitempty"`
	Variations   []Variation               `json:"variations,omitempty"`
	Availability *updateConfigAvailability `json:"availability,omitempty"`
	TagIDs       *[]string                 `json:"tagIds,omitempty"`
	Metrics      *[]MetricAttachment       `json:"metrics,omitempty"`
	Hypothesis   *string                   `json:"hypothesis,omitempty"`
}

// UpdateConfigRequest is the caller-facing shape; the API's PATCH endpoint
// nests server/client under an "availability" object, which this method
// translates to.
type UpdateConfigRequest struct {
	Key         string
	Description *string
	Role        string
	Lifetime    string
	Type        string
	TypeOptions any
	Variations  []Variation
	Server      bool
	Client      bool
	TagIDs      *[]string
	Metrics     *[]MetricAttachment
	Hypothesis  *string
}

func (c *Client) CreateConfig(ctx context.Context, projectID string, req CreateConfigRequest) (*Config, error) {
	var out Config
	path := fmt.Sprintf("/v1/projects/%s/configs", pathEscape(projectID))
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetConfig(ctx context.Context, projectID, key string) (*Config, error) {
	var out Config
	path := fmt.Sprintf("/v1/projects/%s/configs/%s", pathEscape(projectID), pathEscape(key))
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateConfig PATCHes the config, then GETs it back: the API's PATCH
// response body is empty on success, so it can't be used to populate the
// returned Config directly.
func (c *Client) UpdateConfig(ctx context.Context, projectID, key string, req UpdateConfigRequest) (*Config, error) {
	path := fmt.Sprintf("/v1/projects/%s/configs/%s", pathEscape(projectID), pathEscape(key))
	body := updateConfigRequest{
		Key:         req.Key,
		Description: req.Description,
		Role:        req.Role,
		Lifetime:    req.Lifetime,
		Type:        req.Type,
		TypeOptions: req.TypeOptions,
		Variations:  req.Variations,
		TagIDs:      req.TagIDs,
		Metrics:     req.Metrics,
		Hypothesis:  req.Hypothesis,
		Availability: &updateConfigAvailability{
			Server: req.Server,
			Client: req.Client,
		},
	}
	if err := c.do(ctx, http.MethodPatch, path, body, nil); err != nil {
		return nil, err
	}
	return c.GetConfig(ctx, projectID, req.Key)
}

type updateConfigMetricsRequest struct {
	Metrics []MetricAttachment `json:"metrics"`
}

func (c *Client) UpdateConfigMetrics(ctx context.Context, projectID, key string, metrics []MetricAttachment) (*Config, error) {
	path := fmt.Sprintf("/v1/projects/%s/configs/%s", pathEscape(projectID), pathEscape(key))
	if err := c.do(ctx, http.MethodPatch, path, updateConfigMetricsRequest{Metrics: metrics}, nil); err != nil {
		return nil, err
	}
	return c.GetConfig(ctx, projectID, key)
}

func (c *Client) DeleteConfig(ctx context.Context, projectID, key string) error {
	path := fmt.Sprintf("/v1/projects/%s/configs/%s", pathEscape(projectID), pathEscape(key))
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

type updateConfigTargetsRequest struct {
	EnvironmentID            string         `json:"environmentId"`
	DefaultValue             any            `json:"defaultValue"`
	Rules                    any            `json:"rules"`
	Prerequisites            []Prerequisite `json:"prerequisites,omitempty"`
	PrerequisitesNotMetValue *string        `json:"prerequisitesNotMetValue,omitempty"`
}

type UpdateConfigTargetsRequest struct {
	EnvironmentID            string
	DefaultValue             any
	Rules                    any
	Prerequisites            []Prerequisite
	PrerequisitesNotMetValue *string
}

// UpdateConfigTargets PUTs a config's targeting rules for one environment.
// There's no dedicated GET for a single target: callers should fetch the
// parent config (GetConfig) afterward and look up the matching entry in its
// Targets by environment ID, the same way Read works for this sub-resource.
func (c *Client) UpdateConfigTargets(ctx context.Context, projectID, configKey string, req UpdateConfigTargetsRequest) error {
	path := fmt.Sprintf("/v1/projects/%s/configs/%s/targets", pathEscape(projectID), pathEscape(configKey))
	body := updateConfigTargetsRequest{
		EnvironmentID:            req.EnvironmentID,
		DefaultValue:             req.DefaultValue,
		Rules:                    req.Rules,
		Prerequisites:            req.Prerequisites,
		PrerequisitesNotMetValue: req.PrerequisitesNotMetValue,
	}
	return c.do(ctx, http.MethodPut, path, body, nil)
}

func (c *Client) ListConfigs(ctx context.Context, projectID string) ([]Config, error) {
	var out []Config
	path := fmt.Sprintf("/v1/projects/%s/configs", pathEscape(projectID))
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type SegmentUsage struct {
	ConfigKey      string   `json:"configKey"`
	EnvironmentIDs []string `json:"environmentIds"`
}

type Segment struct {
	ID        string         `json:"id"`
	ProjectID string         `json:"projectId"`
	Key       string         `json:"key"`
	Name      string         `json:"name"`
	Kind      string         `json:"kind"`
	Groups    any            `json:"groups"`
	Overrides map[string]any `json:"overrides"`
	Usages    []SegmentUsage `json:"usages"`
	CreatedAt string         `json:"createdAt"`
	UpdatedAt string         `json:"updatedAt"`
}

type CreateSegmentRequest struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Groups    any    `json:"groups"`
	Overrides any    `json:"overrides,omitempty"`
}

type UpdateSegmentRequest struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Name      string `json:"name"`
	Groups    any    `json:"groups"`
	Overrides any    `json:"overrides"`
}

func (c *Client) CreateSegment(ctx context.Context, projectID string, req CreateSegmentRequest) (*Segment, error) {
	var out Segment
	path := fmt.Sprintf("/v1/projects/%s/segments", pathEscape(projectID))
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetSegment(ctx context.Context, projectID, key string) (*Segment, error) {
	var out Segment
	path := fmt.Sprintf("/v1/projects/%s/segments/%s", pathEscape(projectID), pathEscape(key))
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateSegment(ctx context.Context, projectID, key string, req UpdateSegmentRequest) (*Segment, error) {
	var out Segment
	path := fmt.Sprintf("/v1/projects/%s/segments/%s", pathEscape(projectID), pathEscape(key))
	if err := c.do(ctx, http.MethodPut, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteSegment(ctx context.Context, projectID, key string) error {
	path := fmt.Sprintf("/v1/projects/%s/segments/%s", pathEscape(projectID), pathEscape(key))
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
