package checks

import (
	"context"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// ProjectExportCheck confirms a project export can be initiated. Note:
// this actually triggers a real export job on the target instance every
// run — same behavior as the old script. Non-critical since export
// capacity/queueing issues shouldn't fail the whole upgrade validation.
type ProjectExportCheck struct{}

func (ProjectExportCheck) Name() string                    { return "project export initiation" }
func (ProjectExportCheck) Category() Category              { return CategoryBackup }
func (ProjectExportCheck) Critical() bool                  { return false }
func (ProjectExportCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Backup }

func (ProjectExportCheck) Run(ctx context.Context, client *gitlabclient.Client, cfg *config.Config) Result {
	if cfg.TestProjectID == "" {
		return skipNoProject("project export initiation", CategoryBackup)
	}
	res := Result{Name: "project export initiation", Category: CategoryBackup}
	endpoint := "projects/" + cfg.TestProjectID + "/export"
	if err := client.Post(ctx, endpoint, "{}", nil); err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	res.Status = StatusPass
	res.Details = "export initiated"
	return res
}

func BuildBackupChecks() []Check {
	// Note: repository archive capability is intentionally NOT duplicated
	// here — RepoArchiveCheck in repository.go already covers it. The old
	// script tested archive capability twice (once under "repository",
	// once under "backup"); one check is enough.
	return []Check{ProjectExportCheck{}}
}

func BuildIntegrationChecks() []Check {
	toggle := func(cfg *config.Config) bool { return cfg.Categories.Integrations }
	return []Check{
		projectScopedFeature{name: "project integrations access", endpoint: "/integrations", cat: CategoryFeature, toggle: toggle},
		projectScopedFeature{name: "webhooks access", endpoint: "/hooks", cat: CategoryFeature, toggle: toggle},
	}
}

func BuildAllExtras() []Check {
	var all []Check
	all = append(all, BuildAuthChecks()...)
	all = append(all, BuildRepositoryChecks()...)
	all = append(all, BuildCICDChecks()...)
	all = append(all, BuildRegistryChecks()...)
	all = append(all, BuildFeatureChecks()...)
	all = append(all, BuildSecurityChecks()...)
	all = append(all, BuildBackupChecks()...)
	all = append(all, BuildIntegrationChecks()...)
	return all
}
