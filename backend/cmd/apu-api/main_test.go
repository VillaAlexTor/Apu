package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"testing"
)

func TestUsageOnlyInLocalTrial(t *testing.T) {
	for env, want := range map[string]bool{"local": true, "test": true, "ci": true, "staging": false, "production": false, "": false, "other": false} {
		cfg := config{environment: env}
		if cfg.usageEnabled() {
			t.Fatal("reports enabled without encryption")
		}
		cfg.locationKey = bytes.Repeat([]byte{7}, 32)
		if cfg.usageEnabled() != want {
			t.Fatalf("unexpected reports setting in %q", env)
		}
	}
}

func TestTrustedProxies(t *testing.T) {
	for _, input := range []string{"localhost", "0.0.0.0/0", "::/0", "192.0.2.5/24", "192.0.2.1/32,", "::ffff:192.0.2.10/128", "224.0.0.1/32"} {
		if _, err := trustedProxies(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
	if proxies, err := trustedProxies(" "); err != nil || len(proxies) != 0 {
		t.Fatal("direct connections must be the default")
	}
	proxies, err := trustedProxies("192.0.2.5/32, 2001:db8::/64")
	if err != nil || len(proxies) != 2 {
		t.Fatal("could not configure the two proxy networks")
	}
}

func TestLocationEncryptionKey(t *testing.T) {
	t.Setenv("APU_DATABASE_URL", "postgres://localhost/example")
	t.Setenv("APU_ENV", "test")
	mfa := base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 32))
	t.Setenv("APU_MFA_ENCRYPTION_KEY", mfa)
	for _, invalid := range []string{"incorrect", localMFAEncryptionKey, mfa} {
		t.Setenv("APU_FIELD_ENCRYPTION_KEY", invalid)
		if _, err := loadConfig(); err == nil {
			t.Fatal("invalid field key accepted")
		}
	}
	t.Setenv("APU_FIELD_ENCRYPTION_KEY", "")
	if cfg, err := loadConfig(); err != nil || cfg.locationKey != nil {
		t.Fatal("location must default to unavailable")
	}
	want := bytes.Repeat([]byte{5}, 32)
	t.Setenv("APU_FIELD_ENCRYPTION_KEY", base64.RawStdEncoding.EncodeToString(want))
	if cfg, err := loadConfig(); err != nil || !bytes.Equal(cfg.locationKey, want) {
		t.Fatal("location key unavailable")
	}
}

func TestLoadConfig(t *testing.T) {
	t.Setenv("APU_DATABASE_URL", "postgres://apu@localhost:5433/apu?sslmode=verify-full")
	t.Setenv("APU_SESSION_TTL", "24h")
	t.Setenv("APU_COOKIE_SECURE", "true")

	config, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if config.sessionTTL.String() != "24h0m0s" {
		t.Fatalf("unexpected session TTL: %s", config.sessionTTL)
	}
	if !config.cookieSecure {
		t.Fatal("expected secure cookies")
	}
}

func TestLoadConfigRequiresDatabaseURL(t *testing.T) {
	_ = os.Unsetenv("APU_DATABASE_URL")
	if _, err := loadConfig(); err == nil {
		t.Fatal("expected missing database URL to fail")
	}
}

func TestProductionRequiresMFAKey(t *testing.T) {
	t.Setenv("APU_ENV", "production")
	t.Setenv("APU_DATABASE_URL", "postgres://apu@localhost:5433/apu?sslmode=verify-full")
	t.Setenv("APU_COOKIE_SECURE", "true")
	t.Setenv("APU_ALLOWED_ORIGIN", "https://panel.apu.example")
	t.Setenv("APU_SMTP_ADDRESS", "smtp.example:587")
	t.Setenv("APU_SMTP_FROM", "APU <no-reply@apu.example>")
	_ = os.Unsetenv("APU_MFA_ENCRYPTION_KEY")
	if _, err := loadConfig(); err == nil {
		t.Fatal("expected production without MFA encryption key to fail")
	}
}

