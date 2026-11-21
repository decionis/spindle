package scan

import (
	"bytes"
	"regexp"
)

// rule is one entry of the fixed list. The name is shown to the person, so it
// must not contain any text a secret could contain.
type rule struct {
	name string
	re   *regexp.Regexp
	// hint lists byte strings of which at least one must be present for the
	// rule to match. It only skips the regexp early; nil means always run it.
	hint []string
}

// ruleList is fixed in code. Every rule has a positive and a near-miss test.
var ruleList = []rule{
	{"private key header", regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |ENCRYPTED |PGP )?PRIVATE KEY(?: BLOCK)?-----`), []string{"PRIVATE KEY"}},
	{"AWS access key ID", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}`), []string{"AKIA", "ASIA"}},
	{"GitHub token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,255}|\bgithub_pat_[A-Za-z0-9_]{22,255}`), []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}},
	{"Slack token", regexp.MustCompile(`\bxox[bpar]-[A-Za-z0-9-]{10,}`), []string{"xox"}},
	{"Google API key", regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`), []string{"AIza"}},
	{"Stripe secret key", regexp.MustCompile(`\bsk_live_[0-9A-Za-z]{24,}`), []string{"sk_live_"}},
	{"JSON Web Token", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), []string{"eyJ"}},
	{"credential assignment", regexp.MustCompile(`(?i)\b(?:password|passwd|secret|token)[ \t]*[:=][ \t]*["']?[^\s"']`), []string{":", "="}},
	// Same shape as tokenPattern in internal/telegram/api.go, without the anchors.
	{"Telegram bot token", regexp.MustCompile(`\b[0-9]{5,14}:[A-Za-z0-9_-]{30,100}`), []string{":"}},
}

type match struct{ rule, start, end int }

// matchLine returns every rule match in one line of text. It returns offsets
// only; the caller never sees the matched bytes.
func matchLine(b []byte) []match {
	var out []match
	for i, r := range ruleList {
		if !r.mayMatch(b) {
			continue
		}
		for _, loc := range r.re.FindAllIndex(b, -1) {
			out = append(out, match{i, loc[0], loc[1]})
		}
	}
	return out
}

func (r rule) mayMatch(b []byte) bool {
	if r.hint == nil {
		return true
	}
	for _, h := range r.hint {
		if bytes.Contains(b, []byte(h)) {
			return true
		}
	}
	return false
}
