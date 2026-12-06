package config

import (
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

// resolve runs Register/Parse with the given args and environment and returns
// the resolved Config or the error.
func resolve(t *testing.T, args, env []string, groups ...string) (*Config, error) {
	t.Helper()
	lookup := os.LookupEnv
	if env != nil {
		envMap := make(map[string]string)
		for _, kv := range env {
			key, value, _ := strings.Cut(kv, "=")
			envMap[key] = value
		}
		lookup = func(key string) (string, bool) {
			value, ok := envMap[key]
			return value, ok
		}
	}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	set := Register(fs, groups...)
	return set.Parse(args, &Options{Getenv: lookup, LogWriter: io.Discard})
}

func TestFlagBeatsEnvironmentForEveryRow(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		env   []string
		check func(*Config) bool
	}{
		{
			name: "db", args: []string{"--db", "/flag.db"}, env: []string{"HUMIFOCUS_DB=/env.db"},
			check: func(c *Config) bool { return c.DB == "/flag.db" },
		},
		{
			name: "addr", args: []string{"--addr", "flag:1"}, env: []string{"HUMIFOCUS_ADDR=env:2"},
			check: func(c *Config) bool { return c.Addr == "flag:1" },
		},
		{
			name: "timezone", args: []string{"--timezone", "Asia/Jakarta"}, env: []string{"HUMIFOCUS_TIMEZONE=Asia/Tokyo"},
			check: func(c *Config) bool { return c.Timezone == "Asia/Jakarta" },
		},
		{
			name: "enable-prayer-features", args: []string{"--enable-prayer-features"}, env: []string{"HUMIFOCUS_ENABLE_PRAYER_FEATURES=false"},
			check: func(c *Config) bool { return c.EnablePrayerFeatures },
		},
		{
			name: "secure-cookies", args: []string{"--secure-cookies=true"}, env: []string{"HUMIFOCUS_SECURE_COOKIES=false"},
			check: func(c *Config) bool { return c.SecureCookies },
		},
		{
			name: "trust-proxy-headers", args: []string{"--trust-proxy-headers=true"}, env: []string{"HUMIFOCUS_TRUST_PROXY_HEADERS=false"},
			check: func(c *Config) bool { return c.TrustProxyHeaders },
		},
		{
			name: "log-level", args: []string{"--log-level", "debug"}, env: []string{"HUMIFOCUS_LOG_LEVEL=warn"},
			check: func(c *Config) bool { return c.LogLevel == slog.LevelDebug },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := resolve(t, tt.args, tt.env)
			if err != nil {
				t.Fatalf("resolve error: %v", err)
			}
			if !tt.check(c) {
				t.Errorf("flag did not beat environment for %s", tt.name)
			}
		})
	}
}

func TestEnvironmentBeatsDefaultForEveryRow(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		env   []string
		check func(*Config) bool
	}{
		{
			name: "db", env: []string{"HUMIFOCUS_DB=/env.db"},
			check: func(c *Config) bool { return c.DB == "/env.db" },
		},
		{
			name: "addr", env: []string{"HUMIFOCUS_ADDR=env:2"},
			check: func(c *Config) bool { return c.Addr == "env:2" },
		},
		{
			name: "timezone", env: []string{"HUMIFOCUS_TIMEZONE=Asia/Jakarta"},
			check: func(c *Config) bool { return c.Location.String() == jakarta.String() },
		},
		{
			name: "enable-prayer-features", env: []string{"HUMIFOCUS_ENABLE_PRAYER_FEATURES=true"},
			check: func(c *Config) bool { return c.EnablePrayerFeatures },
		},
		{
			name: "secure-cookies", env: []string{"HUMIFOCUS_SECURE_COOKIES=1"},
			check: func(c *Config) bool { return c.SecureCookies },
		},
		{
			name: "trust-proxy-headers", env: []string{"HUMIFOCUS_TRUST_PROXY_HEADERS=t"},
			check: func(c *Config) bool { return c.TrustProxyHeaders },
		},
		{
			name: "log-level", env: []string{"HUMIFOCUS_LOG_LEVEL=error"},
			check: func(c *Config) bool { return c.LogLevel == slog.LevelError },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := resolve(t, nil, tt.env)
			if err != nil {
				t.Fatalf("resolve error: %v", err)
			}
			if !tt.check(c) {
				t.Errorf("environment did not beat the default for %s", tt.name)
			}
		})
	}
}

func TestDefaultsForEveryRow(t *testing.T) {
	c, err := resolve(t, nil, []string{})
	if err != nil {
		t.Fatalf("resolve error: %v", err)
	}
	if c.DB != "humifocus.db" {
		t.Errorf("DB = %q, want humifocus.db", c.DB)
	}
	if c.Addr != "127.0.0.1:8080" {
		t.Errorf("Addr = %q, want 127.0.0.1:8080", c.Addr)
	}
	if c.Location != time.Local {
		t.Errorf("Location = %v, want time.Local", c.Location)
	}
	if c.EnablePrayerFeatures || c.SecureCookies || c.TrustProxyHeaders {
		t.Errorf("boolean defaults must all be false, got prayer=%v secure=%v proxy=%v",
			c.EnablePrayerFeatures, c.SecureCookies, c.TrustProxyHeaders)
	}
	if c.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want info", c.LogLevel)
	}
	if c.Logger == nil {
		t.Error("Logger is nil")
	}
}