func TestProductionRejectsExposedDevelopmentTokens(t *testing.T) {
	t.Setenv("APU_ENV", "production")
	t.Setenv("APU_DATABASE_URL", "postgres://apu@localhost:5433/apu?sslmode=verify-full")
	t.Setenv("APU_COOKIE_SECURE", "true")
	t.Setenv("APU_ALLOWED_ORIGIN", "https://panel.apu.example")
	t.Setenv("APU_MFA_ENCRYPTION_KEY", "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE")
	t.Setenv("APU_EXPOSE_DEVELOPMENT_TOKENS", "true")
	t.Setenv("APU_SMTP_ADDRESS", "smtp.example:587")
	t.Setenv("APU_SMTP_FROM", "APU <no-reply@apu.example>")
	if _, err := loadConfig(); err == nil {
		t.Fatal("expected production to reject exposed development tokens")
	}
}

func TestBillingConfig(t *testing.T) {
	t.Setenv("APU_DATABASE_URL", "postgres://apu@localhost:5433/apu?sslmode=verify-full")
	t.Setenv("APU_ENV", "local")
	t.Setenv("APU_BILLING_SIMULATOR", "true")
	t.Setenv("APU_SUBSCRIPTION_GRACE", "48h")
	c, err := loadConfig()
	if err != nil || !c.simulation || c.grace.Hours() != 48 {
		t.Fatalf("simulation config: %v", err)
	}
	t.Setenv("APU_ENV", "staging")
	if _, err := loadConfig(); err == nil {
		t.Fatal("simulator allowed outside local or test")
	}
	t.Setenv("APU_BILLING_SIMULATOR", "false")
	t.Setenv("APU_ENV", "local")
	for _, invalid := range []string{"-1h", "721h", "3days"} {
		t.Setenv("APU_SUBSCRIPTION_GRACE", invalid)
		if _, err := loadConfig(); err == nil {
			t.Fatalf("invalid grace allowed: %s", invalid)
		}
	}
}

func TestDeployedConfiguration(t *testing.T) {
	for _, env := range []string{"staging", "production"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("APU_ENV", env)
			t.Setenv("APU_DATABASE_URL", "postgres://test@localhost/apu?sslmode=verify-full")
			t.Setenv("APU_ALLOWED_ORIGIN", "https://panel.apu.example")
			t.Setenv("APU_COOKIE_SECURE", "true")
			t.Setenv("APU_PASSWORD_RESET_BASE_URL", "https://panel.apu.example/")
			t.Setenv("APU_MFA_ENCRYPTION_KEY", "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE")
			t.Setenv("APU_BILLING_SIMULATOR", "false")
			t.Setenv("APU_EXPOSE_DEVELOPMENT_TOKENS", "false")
			t.Setenv("APU_SMTP_ADDRESS", "smtp.example:587")
			t.Setenv("APU_SMTP_FROM", "APU <no-reply@apu.example>")
			if _, err := loadConfig(); err != nil {
				t.Fatal(err)
			}
			for key, values := range map[string][]string{
				"APU_DATABASE_URL":              {"postgres://test@localhost/apu?sslmode=disable", "postgres://test@localhost/apu?sslmode=prefer"},
				"APU_ENV":                       {"prod", "TEST", "preproduction"},
				"APU_ALLOWED_ORIGIN":            {"https://", "http://panel.example", "https://user@panel.example", "https://*.example", "https://panel.example/extra", "https://host:65536", "https://host?x=1"},
				"APU_PASSWORD_RESET_BASE_URL":   {"ftp://other", "http://other", "https://a@b", "https://a/#fragment", "https://a?token=value", "https://other.example", "https://panel.apu.example:9443"},
				"APU_SMTP_ADDRESS":              {"", "smtp.example", ":25", "localhost:0"},
				"APU_SMTP_FROM":                 {"", "invalid"},
				"APU_COOKIE_SECURE":             {"false"},
				"APU_EXPOSE_DEVELOPMENT_TOKENS": {"true"},
				"APU_BILLING_SIMULATOR":         {"true"},
				"APU_MFA_ENCRYPTION_KEY":        {"", localMFAEncryptionKey, localMFAEncryptionKey + "\n"},
			} {
				t.Run(key, func(t *testing.T) {
					for i, value := range values {
						t.Setenv(key, value)
						if _, err := loadConfig(); err == nil {
							t.Errorf("accepted invalid value %d", i)
						}
					}
				})
			}
		})
	}
}
