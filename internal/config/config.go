// Package config defines the YAML-driven configuration for the validator.
// Nothing environment-specific is hardcoded (mirrors project-analysis's
// config.example.yaml approach) so the same binary works across
// preprod/prod, and across different internal GitLab instances.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config is the root configuration object loaded from --config.
type Config struct {
	GitLab            GitLabConfig       `yaml:"gitlab"`
	TestProjectID     string             `yaml:"test_project_id"`
	Timeout           int                `yaml:"timeout_seconds"`
	RetryCount        int                `yaml:"retry_count"`
	Categories        CategoryToggles    `yaml:"categories"`
	ExternalEndpoints []ExternalEndpoint `yaml:"external_endpoints"`
	Notifications     Notifications      `yaml:"notifications"`
}

type GitLabConfig struct {
	URL         string `yaml:"url"`
	TokenEnv    string `yaml:"token_env"` // env var name holding the PAT, never the token itself
	InsecureTLS bool   `yaml:"insecure_tls"`
	RegistryURL string `yaml:"registry_url"` // container registry hostname, e.g. registry.example.com — optional, enables container registry endpoint check
}

// CategoryToggles lets a pipeline enable/disable groups of checks without
// editing code, same spirit as the old script's TEST_* env vars but
// centralized in one place instead of scattered across 8 env vars.
type CategoryToggles struct {
	Health               bool `yaml:"health"`
	Auth                 bool `yaml:"auth"`
	Repository           bool `yaml:"repository"`
	CICD                 bool `yaml:"cicd"`
	ContainerRegistry    bool `yaml:"container_registry"`
	PackageRegistry      bool `yaml:"package_registry"`
	MergeRequests        bool `yaml:"merge_requests"`
	Issues               bool `yaml:"issues"`
	Wiki                 bool `yaml:"wiki"`
	Security             bool `yaml:"security"`
	Backup               bool `yaml:"backup"`
	Integrations         bool `yaml:"integrations"`
	ExternalConnectivity bool `yaml:"external_connectivity"`
}

// AuthType enumerates supported auth mechanisms for external endpoints.
type AuthType string

const (
	AuthNone   AuthType = "none"
	AuthBearer AuthType = "bearer"
	AuthHeader AuthType = "header"
	AuthBasic  AuthType = "basic"
)

// ExternalEndpoint describes a third-party system (Aqua, Nexus, SonarQube,
// Ansible Automation Platform, etc.) whose connectivity should be validated
// alongside GitLab itself. This is data, not code, so adding a new
// dependency never requires a new Go function.
type ExternalEndpoint struct {
	Name           string  `yaml:"name"`
	URL            string  `yaml:"url"`
	Auth           AuthCfg `yaml:"auth"`
	ExpectedStatus int     `yaml:"expected_status"`
	TimeoutSeconds int     `yaml:"timeout_seconds"`
	Critical       bool    `yaml:"critical"`
}

type AuthCfg struct {
	Type        AuthType `yaml:"type"`
	TokenEnv    string   `yaml:"token_env"`
	HeaderName  string   `yaml:"header_name"`
	UsernameEnv string   `yaml:"username_env"`
	PasswordEnv string   `yaml:"password_env"`
}

type Notifications struct {
	SlackWebhookEnv string `yaml:"slack_webhook_env"`
}

// Load reads and validates a YAML config file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	if cfg.Timeout == 0 {
		cfg.Timeout = 30
	}
	if cfg.RetryCount == 0 {
		cfg.RetryCount = 2
	}
	if cfg.GitLab.URL == "" {
		return nil, fmt.Errorf("gitlab.url is required")
	}
	if cfg.GitLab.TokenEnv == "" {
		return nil, fmt.Errorf("gitlab.token_env is required (name of env var holding the token)")
	}
	if os.Getenv(cfg.GitLab.TokenEnv) == "" {
		return nil, fmt.Errorf("env var %s (gitlab.token_env) is not set", cfg.GitLab.TokenEnv)
	}

	for i, ep := range cfg.ExternalEndpoints {
		if ep.Name == "" || ep.URL == "" {
			return nil, fmt.Errorf("external_endpoints[%d]: name and url are required", i)
		}
		if ep.ExpectedStatus == 0 {
			cfg.ExternalEndpoints[i].ExpectedStatus = 200
		}
		if ep.TimeoutSeconds == 0 {
			cfg.ExternalEndpoints[i].TimeoutSeconds = cfg.Timeout
		}
	}

	return &cfg, nil
}

// Token resolves the GitLab API token from the configured env var.
func (c *Config) Token() string {
	return os.Getenv(c.GitLab.TokenEnv)
}
