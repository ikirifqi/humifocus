// Package config defines the humifocus configuration flags and resolves them
// against the HUMIFOCUS_* environment variables.
//
// The precedence for every value is: flag, then environment variable, then
// default. A FlagSet is populated with Register, custom flags may be added to
// the same set afterwards, and Parse then resolves the Config. Any error from
// Parse is a usage error: the caller should print it and exit with status 2.
package config

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"time"
)

// Flag groups let each command register only the flags it uses. Register with
// no groups registers them all.
const (
	GroupDB       = "db"
	GroupAddr     = "addr"
	GroupTimezone = "timezone"
	GroupPrayer   = "prayer"
	GroupSecure   = "secure"
	GroupProxy    = "proxy"
	GroupLogLevel = "loglevel"
	GroupRelease  = "release"
)

// Config is the resolved configuration. Location is the parsed timezone and
// Logger is the slog logger built from LogLevel.
type Config struct {
	DB                   string
	Addr                 string
	Timezone             string
	Location             *time.Location
	EnablePrayerFeatures bool
	SecureCookies        bool
	TrustProxyHeaders    bool
	LogLevel             slog.Level
	Logger               *slog.Logger
	// DevrepoReadKey reads releases from the package registry; empty
	// disables updating from the app. Environment only, never a flag.
	DevrepoReadKey string
	// ReleaseURL is the registry repository the updater reads.
	ReleaseURL string
}

// Options are the environment and output hooks used by Parse. Both may be
// nil in production.
type Options struct {
	// Getenv reports whether key is set and its value; nil means os.LookupEnv.
	Getenv func(key string) (string, bool)
	// LogWriter receives the logger's text output; nil means os.Stderr.
	LogWriter io.Writer
}

// Set is a FlagSet with the registered configuration flags and remembers
// which ones were registered so Parse can resolve them.
type Set struct {
	fs    *flag.FlagSet
	flags []*entry
}

type entry struct {
	group   string
	name    string
	env     string
	isBool  bool
	defStr  string
	defBool bool
	// envOnly entries have no flag, so a secret never reaches the argv.
	envOnly bool
	// hidden flags are accepted but left out of the usage text.
	hidden bool
}

var allFlags = []*entry{
	{group: GroupDB, name: "db", env: "HUMIFOCUS_DB", defStr: "humifocus.db"},
	{group: GroupAddr, name: "addr", env: "HUMIFOCUS_ADDR", defStr: "127.0.0.1:8080"},
	{group: GroupTimezone, name: "timezone", env: "HUMIFOCUS_TIMEZONE", defStr: ""}, // "" means time.Local
	// The prayer features are deliberately undocumented: the switch works as a
	// flag or through its variable, but no help text, doc or log names it.
	{group: GroupPrayer, name: "enable-prayer-features", env: "HUMIFOCUS_ENABLE_PRAYER_FEATURES", isBool: true, defBool: false, hidden: true},
	{group: GroupSecure, name: "secure-cookies", env: "HUMIFOCUS_SECURE_COOKIES", isBool: true, defBool: false},
	{group: GroupProxy, name: "trust-proxy-headers", env: "HUMIFOCUS_TRUST_PROXY_HEADERS", isBool: true, defBool: false},
	{group: GroupLogLevel, name: "log-level", env: "HUMIFOCUS_LOG_LEVEL", defStr: "info"},
	{group: GroupRelease, name: "devrepo-read-key", env: "HUMIFOCUS_DEVREPO_READ_KEY", defStr: "", envOnly: true},
	{group: GroupRelease, name: "release-url", env: "HUMIFOCUS_RELEASE_URL", defStr: "https://package.devrepo.my.id/shinobi/humifocus", envOnly: true},
}

// Register defines the flags of the given groups on fs and returns a Set
// whose Parse resolves them. With no groups, every flag is registered.
// Environment-only settings join the Set but get no flag, and hidden flags
// are left out of fs's usage text.
func Register(fs *flag.FlagSet, groups ...string) *Set {
	var entries []*entry
	hidden := make(map[string]bool)
	for _, e := range allFlags {
		if !wanted(e.group, groups) {
			continue
		}
		entries = append(entries, e)
		switch {
		case e.envOnly:
			// No flag: the value comes from the environment or the default.
		case e.isBool:
			fs.Bool(e.name, e.defBool, usageOf(e))
		default:
			fs.String(e.name, e.defStr, usageOf(e))
		}
		if e.hidden {
			hidden[e.name] = true
		}
	}
	if len(hidden) > 0 {
		fs.Usage = func() { printUsage(fs, hidden) }
	}
	return &Set{fs: fs, flags: entries}
}

