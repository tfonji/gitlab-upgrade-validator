package checks

import (
	"context"
	"fmt"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// projectScopedFeature is one more variant of the same project-scoped
// list-count pattern, parameterized by category + toggle so merge
// requests, issues, labels, milestones, and wiki pages don't each need a
// bespoke struct — only the (name, endpoint, category, toggle) differ.
type projectScopedFeature struct {
	name     string
	endpoint string
	cat      Category
	toggle   func(cfg *config.Config) bool
}

func (c projectScopedFeature) Name() string                    { return c.name }
func (c projectScopedFeature) Category() Category              { return c.cat }
func (c projectScopedFeature) Critical() bool                  { return false }
func (c projectScopedFeature) Enabled(cfg *config.Config) bool { return c.toggle(cfg) }

func (c projectScopedFeature) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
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

func BuildFeatureChecks() []Check {
	mrToggle := func(cfg *config.Config) bool { return cfg.Categories.MergeRequests }
	issuesToggle := func(cfg *config.Config) bool { return cfg.Categories.Issues }
	wikiToggle := func(cfg *config.Config) bool { return cfg.Categories.Wiki }

	return []Check{
		projectScopedFeature{name: "merge requests listing", endpoint: "/merge_requests", cat: CategoryFeature, toggle: mrToggle},
		projectScopedFeature{name: "MR approval rules access", endpoint: "/approval_rules", cat: CategoryFeature, toggle: mrToggle},
		projectScopedFeature{name: "issues listing", endpoint: "/issues", cat: CategoryFeature, toggle: issuesToggle},
		projectScopedFeature{name: "issue labels access", endpoint: "/labels", cat: CategoryFeature, toggle: issuesToggle},
		projectScopedFeature{name: "milestones access", endpoint: "/milestones", cat: CategoryFeature, toggle: issuesToggle},
		projectScopedFeature{name: "wiki pages access", endpoint: "/wikis", cat: CategoryFeature, toggle: wikiToggle},
	}
}
