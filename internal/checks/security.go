package checks

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitlab-upgrade-validator/internal/config"
	"gitlab-upgrade-validator/internal/gitlabclient"
)

type HTTPSEnforcementCheck struct{}

func (HTTPSEnforcementCheck) Name() string                    { return "HTTPS enforcement" }
func (HTTPSEnforcementCheck) Category() Category              { return CategorySecurity }
func (HTTPSEnforcementCheck) Critical() bool                  { return true }
func (HTTPSEnforcementCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Security }

func (HTTPSEnforcementCheck) Run(_ context.Context, _ *gitlabclient.Client, cfg *config.Config) Result {
	res := Result{Name: "HTTPS enforcement", Category: CategorySecurity, Critical: true}
	if strings.HasPrefix(cfg.GitLab.URL, "https://") {
		res.Status = StatusPass
		res.Details = "GitLab URL uses HTTPS"
	} else {
		res.Status = StatusFail
		res.Details = "GitLab URL is not HTTPS: " + cfg.GitLab.URL
	}
	return res
}

type SecurityHeadersCheck struct{}

func (SecurityHeadersCheck) Name() string                    { return "security headers present" }
func (SecurityHeadersCheck) Category() Category              { return CategorySecurity }
func (SecurityHeadersCheck) Critical() bool                  { return false }
func (SecurityHeadersCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Security }

func (SecurityHeadersCheck) Run(ctx context.Context, _ *gitlabclient.Client, cfg *config.Config) Result {
	res := Result{Name: "security headers present", Category: CategorySecurity}
	httpClient := &http.Client{
		Timeout:   time.Duration(cfg.Timeout) * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.GitLab.InsecureTLS}},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, cfg.GitLab.URL, nil)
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

	interesting := []string{"Strict-Transport-Security", "X-Content-Type-Options", "X-Frame-Options", "Content-Security-Policy"}
	found := []string{}
	for _, h := range interesting {
		if resp.Header.Get(h) != "" {
			found = append(found, h)
		}
	}
	if len(found) == 0 {
		res.Status = StatusFail
		res.Details = "no security headers detected"
		return res
	}
	res.Status = StatusPass
	res.Details = fmt.Sprintf("found %d/%d expected headers: %s", len(found), len(interesting), strings.Join(found, ", "))
	return res
}

// SSLCertValidityCheck dials the host directly via crypto/tls to inspect
// the certificate's expiry — native Go instead of shelling out to
// `openssl s_client`, which the old script depended on being installed.
type SSLCertValidityCheck struct{}

func (SSLCertValidityCheck) Name() string                    { return "SSL certificate validity" }
func (SSLCertValidityCheck) Category() Category              { return CategorySecurity }
func (SSLCertValidityCheck) Critical() bool                  { return false }
func (SSLCertValidityCheck) Enabled(cfg *config.Config) bool { return cfg.Categories.Security }

func (SSLCertValidityCheck) Run(ctx context.Context, _ *gitlabclient.Client, cfg *config.Config) Result {
	res := Result{Name: "SSL certificate validity", Category: CategorySecurity}
	if !strings.HasPrefix(cfg.GitLab.URL, "https://") {
		res.Status = StatusSkipped
		res.Details = "not HTTPS, skipping cert check"
		return res
	}
	u, err := url.Parse(cfg.GitLab.URL)
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "443"
	}

	dialer := &net.Dialer{Timeout: time.Duration(cfg.Timeout) * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(host, port), &tls.Config{
		InsecureSkipVerify: cfg.GitLab.InsecureTLS,
		ServerName:         host,
	})
	if err != nil {
		res.Status = StatusFail
		res.Err = err.Error()
		return res
	}
	defer conn.Close()

	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		res.Status = StatusFail
		res.Details = "no certificate presented"
		return res
	}
	expiry := certs[0].NotAfter
	daysLeft := int(time.Until(expiry).Hours() / 24)

	if daysLeft > 30 {
		res.Status = StatusPass
		res.Details = fmt.Sprintf("valid for %d more days (expires %s)", daysLeft, expiry.Format("2006-01-02"))
	} else {
		res.Status = StatusFail
		res.Details = fmt.Sprintf("expires in %d days (%s)", daysLeft, expiry.Format("2006-01-02"))
	}
	return res
}

func BuildSecurityChecks() []Check {
	return []Check{HTTPSEnforcementCheck{}, SecurityHeadersCheck{}, SSLCertValidityCheck{}}
}
