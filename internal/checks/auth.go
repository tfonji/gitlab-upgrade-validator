package checks

import (
	"context"
	"fmt"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// APITokenAuthCheck confirms the configured PAT authenticates successfully.
type APITokenAuthCheck struct{}

func (APITokenAuthCheck) Name() string                    { return "API token authentication" }
func (APITokenAuthCheck) Category() Category              { return CategoryAuth }
func (APITokenAuthCheck) Critical() bool                  { return true }
func (APITokenAuthCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Auth }

func (APITokenAuthCheck) Run(ctx context.Context, client *gitlabclient.Client, _ *config.Config) Result {
	res := Result{Name: "API token authentication", Category: CategoryAuth, Critical: true}
	var user struct {
		Username string `json:"username"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if err := client.Get(ctx, "user", &user); err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("authenticated as %s (admin: %v)", user.Username, user.IsAdmin)
	return res
}

// VersionEndpointCheck validates the authenticated /api/v4/version endpoint
// and captures the version string for the caller to attach to the Snapshot.
type VersionEndpointCheck struct{}

func (VersionEndpointCheck) Name() string                    { return "API version endpoint" }
func (VersionEndpointCheck) Category() Category              { return CategoryHealth }
func (VersionEndpointCheck) Critical() bool                  { return true }
func (VersionEndpointCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Health }

func (VersionEndpointCheck) Run(ctx context.Context, client *gitlabclient.Client, _ *config.Config) Result {
	res := Result{Name: "API version endpoint", Category: CategoryHealth, Critical: true}
	v, err := client.GetVersion(ctx)
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("version: %s", v)
	return res
}

func BuildAuthChecks() []Check {
	return []Check{APITokenAuthCheck{}, VersionEndpointCheck{}}
}
