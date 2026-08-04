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

// --- HTML report ---

const snapshotHTMLTmpl = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<title>GitLab Upgrade Validation Report</title>
<style>
body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;margin:0;padding:20px;background:linear-gradient(135deg,#667eea 0%,#764ba2 100%);min-height:100vh;}
.container{max-width:1100px;margin:0 auto;background:#fff;border-radius:12px;box-shadow:0 10px 30px rgba(0,0,0,.2);overflow:hidden;}
.header{background:linear-gradient(135deg,#2c3e50 0%,#3498db 100%);color:#fff;padding:32px 40px;}
.header h1{margin:0 0 6px;font-size:2rem;}
.header p{margin:2px 0;opacity:.9;}
.content{padding:32px 40px;}
.summary{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:20px;margin-bottom:32px;}
.card{padding:20px;border-radius:8px;border-left:5px solid #007bff;background:#f8f9fa;}
.card.healthy{border-left-color:#28a745;background:#d4edda;}
.card.degraded{border-left-color:#ffc107;background:#fff3cd;}
.card.unhealthy{border-left-color:#dc3545;background:#f8d7da;}
.card h3{margin:0 0 8px;font-size:.85rem;text-transform:uppercase;color:#555;}
.card .num{font-size:2rem;font-weight:700;}
table{width:100%;border-collapse:collapse;}
th,td{padding:10px 12px;text-align:left;border-bottom:1px solid #e9ecef;font-size:.9rem;}
th{background:#f8f9fa;}
.pass{color:#28a745;font-weight:700;}
.fail{color:#dc3545;font-weight:700;}
.cat{display:inline-block;padding:2px 8px;border-radius:4px;background:#eef;font-size:.75rem;}
</style>
</head>
<body>
<div class="container">
  <div class="header">
    <h1>GitLab Upgrade Validation Report</h1>
    <p><strong>Instance:</strong> {{.GitLabURL}}</p>
    <p><strong>Label:</strong> {{.Label}}</p>
    <p><strong>Captured:</strong> {{.CapturedAt}}</p>
  </div>
  <div class="content">
    <div class="summary">
      <div class="card {{.StatusClass}}"><h3>Overall</h3><div class="num">{{.Status}}</div></div>
      <div class="card"><h3>Total</h3><div class="num">{{.Total}}</div></div>
      <div class="card healthy"><h3>Passed</h3><div class="num">{{.Passed}}</div></div>
      <div class="card unhealthy"><h3>Failed</h3><div class="num">{{.Failed}}</div></div>
      <div class="card"><h3>Skipped</h3><div class="num">{{.Skipped}}</div></div>
    </div>
    <table>
      <thead><tr><th>Check</th><th>Category</th><th>Status</th><th>Details</th></tr></thead>
      <tbody>
      {{range .Results}}
        <tr>
          <td>{{.Name}}</td>
          <td><span class="cat">{{.Category}}</span></td>
          <td class="{{if eq (printf "%v" .Status) "PASS"}}pass{{else}}fail{{end}}">{{.Status}}</td>
          <td>{{.Details}} {{.Err}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>
  </div>
</div>
</body>
</html>`

type snapshotView struct {
	GitLabURL, Label, CapturedAt, Status, StatusClass string
	Total, Passed, Failed, Skipped                    int
	Results                                           []checks.Result
}

// WriteHTML renders a single snapshot (i.e. a `validate` run) as a
// standalone HTML report, same spirit as the old script's report but
// generated from a Go template instead of an inline Python heredoc.
func WriteHTML(s *snapshot.Snapshot, path string) error {
	view := snapshotView{
		GitLabURL:   s.GitLabURL,
		Label:       s.Label,
		CapturedAt:  s.CapturedAt.Format("2006-01-02 15:04:05 MST"),
		Status:      strings.ToUpper(s.OverallStatus()),
		StatusClass: s.OverallStatus(),
		Results:     s.Results,
	}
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
<title>GitLab Upgrade Comparison Report</title>
<style>
body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;margin:0;padding:20px;background:linear-gradient(135deg,#667eea 0%,#764ba2 100%);min-height:100vh;}
.container{max-width:1100px;margin:0 auto;background:#fff;border-radius:12px;box-shadow:0 10px 30px rgba(0,0,0,.2);overflow:hidden;}
.header{background:linear-gradient(135deg,#2c3e50 0%,#3498db 100%);color:#fff;padding:32px 40px;}
.content{padding:32px 40px;}
table{width:100%;border-collapse:collapse;}
th,td{padding:10px 12px;text-align:left;border-bottom:1px solid #e9ecef;font-size:.9rem;}
th{background:#f8f9fa;}
.REGRESSED{color:#dc3545;font-weight:700;}
.IMPROVED{color:#28a745;font-weight:700;}
.STILL_FAILING{color:#e0a800;font-weight:700;}
.NEW,.REMOVED{color:#6c757d;font-weight:700;}
.banner{padding:16px 40px;font-weight:700;}
.banner.ok{background:#d4edda;color:#155724;}
.banner.bad{background:#f8d7da;color:#721c24;}
</style>
</head>
<body>
<div class="container">
  <div class="header"><h1>GitLab Upgrade Comparison</h1><p>{{.LabelBefore}} &rarr; {{.LabelAfter}}</p></div>
  <div class="banner {{if gt .Regressions 0}}bad{{else}}ok{{end}}">
    {{if gt .Regressions 0}}{{.Regressions}} regression(s) found{{else}}No regressions found{{end}}
  </div>
  <div class="content">
    <table>
      <thead><tr><th>Check</th><th>Category</th><th>Change</th><th>Before</th><th>After</th><th>Details</th></tr></thead>
      <tbody>
      {{range .Changes}}
        <tr>
          <td>{{.Name}}</td>
          <td>{{.Category}}</td>
          <td class="{{.ChangeType}}">{{.ChangeType}}</td>
          <td>{{.Before}}</td>
          <td>{{.After}}</td>
          <td>{{.Details}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>
  </div>
</div>
</body>
</html>`

// WriteDeltaHTML renders a `compare` result as a standalone HTML report.
func WriteDeltaHTML(d *diff.Delta, path string) error {
	tmpl, err := template.New("delta").Parse(deltaHTMLTmpl)
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return tmpl.Execute(f, d)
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
