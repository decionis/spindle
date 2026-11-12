package main

import (
	"strings"
	"testing"
)

func TestHostedConfigurationCannotExposeAnonymousDemo(t *testing.T) {
	t.Setenv("SPINDLE_OWNER_TOKEN", "")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"demo", "--addr", "0.0.0.0:7331"}, "non-loopback"},
		{[]string{"demo", "--public-url", "https://spindle.example"}, "demo fixtures"},
		{[]string{"serve", "--public-url", "https://spindle.example"}, "hosted access requires"},
		{[]string{"serve", "--tls-cert", "unused.pem"}, "TLS certificates require"},
	} {
		if err := run(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v", tc.args, err)
		}
	}
}
