// Package worker runs checks concurrently, same pattern as gitlab-diff's
// worker pool, instead of the old script's fully sequential test_* calls.
package worker

import (
	"context"
	"sync"

	"gitlab-upgrade-validator/internal/checks"
	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

// RunAll executes all enabled checks concurrently (bounded by concurrency)
// and returns results in a stable, deterministic order (sorted by name by
// the caller/reporter — this just guarantees no partial/racy slice writes).
func RunAll(ctx context.Context, all []checks.Check, client *gitlabclient.Client, cfg *config.Config, concurrency int) []checks.Result {
	enabled := make([]checks.Check, 0, len(all))
	for _, c := range all {
		if c.Enabled(cfg) {
			enabled = append(enabled, c)
		}
	}

	results := make([]checks.Result, len(enabled))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, c := range enabled {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, c checks.Check) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = checks.Run(ctx, c, client, cfg)
		}(i, c)
	}
	wg.Wait()
	return results
}
