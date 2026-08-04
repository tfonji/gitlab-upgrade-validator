package checks

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"time"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// ContainerRegistryEndpointCheck pings gitlab.registry_url directly. Fixes
// the old script's bug where it referenced an undefined $CI_REGISTRY —
// this is now a real, required config value (skips cleanly if unset
// rather than failing on an undefined variable).
type ContainerRegistryEndpointCheck struct{}

func (ContainerRegistryEndpointCheck) Name() string       { return "container registry endpoint" }
func (ContainerRegistryEndpointCheck) Category() Category { return CategoryRegistry }
func (ContainerRegistryEndpointCheck) Critical() bool     { return false }
func (ContainerRegistryEndpointCheck) Enabled(cfg *config.Config) bool {
	return cfg.Categories.ContainerRegistry
}

func (ContainerRegistryEndpointCheck) Run(ctx context.Context, _ *gitlabclient.Client, cfg *config.Config) Result {
	res := Result{Name: "container registry endpoint", Category: CategoryRegistry}
	if cfg.GitLab.RegistryURL == "" {
		res.Status = StatusSkipped
		res.Details = "gitlab.registry_url not configured"
		return res
	}
	httpClient := &http.Client{
		Timeout:   time.Duration(cfg.Timeout) * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.GitLab.InsecureTLS}},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.GitLab.RegistryURL+"/v2/", nil)
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	defer resp.Body.Close()
	// Docker Registry v2 API returns 200 or 401 (auth challenge) when alive —
	// both indicate the registry is up and responding correctly.
	if resp.StatusCode == 200 || resp.StatusCode == 401 {
		res.Status = StatusPass
		res.Details = fmt.Sprintf("registry responded HTTP %d", resp.StatusCode)
		return res
	}
	res.Status = StatusFail
	res.Details = fmt.Sprintf("unexpected HTTP %d", resp.StatusCode)
	return res
}

func BuildRegistryChecks() []Check {
	return []Check{
		ContainerRegistryEndpointCheck{},
		projectScopedRegistry{name: "registry repositories listing", endpoint: "/registry/repositories", cat: CategoryRegistry, toggle: func(cfg *config.Config) bool { return cfg.Categories.ContainerRegistry }},
		projectScopedRegistry{name: "package registry access", endpoint: "/packages", cat: CategoryRegistry, toggle: func(cfg *config.Config) bool { return cfg.Categories.PackageRegistry }},
	}
}

type projectScopedRegistry struct {
	name     string
	endpoint string
	cat      Category
	toggle   func(cfg *config.Config) bool
}

func (c projectScopedRegistry) Name() string                    { return c.name }
func (c projectScopedRegistry) Category() Category              { return c.cat }
func (c projectScopedRegistry) Critical() bool                  { return false }
func (c projectScopedRegistry) Enabled(cfg *config.Config) bool { return c.toggle(cfg) }

func (c projectScopedRegistry) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject(c.name, c.cat)
	}
	res := Result{Name: c.name, Category: c.cat}
	count, err := client.CountAll(ctx, fmt.Sprintf("projects/%s%s", cfg.TestProjectID, c.endpoint))
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("found %d item(s)", count)
	return res
}
