package config

import (
	"testing"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/account"
)

func TestShortDemoCredentialsRequireLocalDemo(t *testing.T) {
	t.Setenv("CLEANOPS_DB_PASSWORD", "test-db")
	t.Setenv("CLEANOPS_ADMIN_LOGIN", account.DemoAdminLogin)
	t.Setenv("CLEANOPS_ADMIN_PASSWORD", account.DemoAdminPassword)
	t.Setenv("CLEANOPS_DEMO_PASSWORD", account.DemoCleanerPassword)

	cases := []struct {
		name, publicURL, demoData string
		wantError                 bool
	}{
		{"local demo", "http://localhost:8080", "true", false},
		{"demo disabled", "http://localhost:8080", "false", true},
		{"public origin", "https://cleanops.example.org", "true", true},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("CLEANOPS_PUBLIC_URL", test.publicURL)
			t.Setenv("CLEANOPS_DEMO_DATA", test.demoData)
			cfg, err := Load()
			if (err != nil) != test.wantError {
				t.Fatalf("Load() error = %v, want error %v", err, test.wantError)
			}
			if !test.wantError && !cfg.LocalDemo {
				t.Fatal("local demo is disabled")
			}
		})
	}
}
