package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/alecthomas/kong"

	"gitlab-upgrade-validator/internal/checks"
	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/diff"
	"gitlab-upgrade-validator/internal/gitlabclient"
	"gitlab-upgrade-validator/internal/report"
	"gitlab-upgrade-validator/internal/snapshot"
	"gitlab-upgrade-validator/internal/worker"
)

// Exit codes match the old script's convention so any existing pipeline
// logic branching on $? keeps working: 0 healthy, 1 degraded, 2 unhealthy,
// 3 unknown/error.
const (
	exitHealthy   = 0
	exitDegraded  = 1
	exitUnhealthy = 2
	exitError     = 3
)

var CLI struct {
	Validate struct {
		Config         string `help:"Path to config YAML" required:""`
		Label          string `help:"Label for this run, e.g. prod-post-upgrade" default:"validate"`
		OutDir         string `help:"Directory for output artifacts" default:"./results"`
		Concurrency    int    `help:"Max concurrent checks" default:"8"`
		JSON           bool   `help:"Also write results.json"`
		JUnit          bool   `help:"Also write junit.xml (for GitLab CI Test Reports)"`
		HTML           bool   `help:"Also write report.html"`
		FailOnDegraded bool   `help:"Exit non-zero even on non-critical failures"`
	} `cmd:"" help:"Run smoke-test checks against a live instance."`

	Snapshot struct {
		Config      string `help:"Path to config YAML" required:""`
		Label       string `help:"Label for this snapshot, e.g. preprod-pre-upgrade" required:""`
		Out         string `help:"Output snapshot file path" required:""`
		Concurrency int    `help:"Max concurrent checks" default:"8"`
	} `cmd:"" help:"Capture a state snapshot for later comparison."`

	Compare struct {
		Before string `help:"Path to 'before' snapshot JSON" required:""`
		After  string `help:"Path to 'after' snapshot JSON" required:""`
		Out    string `help:"Output delta JSON path" default:""`
		HTML   string `help:"Output delta HTML report path" default:""`
	} `cmd:"" help:"Diff two snapshots and report regressions."`
}

func main() {
	ctx := kong.Parse(&CLI, kong.Name("gitlab-upgrade-validator"))
	var code int
	switch ctx.Command() {
	case "validate":
		code = runValidate()
	case "snapshot":
		code = runSnapshot()
	case "compare":
		code = runCompare()
	default:
		fmt.Fprintln(os.Stderr, "unknown command")
		code = exitError
	}
	os.Exit(code)
}

func loadClient(cfgPath string) (*config.Config, *gitlabclient.Client, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, nil, err
	}
	client := gitlabclient.New(cfg.GitLab.URL, cfg.Token(), cfg.Timeout, cfg.RetryCount, cfg.GitLab.InsecureTLS)
	return cfg, client, nil
}

func buildAllChecks(cfg *config.Config) []checks.Check {
	all := checks.Registry()
	all = append(all, checks.BuildExternalChecks(cfg)...)
	return all
}

func runValidate() int {
	cfg, client, err := loadClient(CLI.Validate.Config)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return exitError
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	results := worker.RunAll(ctx, buildAllChecks(cfg), client, cfg, CLI.Validate.Concurrency)
	version, _ := client.GetVersion(ctx)
	snap := &snapshot.Snapshot{
		CapturedAt:    time.Now(),
		Label:         CLI.Validate.Label,
		GitLabURL:     cfg.GitLab.URL,
		GitLabVersion: version,
		Results:       results,
	}

	os.MkdirAll(CLI.Validate.OutDir, 0755)
	report.PrintTerminal(snap)

	if CLI.Validate.JSON {
		_ = report.WriteJSON(snap, CLI.Validate.OutDir+"/results.json")
	}
	if CLI.Validate.JUnit {
		_ = report.WriteJUnit(snap, CLI.Validate.OutDir+"/junit.xml")
	}
	if CLI.Validate.HTML {
		_ = report.WriteHTML(snap, CLI.Validate.OutDir+"/report.html")
	}

	switch snap.OverallStatus() {
	case "healthy":
		return exitHealthy
	case "degraded":
		if CLI.Validate.FailOnDegraded {
			return exitDegraded
		}
		return exitHealthy
	case "unhealthy":
		return exitUnhealthy
	default:
		return exitError
	}
}

func runSnapshot() int {
	cfg, client, err := loadClient(CLI.Snapshot.Config)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return exitError
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	results := worker.RunAll(ctx, buildAllChecks(cfg), client, cfg, CLI.Snapshot.Concurrency)
	version, _ := client.GetVersion(ctx)
	snap := &snapshot.Snapshot{
		CapturedAt:    time.Now(),
		Label:         CLI.Snapshot.Label,
		GitLabURL:     cfg.GitLab.URL,
		GitLabVersion: version,
		Results:       results,
	}
	if err := snapshot.Save(snap, CLI.Snapshot.Out); err != nil {
		fmt.Fprintln(os.Stderr, "error saving snapshot:", err)
		return exitError
	}
	fmt.Printf("Snapshot saved: %s (%s)\n", CLI.Snapshot.Out, snap.OverallStatus())
	return exitHealthy
}

func runCompare() int {
	before, err := snapshot.Load(CLI.Compare.Before)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error loading before snapshot:", err)
		return exitError
	}
	after, err := snapshot.Load(CLI.Compare.After)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error loading after snapshot:", err)
		return exitError
	}

	delta := diff.Compare(before, after)
	fmt.Printf("Comparing %s -> %s\n", delta.LabelBefore, delta.LabelAfter)
	for _, c := range delta.Changes {
		if c.ChangeType == diff.Unchanged {
			continue
		}
		fmt.Printf("[%s] %s (%s -> %s) %s\n", c.ChangeType, c.Name, c.Before, c.After, c.Details)
	}
	fmt.Printf("Regressions: %d\n", delta.Regressions)

	if CLI.Compare.Out != "" {
		data, _ := jsonMarshal(delta)
		os.WriteFile(CLI.Compare.Out, data, 0644)
	}
	if CLI.Compare.HTML != "" {
		_ = report.WriteDeltaHTML(delta, CLI.Compare.HTML)
	}

	if delta.Regressions > 0 {
		return exitUnhealthy
	}
	return exitHealthy
}

func jsonMarshal(v interface{}) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}