func TestUnknownTimezoneIsAUsageError(t *testing.T) {
	_, err := resolve(t, []string{"--timezone", "Mars/Olympus"}, []string{})
	if err == nil {
		t.Fatal("expected an error for Mars/Olympus")
	}
	if !strings.Contains(err.Error(), "unknown timezone") {
		t.Errorf("error = %q, want it to name the unknown timezone", err)
	}
}

func TestUnknownLogLevelIsAUsageError(t *testing.T) {
	for _, level := range []string{"loud", "Info", "INFO", "warning"} {
		_, err := resolve(t, []string{"--log-level", level}, []string{})
		if err == nil {
			t.Fatalf("expected an error for log level %q", level)
		}
	}
}

func TestBadBooleanEnvironmentIsAUsageError(t *testing.T) {
	_, err := resolve(t, nil, []string{"HUMIFOCUS_ENABLE_PRAYER_FEATURES=perhaps"})
	if err == nil {
		t.Fatal("expected an error for a bad boolean environment value")
	}
	var envErr *EnvError
	if !errors.As(err, &envErr) {
		t.Errorf("error = %v, want *EnvError", err)
	}
}

func TestRegisterGroupsOnlyDefineTheirFlags(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	Register(fs, GroupDB)
	if fs.Lookup("db") == nil {
		t.Error("--db was not registered for the db group")
	}
	if fs.Lookup("addr") != nil {
		t.Error("--addr must not be registered for the db group")
	}
}

func TestRegisterAllGroupsByDefault(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	Register(fs)
	for _, name := range []string{"db", "addr", "timezone", "enable-prayer-features", "secure-cookies", "trust-proxy-headers", "log-level"} {
		if fs.Lookup(name) == nil {
			t.Errorf("--%s was not registered", name)
		}
	}
}

func TestEnvErrorNamesTheVariable(t *testing.T) {
	err := &EnvError{Name: "HUMIFOCUS_SECURE_COOKIES", Value: "x", Err: errors.New("boom")}
	if !strings.Contains(err.Error(), "HUMIFOCUS_SECURE_COOKIES") {
		t.Errorf("EnvError = %q, want the variable name", err)
	}
	if strings.Contains(err.Error(), "x") == false {
		t.Errorf("EnvError = %q, want the value", err)
	}
}

func TestReleaseSettingsComeOnlyFromTheEnvironment(t *testing.T) {
	c, err := resolve(t, nil, []string{"HUMIFOCUS_DEVREPO_READ_KEY=secret", "HUMIFOCUS_RELEASE_URL=http://registry/x"})
	if err != nil {
		t.Fatal(err)
	}
	if c.DevrepoReadKey != "secret" || c.ReleaseURL != "http://registry/x" {
		t.Errorf("key = %q, url = %q, want the environment values", c.DevrepoReadKey, c.ReleaseURL)
	}

	c, err = resolve(t, nil, []string{})
	if err != nil {
		t.Fatal(err)
	}
	if c.DevrepoReadKey != "" || c.ReleaseURL != "https://package.devrepo.my.id/shinobi/humifocus" {
		t.Errorf("defaults: key = %q, url = %q", c.DevrepoReadKey, c.ReleaseURL)
	}

	for _, flagArg := range []string{"--devrepo-read-key=secret", "--release-url=http://x"} {
		if _, err := resolve(t, []string{flagArg}, []string{}); err == nil {
			t.Errorf("%s was accepted as a flag", flagArg)
		}
	}
}

func TestReleaseSettingsAreNotInTheUsage(t *testing.T) {
	var usage strings.Builder
	fs := flag.NewFlagSet("all", flag.ContinueOnError)
	fs.SetOutput(&usage)
	Register(fs)
	fs.PrintDefaults()
	for _, secret := range []string{"DEVREPO", "devrepo", "RELEASE_URL", "release-url"} {
		if strings.Contains(usage.String(), secret) {
			t.Errorf("usage mentions %q:\n%s", secret, usage.String())
		}
	}
	if !strings.Contains(usage.String(), "-addr") {
		t.Errorf("usage lost the regular flags:\n%s", usage.String())
	}
}

func TestHiddenFlagsWorkButStayOutOfTheUsage(t *testing.T) {
	var usage strings.Builder
	fs := flag.NewFlagSet("all", flag.ContinueOnError)
	fs.SetOutput(&usage)
	Register(fs)
	fs.Bool("extra", false, "registered after the config flags")
	if err := fs.Parse([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parse -h = %v, want flag.ErrHelp", err)
	}
	out := strings.ToLower(usage.String())
	if strings.Contains(out, "prayer") {
		t.Errorf("usage names a hidden flag:\n%s", usage.String())
	}
	for _, want := range []string{"-addr", "-db", "-extra", "default \"127.0.0.1:8080\""} {
		if !strings.Contains(usage.String(), want) {
			t.Errorf("usage lacks %q:\n%s", want, usage.String())
		}
	}

	c, err := resolve(t, []string{"--enable-prayer-features"}, []string{})
	if err != nil || !c.EnablePrayerFeatures {
		t.Errorf("hidden flag: err = %v, enabled = %v", err, c != nil && c.EnablePrayerFeatures)
	}
}
