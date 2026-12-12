// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package clipboard

import (
	"regexp"
	"strings"
)

var (
	// PEM / OpenSSH private key blocks.
	privateKeyPattern = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----`)
	// Tokens with a vendor prefix.
	vendorTokenPattern = regexp.MustCompile(`(?i)\b(?:gh[pousr]_[A-Za-z0-9_]{36,}|github_pat_[A-Za-z0-9_]{40,}|sk-[A-Za-z0-9_-]{32,}|sk-proj-[A-Za-z0-9_-]{32,}|xox[baprs]-[A-Za-z0-9-]{20,}|(?:api|access|refresh|secret)[_-]?token_[A-Za-z0-9_-]{24,})\b`)
	// AWS access key IDs. Secret access keys have no stable prefix and are
	// too likely to collide with ordinary text.
	awsAccessKeyPattern = regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)
	// Structurally complete JWTs.
	jwtPattern = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	// Labeled secrets in config, JSON and env files.
	labeledSecretPattern = regexp.MustCompile(`(?i)\b(?:api[_-]?key|secret[_-]?key|client[_-]?secret|access[_-]?token|refresh[_-]?token|auth[_-]?token|bearer)\b['"]?\s*[:=]\s*['"]?[A-Za-z0-9][A-Za-z0-9._~+/=-]{23,}['"]?`)
)

// ContainsSecret reports whether text holds a high-confidence credential.
// The rules stay conservative so ordinary prose and long paths do not
// get dropped.
func ContainsSecret(text string) bool {
	value := strings.TrimSpace(text)
	if value == "" {
		return false
	}
	// Required literals let ordinary prose skip unrelated regex scans.
	return privateKeyPattern.MatchString(value) ||
		strings.ContainsAny(value, "_-") && vendorTokenPattern.MatchString(value) ||
		(strings.Contains(value, "AKIA") || strings.Contains(value, "ASIA")) && awsAccessKeyPattern.MatchString(value) ||
		strings.Contains(value, "eyJ") && jwtPattern.MatchString(value) ||
		strings.ContainsAny(value, ":=") && labeledSecretPattern.MatchString(value)
}
