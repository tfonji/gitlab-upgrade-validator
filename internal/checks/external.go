package checks

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"time"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// ExternalConnectivityCheck validates reachability + auth for one entry in
// config.ExternalEndpoints. One Check implementation covers Aqua, Nexus,
// SonarQube, AAP, and anything else added to the YAML list later — no new
// Go code needed per system, unlike the old script's hardcoded
// test_external_integrations().
type ExternalConnectivityCheck struct {
	Endpoint config.ExternalEndpoint
}

func (c ExternalConnectivityCheck) Name() string {
	return fmt.Sprintf("external connectivity: %s", c.Endpoint.Name)
}
func (c ExternalConnectivityCheck) Category() Category { return CategoryExternal }
func (c ExternalConnectivityCheck) Critical() bool     { return c.Endpoint.Critical }

func (c ExternalConnectivityCheck) Enabled(cfg *config.Config) bool {
	return cfg.Categories.ExternalConnectivity
}

func (c ExternalConnectivityCheck) Run(ctx context.Context, _ *gitlabclient.Client, _ *config.Config) Result {
	ep := c.Endpoint
	base := Result{Name: c.Name(), Category: c.Category(), Critical: c.Critical()}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.URL, nil)
	if err != nil {
		base.Status = StatusFail
		base.Err = err.Error()
		return base
	}

	switch ep.Auth.Type {
	case config.AuthBearer:
		req.Header.Set("Authorization", "Bearer "+os.Getenv(ep.Auth.TokenEnv))
	case config.AuthHeader:
		req.Header.Set(ep.Auth.HeaderName, os.Getenv(ep.Auth.TokenEnv))
	case config.AuthBasic:
		req.SetBasicAuth(os.Getenv(ep.Auth.UsernameEnv), os.Getenv(ep.Auth.PasswordEnv))
	case config.AuthNone, "":
		// no auth
	}

	client := &http.Client{
		Timeout: time.Duration(ep.TimeoutSeconds) * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: false}, // set true only via explicit future flag if needed
		},
	}

	resp, err := client.Do(req)
	if err != nil {
		base.Status = StatusFail
		base.Err = err.Error()
		return base
	}
	defer resp.Body.Close()

	if resp.StatusCode != ep.ExpectedStatus {
		base.Status = StatusFail
		base.Details = fmt.Sprintf("expected HTTP %d, got %d", ep.ExpectedStatus, resp.StatusCode)
		return base
	}

	base.Status = StatusPass
	base.Details = fmt.Sprintf("HTTP %d from %s", resp.StatusCode, ep.URL)
	return base
}

// BuildExternalChecks converts config.ExternalEndpoints into Check instances.
func BuildExternalChecks(cfg *config.Config) []Check {
	out := make([]Check, 0, len(cfg.ExternalEndpoints))
	for _, ep := range cfg.ExternalEndpoints {
		out = append(out, ExternalConnectivityCheck{Endpoint: ep})
	}
	return out
}
