// Package report renders results for humans (terminal, HTML) and for
// pipelines (JSON, JUnit XML — the latter lets GitLab CI's native Test
// Reports feature render check results directly on the MR/pipeline page).
package report

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"os"
	"strings"

	"gitlab-upgrade-validator/internal/checks"
	"gitlab-upgrade-validator/internal/diff"
	"gitlab-upgrade-validator/internal/snapshot"
)

func WriteJSON(s *snapshot.Snapshot, path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func PrintTerminal(s *snapshot.Snapshot) {
	pass, fail, skip := 0, 0, 0
	for _, r := range s.Results {
		symbol := "✓"
		msg := r.Details
		switch r.Status {
		case checks.StatusFail:
			symbol = "✗"
			fail++
			if r.Err != "" {
				if msg != "" {
					msg += " — "
				}
				msg += r.Err
			}
		case checks.StatusSkipped:
			symbol = "-"
			skip++
		default:
			pass++
		}
		fmt.Printf("[%s] %-45s %s\n", symbol, r.Name, msg)
	}
	fmt.Println(strings.Repeat("=", 60))
	fmt.Printf("Overall: %s | Passed: %d | Failed: %d | Skipped: %d\n", s.OverallStatus(), pass, fail, skip)
}

// --- JUnit XML, for GitLab CI's `artifacts: reports: junit:` ---

type junitTestSuite struct {
	XMLName   xml.Name        `xml:"testsuite"`
	Name      string          `xml:"name,attr"`
	Tests     int             `xml:"tests,attr"`
	Failures  int             `xml:"failures,attr"`
	TestCases []junitTestCase `xml:"testcase"`
}

type junitTestCase struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	Time      float64       `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Content string `xml:",chardata"`
}

// --- HTML report, styled to match the gitlab-diff report family: dark
// header, status banner, stats-grid summary cards, collapsible per-
// category cards with expand/collapse, auto-expanded when they contain
// failures.

const sharedHTMLStyle = `
* { box-sizing: border-box; margin: 0; padding: 0; }
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; background: #f5f5f5; color: #333; font-size: 14px; }
header { background: #1a1a2e; color: white; padding: 20px 32px; display: flex; align-items: center; justify-content: space-between; }
header h1 { font-size: 20px; font-weight: 600; }
header .meta { font-size: 12px; color: #aaa; }
.status-banner { padding: 12px 32px; font-weight: 600; font-size: 14px; }
.status-banner.bad { background: #fdecea; color: #c0392b; border-left: 4px solid #c0392b; }
.status-banner.warn { background: #fff8e1; color: #856404; border-left: 4px solid #f0ad4e; }
.status-banner.clean { background: #e8f8f0; color: #1e8449; border-left: 4px solid #1e8449; }
.container { max-width: 1100px; margin: 24px auto; padding: 0 24px; }
.stats-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px,1fr)); gap: 16px; margin-bottom: 24px; }
.stats-card { background: white; border-radius: 8px; box-shadow: 0 1px 4px rgba(0,0,0,.08); padding: 16px 20px; }
.stats-card h3 { font-size: 11px; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; color: #888; margin-bottom: 12px; }
.stats-numbers { display: flex; gap: 24px; flex-wrap: wrap; }
.stats-num { text-align: center; }
.stats-num .val { font-size: 28px; font-weight: 700; line-height: 1; }
.stats-num .lbl { font-size: 11px; color: #888; margin-top: 3px; }
.stats-num.good .val { color: #1e8449; }
.stats-num.warn .val { color: #e67e22; }
.stats-num.bad .val { color: #c0392b; }
.stats-num.muted .val { color: #999; }
.summary-table { background: white; border-radius: 8px; box-shadow: 0 1px 4px rgba(0,0,0,.08); margin-bottom: 24px; overflow: hidden; }
.summary-table table { width: 100%; border-collapse: collapse; }
.summary-table th { background: #f8f8f8; text-align: left; padding: 10px 16px; font-weight: 600; font-size: 12px; text-transform: uppercase; letter-spacing: .05em; color: #666; border-bottom: 1px solid #eee; }
.summary-table td { padding: 10px 16px; border-bottom: 1px solid #f0f0f0; }
.summary-table tr:last-child td { border-bottom: none; }
.summary-table tr:hover td { background: #fafafa; }
.summary-table a { color: #1a73e8; text-decoration: none; font-weight: 500; }
.badge { padding: 2px 8px; border-radius: 12px; font-size: 11px; font-weight: 600; }
.badge.diff { background: #fdecea; color: #c0392b; }
.badge.match { background: #e8f8f0; color: #1e8449; }
.badge.warn { background: #fff3cd; color: #856404; }
.badge.info { background: #e3f2fd; color: #1565c0; }
.group-card { background: white; border-radius: 8px; box-shadow: 0 1px 4px rgba(0,0,0,.08); margin-bottom: 16px; overflow: hidden; }
.group-header { padding: 14px 20px; cursor: pointer; display: flex; align-items: center; justify-content: space-between; user-select: none; }
.group-header:hover { background: #fafafa; }
.group-header h2 { font-size: 15px; font-weight: 600; font-family: monospace; }
.group-header .badges { display: flex; gap: 8px; align-items: center; }
.chevron { transition: transform .2s; color: #999; }
.group-body { padding: 0 20px 16px; display: none; }
.group-body.open { display: block; }
.domain-row { display: flex; align-items: flex-start; padding: 6px 0; border-bottom: 1px solid #f5f5f5; gap: 16px; }
.domain-row:last-child { border-bottom: none; }
.domain-name { min-width: 260px; flex-shrink: 0; font-family: monospace; font-size: 13px; color: #555; word-break: break-word; }
.domain-status { flex: 1; min-width: 0; }
.status-match { color: #1e8449; }
.status-diff { color: #c0392b; }
.status-missing { color: #aaa; }
.diff-details { margin-top: 4px; background: #fafafa; border-radius: 4px; padding: 6px 10px; font-family: monospace; font-size: 12px; color: #555; }
.toggle-all { background: none; border: 1px solid #ddd; border-radius: 6px; padding: 6px 14px; font-size: 12px; cursor: pointer; color: #555; margin-bottom: 16px; }
.toggle-all:hover { background: #f5f5f5; }
.REGRESSED { color: #c0392b; font-weight: 700; }
.IMPROVED { color: #1e8449; font-weight: 700; }
.STILL_FAILING { color: #e0a800; font-weight: 700; }
.NEW, .REMOVED, .UNCHANGED { color: #999; font-weight: 700; }
`

const sharedHTMLScript = `
function toggleGroup(header) {
  const body = header.nextElementSibling;
  const chevron = header.querySelector('.chevron');
  const isOpen = body.classList.toggle('open');
  chevron.style.transform = isOpen ? 'rotate(180deg)' : '';
}
function toggleAll() {
  const bodies = document.querySelectorAll('.group-body');
  const chevrons = document.querySelectorAll('.chevron');
  const btn = document.querySelector('.toggle-all');
  const anyOpen = Array.from(bodies).some(b => b.classList.contains('open'));
  bodies.forEach(b => b.classList.toggle('open', !anyOpen));
  chevrons.forEach(c => c.style.transform = anyOpen ? '' : 'rotate(180deg)');
  btn.textContent = anyOpen ? 'Expand All' : 'Collapse All';
}
document.querySelectorAll('.group-card').forEach(card => {
  if (card.querySelector('.badge.diff')) {
    const body = card.querySelector('.group-body');
    const chevron = card.querySelector('.chevron');
    body.classList.add('open');
    chevron.style.transform = 'rotate(180deg)';
  }
});
`

const snapshotHTMLTmpl = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>GitLab Upgrade Validation Report</title>
<style>{{.Style}}</style>
</head>
<body>
<header>
  <h1>GitLab Upgrade Validation Report</h1>
  <div class="meta">{{.GitLabURL}} &nbsp;·&nbsp; {{.Label}} &nbsp;·&nbsp; Generated: {{.CapturedAt}}</div>
</header>

<div class="status-banner {{.BannerClass}}">{{.BannerText}}</div>

<div class="container">
  <div class="stats-grid">
    <div class="stats-card">
      <h3>Summary</h3>
      <div class="stats-numbers">
        <div class="stats-num good"><div class="val">{{.Passed}}</div><div class="lbl">Passed</div></div>
        <div class="stats-num bad"><div class="val">{{.Failed}}</div><div class="lbl">Failed</div></div>
        <div class="stats-num muted"><div class="val">{{.Skipped}}</div><div class="lbl">Skipped</div></div>
      </div>
      <div style="margin-top:12px;font-size:12px;color:#888">{{.Total}} check(s) across {{len .Categories}} categor{{if eq (len .Categories) 1}}y{{else}}ies{{end}}</div>
    </div>
    <div class="stats-card">
      <h3>GitLab Instance</h3>
      <div style="font-size:13px;line-height:2.2">
        <div><strong>Version:</strong> <span class="badge info">{{.GitLabVersion}}</span></div>
        <div><strong>Status:</strong> <span class="badge {{if eq .Status "DEGRADED"}}diff{{else}}match{{end}}">{{.Status}}</span></div>
      </div>
    </div>
  </div>

  <button class="toggle-all" onclick="toggleAll()">Expand All</button>

  {{range .Categories}}
  <div class="group-card">
    <div class="group-header" onclick="toggleGroup(this)">
      <h2>{{.Name}}</h2>
      <div class="badges">
        {{if .HasFailures}}<span class="badge diff">{{.FailCount}} failed</span>{{else}}<span class="badge match">ok</span>{{end}}
        <span class="chevron">▼</span>
      </div>
    </div>
    <div class="group-body">
      {{range .Checks}}
      <div class="domain-row">
        <div class="domain-name">{{.Name}}</div>
        <div class="domain-status">
          {{if eq (printf "%v" .Status) "PASS"}}<span class="status-match">✓ pass</span>
          {{else if eq (printf "%v" .Status) "SKIPPED"}}<span class="status-missing">- skipped</span>
          {{else}}<span class="status-diff">✗ fail</span>
          {{end}}
          {{if .Details}}<div class="diff-details">{{.Details}}{{if .Err}} — {{.Err}}{{end}}</div>
          {{else if .Err}}<div class="diff-details">{{.Err}}</div>{{end}}
        </div>
      </div>
      {{end}}
    </div>
  </div>
  {{end}}
</div>

<script>{{.Script}}</script>
</body>
</html>`

type categoryView struct {
	Name        string
	HasFailures bool
	FailCount   int
	Checks      []checks.Result
}

type snapshotView struct {
	GitLabURL, GitLabVersion, Label, CapturedAt, Status string
	BannerClass, BannerText                             string
	Total, Passed, Failed, Skipped                      int
	Categories                                          []categoryView
	Style                                               template.CSS
	Script                                              template.JS
}

// WriteHTML renders a single snapshot (i.e. a `validate` run) as a
// standalone HTML report, checks grouped into collapsible per-category
// cards, auto-expanded where failures exist.
func WriteHTML(s *snapshot.Snapshot, path string) error {
	view := snapshotView{
		GitLabURL:     s.GitLabURL,
		GitLabVersion: s.GitLabVersion,
		Label:         s.Label,
		CapturedAt:    s.CapturedAt.Format("2006-01-02 15:04:05 MST"),
		Status:        strings.ToUpper(s.OverallStatus()),
		Style:         template.CSS(sharedHTMLStyle),
		Script:        template.JS(sharedHTMLScript),
	}

	catOrder := []checks.Category{}
	catMap := map[checks.Category]*categoryView{}
	for _, r := range s.Results {
		view.Total++
		switch r.Status {
		case checks.StatusPass:
			view.Passed++
		case checks.StatusSkipped:
			view.Skipped++
		default:
			view.Failed++
		}
		cv, ok := catMap[r.Category]
		if !ok {
			cv = &categoryView{Name: string(r.Category)}
			catMap[r.Category] = cv
			catOrder = append(catOrder, r.Category)
		}
		cv.Checks = append(cv.Checks, r)
		if r.Status == checks.StatusFail {
			cv.HasFailures = true
			cv.FailCount++
		}
	}
	for _, c := range catOrder {
		view.Categories = append(view.Categories, *catMap[c])
	}

	switch s.OverallStatus() {
	case "healthy":
		view.BannerClass, view.BannerText = "clean", "✓ All checks passed"
	case "degraded":
		view.BannerClass, view.BannerText = "warn", fmt.Sprintf("⚠ %d non-critical check(s) failed — review required", view.Failed)
	default:
		view.BannerClass, view.BannerText = "bad", fmt.Sprintf("✗ %d check(s) failed, including critical — review required", view.Failed)
	}

	tmpl, err := template.New("snapshot").Parse(snapshotHTMLTmpl)
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return tmpl.Execute(f, view)
}

const deltaHTMLTmpl = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>GitLab Upgrade Comparison Report</title>
<style>{{.Style}}</style>
</head>
<body>
<header>
  <h1>GitLab Upgrade Comparison Report</h1>
  <div class="meta">{{.LabelBefore}} &rarr; {{.LabelAfter}}</div>
</header>

<div class="status-banner {{.BannerClass}}">{{.BannerText}}</div>

<div class="container">
  <div class="stats-grid">
    <div class="stats-card">
      <h3>Comparison Summary</h3>
      <div class="stats-numbers">
        <div class="stats-num bad"><div class="val">{{.Regressions}}</div><div class="lbl">Regressed</div></div>
        <div class="stats-num good"><div class="val">{{.Improved}}</div><div class="lbl">Improved</div></div>
        <div class="stats-num warn"><div class="val">{{.StillFailing}}</div><div class="lbl">Still Failing</div></div>
        <div class="stats-num muted"><div class="val">{{.Unchanged}}</div><div class="lbl">Unchanged</div></div>
      </div>
    </div>
  </div>

  <button class="toggle-all" onclick="toggleAll()">Expand All</button>

  {{range .Categories}}
  <div class="group-card">
    <div class="group-header" onclick="toggleGroup(this)">
      <h2>{{.Name}}</h2>
      <div class="badges">
        {{if .HasFailures}}<span class="badge diff">{{.FailCount}} regressed</span>{{else}}<span class="badge match">ok</span>{{end}}
        <span class="chevron">▼</span>
      </div>
    </div>
    <div class="group-body">
      {{range .Changes}}
      <div class="domain-row">
        <div class="domain-name">{{.Name}}</div>
        <div class="domain-status">
          <span class="{{.ChangeType}}">{{.ChangeType}}</span>
          <div class="diff-details">before: {{.Before}} &nbsp;→&nbsp; after: {{.After}}{{if .Details}} &nbsp;·&nbsp; {{.Details}}{{end}}</div>
        </div>
      </div>
      {{end}}
    </div>
  </div>
  {{end}}
</div>

<script>{{.Script}}</script>
</body>
</html>`

type deltaCategoryView struct {
	Name        string
	HasFailures bool
	FailCount   int
	Changes     []diff.ResultChange
}

type deltaView struct {
	LabelBefore, LabelAfter                        string
	BannerClass, BannerText                        string
	Regressions, Improved, StillFailing, Unchanged int
	Categories                                     []deltaCategoryView
	Style                                          template.CSS
	Script                                         template.JS
}

// WriteDeltaHTML renders a `compare` result as a standalone HTML report,
// changes grouped into collapsible per-category cards, auto-expanded
// where regressions exist.
func WriteDeltaHTML(d *diff.Delta, path string) error {
	view := deltaView{
		LabelBefore: d.LabelBefore,
		LabelAfter:  d.LabelAfter,
		Regressions: d.Regressions,
		Style:       template.CSS(sharedHTMLStyle),
		Script:      template.JS(sharedHTMLScript),
	}

	catOrder := []checks.Category{}
	catMap := map[checks.Category]*deltaCategoryView{}
	for _, c := range d.Changes {
		switch c.ChangeType {
		case diff.Improved:
			view.Improved++
		case diff.StillFail:
			view.StillFailing++
		case diff.Unchanged:
			view.Unchanged++
		}
		cv, ok := catMap[c.Category]
		if !ok {
			cv = &deltaCategoryView{Name: string(c.Category)}
			catMap[c.Category] = cv
			catOrder = append(catOrder, c.Category)
		}
		cv.Changes = append(cv.Changes, c)
		if c.ChangeType == diff.Regressed {
			cv.HasFailures = true
			cv.FailCount++
		}
	}
	for _, c := range catOrder {
		view.Categories = append(view.Categories, *catMap[c])
	}

	if d.Regressions > 0 {
		view.BannerClass, view.BannerText = "bad", fmt.Sprintf("✗ %d regression(s) found — review required", d.Regressions)
	} else {
		view.BannerClass, view.BannerText = "clean", "✓ No regressions found"
	}

	tmpl, err := template.New("delta").Parse(deltaHTMLTmpl)
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return tmpl.Execute(f, view)
}

func WriteJUnit(s *snapshot.Snapshot, path string) error {
	suite := junitTestSuite{Name: "gitlab-upgrade-validator", Tests: len(s.Results)}
	for _, r := range s.Results {
		tc := junitTestCase{
			Name:      r.Name,
			Classname: string(r.Category),
			Time:      r.Duration.Seconds(),
		}
		if r.Status == checks.StatusFail {
			suite.Failures++
			tc.Failure = &junitFailure{Message: r.Details, Content: r.Err}
		}
		suite.TestCases = append(suite.TestCases, tc)
	}

	out, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), out...), 0644)
}
