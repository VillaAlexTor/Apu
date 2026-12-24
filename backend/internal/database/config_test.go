package database

import (
	"strings"
	"testing"
)

func TestDatabaseTransport(t *testing.T) {
	t.Setenv("PGSSLMODE", "prefer")
	const base = "postgres://tester@db.example.invalid/apu"
	for _, env := range []string{"staging", "production"} {
		for _, mode := range []string{"", "?sslmode=disable", "?sslmode=allow", "?sslmode=prefer", "?sslmode=require", "?sslmode=verify-ca"} {
			if _, err := ParseConfig(base+mode, env); err == nil {
				t.Errorf("%s accepted unverified TCP mode %q", env, mode)
			}
		}
		for _, dsn := range []string{
			base + "?sslmode=verify-full",
			"host=db1.invalid,db2.invalid dbname=apu sslmode=verify-full",
			"host=/var/run/postgresql dbname=apu sslmode=disable",
		} {
			if _, err := ParseConfig(dsn, env); err != nil {
				t.Errorf("%s failed to accept verified transport or local socket: %v", env, err)
			}
		}
		if _, err := ParseConfig("host=/var/run/postgresql,db2.invalid dbname=apu sslmode=disable", env); err == nil {
			t.Error("accepted a plaintext TCP fallback after local socket")
		}
	}
	for _, env := range []string{"", "local", "test", "ci"} {
		if _, err := ParseConfig(base+"?sslmode=disable", env); err != nil {
			t.Errorf("regression in %q: %v", env, err)
		}
	}
	if _, err := ParseConfig(base, "prod"); err == nil {
		t.Error("unknown environment accepted")
	}
	if _, err := ParseConfig("postgres://tester:private-marker@db.invalid:invalid/apu", "production"); err == nil || strings.Contains(err.Error(), "private-marker") {
		t.Error("invalid configuration not safely rejected")
	}
}
