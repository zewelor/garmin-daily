package main

import (
	"strings"
	"testing"
)

func TestDatabaseConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PGSSLMODE", "disable")
	t.Setenv("PGSSLROOTCERT", "")
	t.Setenv("PGSSLCERTMODE", "disable")
	t.Setenv("PGSERVICE", "")
	for _, mode := range []string{"", "require", "verify-ca", "verify-full", "disable"} {
		t.Run("mode="+mode, func(t *testing.T) {
			env := map[string]string{
				"DB_HOST": "db.example", "DB_NAME": "test db", "DB_USER": "a'b",
				"DB_PASSWORD": `a b'\ sslmode=disable`, "DB_SSLMODE": mode,
			}
			cfg, err := databaseConfig(func(key string) string { return env[key] })
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Host != env["DB_HOST"] || cfg.Port != 5432 || cfg.Database != env["DB_NAME"] ||
				cfg.User != env["DB_USER"] || cfg.Password != env["DB_PASSWORD"] {
				t.Fatal("connection settings did not round-trip")
			}
			if (cfg.TLSConfig == nil) != (mode == "disable") || len(cfg.Fallbacks) != 0 {
				t.Fatal("unexpected TLS or fallback configuration")
			}
			if mode == "verify-full" && (cfg.TLSConfig.InsecureSkipVerify || cfg.TLSConfig.ServerName != cfg.Host) {
				t.Fatal("verify-full must verify the server hostname")
			}
		})
	}
}

func TestInvalidDatabaseConfig(t *testing.T) {
	for _, test := range []struct{ key, value string }{
		{"DB_HOST", ""}, {"DB_NAME", ""}, {"DB_USER", ""}, {"DB_PASSWORD", ""},
		{"DB_PORT", "0"}, {"DB_PORT", "65536"}, {"DB_PORT", "text"},
		{"DB_SSLMODE", "allow"}, {"DB_SSLMODE", "prefer"}, {"DB_SSLMODE", "typo"},
	} {
		env := map[string]string{"DB_HOST": "db.example", "DB_NAME": "test", "DB_USER": "user", "DB_PASSWORD": "secret"}
		env[test.key] = test.value
		_, err := databaseConfig(func(key string) string { return env[key] })
		if err == nil || !strings.Contains(err.Error(), test.key) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s=%q: unexpected error %v", test.key, test.value, err)
		}
	}
}