// printUsage is the flag package's default usage without the hidden flags.
// Flags added to fs after Register are listed too, as they are read here.
func printUsage(fs *flag.FlagSet, hidden map[string]bool) {
	visible := flag.NewFlagSet(fs.Name(), flag.ContinueOnError)
	visible.SetOutput(fs.Output())
	fs.VisitAll(func(f *flag.Flag) {
		if hidden[f.Name] {
			return
		}
		visible.Var(f.Value, f.Name, f.Usage)
		visible.Lookup(f.Name).DefValue = f.DefValue
	})
	if fs.Name() == "" {
		_, _ = fmt.Fprintf(fs.Output(), "Usage:\n")
	} else {
		_, _ = fmt.Fprintf(fs.Output(), "Usage of %s:\n", fs.Name())
	}
	visible.PrintDefaults()
}

func wanted(group string, groups []string) bool {
	if len(groups) == 0 {
		return true
	}
	for _, g := range groups {
		if g == group {
			return true
		}
	}
	return false
}

func usageOf(e *entry) string {
	if e.isBool {
		return "enable or disable (" + e.env + ")"
	}
	return e.env // flag prints the default itself
}

// Parse parses args with the FlagSet and resolves every registered flag with
// the precedence flag > environment > default. Any flag syntax error, bad
// environment value, unknown timezone or unknown log level is returned as a
// usage error (exit status 2 at the caller).
func (s *Set) Parse(args []string, opts *Options) (*Config, error) {
	if err := s.fs.Parse(args); err != nil {
		return nil, err
	}
	getenv := os.LookupEnv
	if opts != nil && opts.Getenv != nil {
		getenv = opts.Getenv
	}
	set := make(map[string]bool)
	s.fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	c := &Config{}
	for _, e := range s.flags {
		if e.isBool {
			value := e.defBool
			switch {
			case set[e.name]:
				value = s.fs.Lookup(e.name).Value.String() == "true"
			default:
				env, ok := getenv(e.env)
				if !ok {
					break
				}
				parsed, err := strconv.ParseBool(env)
				if err != nil {
					return nil, &EnvError{Name: e.env, Value: env, Err: err}
				}
				value = parsed
			}
			switch e.name {
			case "enable-prayer-features":
				c.EnablePrayerFeatures = value
			case "secure-cookies":
				c.SecureCookies = value
			case "trust-proxy-headers":
				c.TrustProxyHeaders = value
			}
			continue
		}
		value := e.defStr
		if !e.envOnly && set[e.name] {
			value = s.fs.Lookup(e.name).Value.String()
		} else if env, ok := getenv(e.env); ok {
			value = env
		}
		switch e.name {
		case "db":
			c.DB = value
		case "addr":
			c.Addr = value
		case "timezone":
			c.Timezone = value
		case "devrepo-read-key":
			c.DevrepoReadKey = value
		case "release-url":
			c.ReleaseURL = value
		case "log-level":
			level, err := parseLevel(value)
			if err != nil {
				return nil, err
			}
			c.LogLevel = level
		}
	}

	// LoadLocation("") succeeds with UTC, so resolve the empty default to time.Local first.
	loc := time.Local
	if c.Timezone != "" {
		var err error
		loc, err = time.LoadLocation(c.Timezone)
		if err != nil {
			return nil, fmt.Errorf("unknown timezone %q: %w", c.Timezone, err)
		}
	}
	c.Location = loc

	writer := io.Writer(os.Stderr)
	if opts != nil && opts.LogWriter != nil {
		writer = opts.LogWriter
	}
	c.Logger = slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{Level: c.LogLevel}))
	return c, nil
}

// parseLevel maps a level name to a slog.Level.
func parseLevel(name string) (slog.Level, error) {
	switch name {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("invalid log level %q (want debug, info, warn or error)", name)
}

// EnvError reports an unparseable boolean environment variable.
type EnvError struct {
	Name  string
	Value string
	Err   error
}

func (e *EnvError) Error() string {
	return "invalid value " + strconv.Quote(e.Value) + " for " + e.Name + ": " + e.Err.Error()
}
