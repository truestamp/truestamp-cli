// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package cmd wires up the cobra command tree for the Truestamp CLI. The
// main entrypoint (cmd/truestamp/main.go) calls [Execute]; everything else
// here registers subcommands, flags, and the shared PersistentPreRunE that
// loads the resolved configuration into [appConfig].
package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"github.com/truestamp/truestamp-cli/internal/auth"
	"github.com/truestamp/truestamp-cli/internal/config"
	"github.com/truestamp/truestamp-cli/internal/httpclient"
	"github.com/truestamp/truestamp-cli/internal/inputsrc"
	"github.com/truestamp/truestamp-cli/internal/install"
	"github.com/truestamp/truestamp-cli/internal/jsonapi"
	"github.com/truestamp/truestamp-cli/internal/logging"
	"github.com/truestamp/truestamp-cli/internal/ui"
	"github.com/truestamp/truestamp-cli/internal/upgradecheck"
	"github.com/truestamp/truestamp-cli/internal/version"
)

// panicExitCode is the conventional Go runtime exit code for an
// unrecovered panic. We match it on purpose so existing CI / shell
// pipelines that branch on `[ $? -eq 2 ]` keep working.
const panicExitCode = 2

// errSilentFail signals a failure that should exit non-zero without any
// output. Commands use it for modes like `verify --silent` where the user
// has explicitly asked for no output.
var errSilentFail = errors.New("silent failure")

// appConfig holds the resolved configuration, available to all subcommands.
var appConfig *config.Config

// configFile is the --config flag value (overrides default path).
var configFile string

// appLogger is the process-wide JSON logger constructed in
// PersistentPreRunE and used by every subcommand. Always non-nil after
// the pre-run hook fires (falls back to logging.Discard() if file
// creation failed). Subcommands access it via the package var so
// Bubble Tea programs and goroutines can log without threading a
// context through every helper.
var appLogger *slog.Logger = logging.Discard()

// appLogPath is the resolved log file path, surfaced in diagnostic UIs
// (the Connection pane in the console, `truestamp config show`, etc.).
// Empty when no file logger could be constructed.
var appLogPath string

// appStartTime is captured in PersistentPreRunE so command_end can log
// the wall-clock duration of the invocation.
var appStartTime time.Time

var rootCmd = &cobra.Command{
	Use:     "truestamp",
	Short:   "Truestamp CLI, tools for cryptographic timestamping",
	Long:    "Truestamp CLI, tools for cryptographic timestamping\n\n" + version.Copyright(),
	Version: version.Short(),
	// Cobra consults the root's Silence* fields for every command under
	// it, so this is the one place the "no usage dump, no duplicate error
	// line" policy is declared: Execute is the single place errors reach
	// stderr.
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		// Skip initialization for completion/help (no config/HTTP/log
		// needed). Check os.Args directly: cobra's __complete command
		// has DisableFlagParsing=true, so the command hierarchy may
		// not be fully initialized when PersistentPreRunE fires.
		if len(os.Args) > 1 {
			switch os.Args[1] {
			case "completion", "__complete", "__completeNoDesc", "help":
				return nil
			}
		}

		noColor, _ := cmd.Flags().GetBool("no-color")
		ui.Init(noColor)

		cfg, err := config.Load(configFile, cmd.Flags())
		if err != nil {
			return err
		}
		appConfig = cfg

		// Say which keys of the configuration file have no effect (a
		// renamed or retired setting, a typo), on stderr only, so stdout
		// and --json stay the record; a silent run prints nothing.
		if !silentRun(cmd) {
			for _, w := range cfg.Warnings {
				ui.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
			}
		}

		// Record which file is in effect, now that we know it loaded. Every
		// downstream "which config file?" site reads this: `config path`,
		// `config init`, SetAPIKey, SetTeam, and the auth/team/console cards.
		// It is set here rather than inside Load so that Load stays free of
		// global side effects and a failed load never installs a bad path.
		config.SetActivePath(configFile)
		httpclient.Init(cfg.Timeout())
		httpclient.SetUserAgent(version.Version)

		// Resolve the active credential once (explicit API key → OAuth
		// session → config-file API key → none) and install it as the
		// process-wide Authorizer that every HTTP call site, the console's
		// event stream among them, draws from.
		auth.SetDefault(auth.Resolve(
			auth.Credentials{APIKey: cfg.APIKey, APIKeyExplicit: cfg.APIKeyExplicit},
			auth.NewStore(cfg.BaseURL),
		))
		// Layer reactive 401 → refresh → retry-once on the shared client so
		// every authenticated HTTP call recovers from a server-rejected
		// access token without surfacing a spurious auth failure.
		httpclient.SetTransport(auth.NewRetryTransport(nil))

		// Build the process-wide logger once config has been resolved
		// so user-supplied --log-file / TRUESTAMP_LOGGING_FILE / TOML
		// settings are honored. File creation failures are non-fatal,
		// we fall back to a discard logger and emit a one-line stderr
		// warning so a read-only home directory doesn't break commands.
		logger, logPath, lerr := logging.New(logging.Options{
			Path:       cfg.Logging.File,
			Level:      cfg.Logging.Level,
			MaxSizeMB:  cfg.Logging.MaxSizeMB,
			MaxBackups: cfg.Logging.MaxBackups,
			MaxAgeDays: cfg.Logging.MaxAgeDays,
			Component:  cmd.Name(),
		})
		if lerr != nil {
			ui.Fprintf(cmd.ErrOrStderr(), "warning: log file disabled: %v\n", lerr)
		}
		appLogger = logger
		appLogPath = logPath
		appStartTime = time.Now()

		// Say why a command has gone quiet when the API rate limits it
		// and the transport is sitting out the wait before its one
		// retry.
		jsonapi.SetRateLimitNotifier(rateLimitNotice(cmd, cfg.Silent))
		// Say at once when a refreshed sign-in session cannot be saved:
		// nothing recovers it, and the next command would otherwise just
		// report an expired session.
		_, silentRun := outputMode(cmd)
		auth.SetSaveFailureNotifier(sessionSaveNotice(cmd, silentRun))

		// Stash the logger on the command's context so Bubble Tea
		// programs and downstream callers that already accept a
		// context can pull it out without a package-level dependency.
		cmd.SetContext(loggerContext(cmd.Context(), logger))

		appLogger.Info("command_start",
			"cmd", cmd.CommandPath(),
			"argc", len(args),
			"version", version.Version,
			"install_method", install.Detect().String(),
		)
		return nil
	},
	PersistentPostRun: func(cmd *cobra.Command, args []string) {
		maybeEmitUpgradeNotice(cmd)
	},
}

// Root help groups. Cobra renders commands under these headings instead
// of one alphabetical wall. The headings state what a reader most needs
// before choosing — is this local, does it touch a Truestamp resource, is
// it setup — and deliberately do NOT claim "offline" or "no credential":
// encode, decode and jcs all accept a --url, and
// verify --remote needs a credential. A heading that asserts a
// security-relevant property and is wrong about it is worse than no
// heading at all. The accurate per-command facts live in `schema get
// commands`, where they cannot drift.
const (
	groupVerification = "verification"
	groupResources    = "resources"
	groupTools        = "tools"
	groupSetup        = "setup"
	groupOther        = "other"
)

func init() {
	rootCmd.SetVersionTemplate(version.Full() + "\n")

	rootCmd.AddGroup(
		&cobra.Group{ID: groupVerification, Title: "Verify a proof:"},
		&cobra.Group{ID: groupResources, Title: "Truestamp resources:"},
		&cobra.Group{ID: groupTools, Title: "Local tools (stdin \u2192 stdout primitives):"},
		&cobra.Group{ID: groupSetup, Title: "Setup:"},
		&cobra.Group{ID: groupOther, Title: "Other:"},
	)

	rootCmd.PersistentFlags().StringVar(&configFile, "config", "", "Path to config file (default: "+config.ConfigFilePath()+")")
	rootCmd.PersistentFlags().String("base-url", "", "Origin of the Truestamp service (scheme + host, e.g. https://www.truestamp.com)")
	rootCmd.PersistentFlags().String("api-key", "", "API key for authenticating with the Truestamp API")
	rootCmd.PersistentFlags().String("team", "", "Team ID for multi-tenant API operations")
	rootCmd.PersistentFlags().String("http-timeout", "", "HTTP timeout for external API calls (e.g. 10s, 30s, 1m)")
	rootCmd.PersistentFlags().String("log-file", "", "JSON log file path (default: "+logging.DefaultPath()+")")
	rootCmd.PersistentFlags().String("log-level", "", "Log level: debug | info | warn | error (default: info)")
	rootCmd.PersistentFlags().Bool("no-color", false, "Disable color output")
	rootCmd.PersistentFlags().Bool("no-upgrade-check", false, "Disable the once-per-day 'new version available' notice")
}

// loggerContextKey is the context.Value key for the process logger.
// Unexported so external packages can't fish it out by guessing the
// key, they must call LoggerFrom or read appLogger directly (only
// possible from the cmd package).
type loggerContextKey struct{}

// loggerContext returns ctx with logger attached at the loggerContextKey.
// Public-ish helper for symmetry with LoggerFrom; primarily used by
// PersistentPreRunE.
func loggerContext(ctx context.Context, logger *slog.Logger) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, loggerContextKey{}, logger)
}

// LoggerFrom returns the logger attached to ctx, or a discard logger if
// no logger was injected (e.g. tests that bypass PersistentPreRunE, or
// the completion / help fast paths).
func LoggerFrom(ctx context.Context) *slog.Logger {
	if ctx == nil {
		return logging.Discard()
	}
	if v, ok := ctx.Value(loggerContextKey{}).(*slog.Logger); ok && v != nil {
		return v
	}
	return logging.Discard()
}

// authConfigured reports whether any credential, an OAuth session or an
// API key, is active for this invocation. Subcommands gate on it before
// making authenticated calls so the user gets a clear "log in" message
// instead of a raw 401.
func authConfigured() bool { return auth.Default().Mode() != auth.ModeNone }

// stderrIsTerminal is a seam, like stdoutIsTerminal in paging.go: the
// rate-limit wait notice is a courtesy for a human watching the command
// and is suppressed when stderr is a pipe or a file.
var stderrIsTerminal = inputsrc.IsStderrTerminal

// rateLimitNotice is what jsonapi.Send calls before the one retry of a
// rate-limited request, with the wait it is about to sit out and the
// limit the refusal named. Always a log line; on stderr only for a human
// at a terminal, and never under --silent. It goes to stderr under --json
// too: stdout stays the record, and a script reading it is not watching.
func rateLimitNotice(cmd *cobra.Command, silent bool) func(wait time.Duration, limit int64) {
	return func(wait time.Duration, limit int64) {
		if appLogger != nil {
			appLogger.Warn("rate_limited_retry", "wait_ms", wait.Milliseconds(), "limit", limit)
		}
		if silent || !stderrIsTerminal() {
			return
		}
		ui.Fprintln(cmd.ErrOrStderr(), ui.HintStyle().Render(
			"Rate limited by the API, retrying in "+formatWait(wait)+"."))
	}
}

// maybeEmitUpgradeNotice runs after any successful subcommand and may
// write a one-line "upgrade available" notice to stderr. It is a no-op
// when the upgrade-check is disabled (flag, env var, CI, non-TTY), when
// the invoked subcommand is itself about upgrades/version/help, or when
// no newer release is found. All failures are swallowed; this path is
// never load-bearing.
func maybeEmitUpgradeNotice(cmd *cobra.Command) {
	// Only run for subcommands where a nag wouldn't be annoying. Also
	// skip for the root command itself (help output) and for hidden
	// completion helpers.
	name := cmd.Name()
	switch name {
	case "truestamp", "upgrade", "version", "help", "completion",
		"__complete", "__completeNoDesc":
		return
	}

	// Don't emit on non-TTY or CI, the Disabled() check handles those.
	flagDisabled, _ := cmd.Flags().GetBool("no-upgrade-check")
	upgradecheck.MaybeNotify(cmd.ErrOrStderr(), flagDisabled, version.Version)
}

// Execute runs the root command. rootCmd sets SilenceErrors, which cobra
// honours for every command under it, so Execute is the single place
// errors reach stderr, or, under --json, the single place the one failure
// object is written (cmd/failure.go).
// A command that needs silent-on-error UX (e.g. `verify --silent`) returns
// errSilentFail instead of the real error to opt out of printing. The
// upgrade --check flow uses exitCodeErr to return a specific exit code
// without also printing an error line.
//
// An unrecovered panic anywhere under rootCmd.Execute() is caught by the
// deferred recover below: the panic value and stack are written to the
// log file as a `command_end` record at error level (so a "the CLI
// crashed" support report has a forensic trail), the same stack is
// re-emitted on stderr in the runtime's default `panic: <value>\n\n
// <stack>` format so the operator sees what they would have seen
// without our wrapper, and the process exits with code 2 (matching the
// Go runtime's default panic exit code).
func Execute() (err error) {
	// Wired here, not in an init(), because Go runs a package's init
	// functions in filename order: cmd/schema.go's init would fire before
	// cmd/verify.go had registered its command, so half the tree would
	// silently get no completions.
	// Shell completion is the only consumer of the enum registry, so the
	// walk that wires it into every flag is skipped for ordinary runs.
	if len(os.Args) > 1 && strings.HasPrefix(os.Args[1], "__complete") {
		registerEnumCompletions(rootCmd)
	}
	registerHelpCommand(rootCmd)
	registerCompletionGroup(rootCmd)
	recordWritten = false

	defer func() {
		r := recover()
		if r == nil {
			return
		}
		stack := debug.Stack()
		var dur time.Duration
		if !appStartTime.IsZero() {
			dur = time.Since(appStartTime)
		}
		// appLogger is initialized to logging.Discard() at package
		// scope so this is safe to call even when the panic fired
		// before PersistentPreRunE built the real logger.
		appLogger.Error("command_end",
			"duration_ms", dur.Milliseconds(),
			"exit", panicExitCode,
			"panic", fmt.Sprint(r),
			"stack", string(stack),
		)
		ui.Fprintf(os.Stderr, "panic: %v\n\n%s", r, stack)
		os.Exit(panicExitCode)
	}()

	executed, err := rootCmd.ExecuteC()
	// Mirror the final outcome to the log so a single grep over
	// truestamp.log shows every invocation's exit shape, even when
	// the failure short-circuited PersistentPostRun.
	if !appStartTime.IsZero() {
		dur := time.Since(appStartTime)
		switch {
		case err == nil:
			appLogger.Info("command_end", "duration_ms", dur.Milliseconds(), "exit", 0)
		case errors.Is(err, errSilentFail):
			appLogger.Info("command_end", "duration_ms", dur.Milliseconds(), "exit", 1, "silent", true)
		default:
			var ec exitCodeErr
			code := 1
			if errors.As(err, &ec) {
				code = ec.code
			}
			appLogger.Error("command_end",
				"duration_ms", dur.Milliseconds(),
				"exit", code,
				"err", err.Error(),
			)
		}
	}
	if err == nil {
		return nil
	}
	var ec exitCodeErr
	if errors.As(err, &ec) {
		return err
	}
	if !errors.Is(err, errSilentFail) && !silentRun(executed) {
		writeFailure(executed, err)
	}
	return err
}

// rawOutputCommands are R10's exemptions: the pipeline primitives, which
// read --json and --silent from their own flags and ignore the ambient
// setting from config.toml or the environment.
var rawOutputCommands = map[string]bool{
	"truestamp encode": true, "truestamp decode": true, "truestamp jcs": true, "truestamp hash": true,
	"truestamp convert time": true, "truestamp convert id": true, "truestamp convert keyid": true,
}

// silentRun reports whether the command that ran is under --silent, as its
// own output rules read it: an explicit --silent decides, and otherwise the
// ambient setting does, except on rawOutputCommands. Under it a failure
// prints nothing, whichever command it is ("No output, exit code only"),
// where some commands returned errSilentFail and others printed the error.
func silentRun(c *cobra.Command) bool {
	// Before the configuration loads (a bad flag, --silent with --json),
	// the error is a usage error and is always printed.
	if c == nil || appConfig == nil {
		return false
	}
	f := c.Flags().Lookup("silent")
	if f == nil {
		return false
	}
	if f.Changed {
		v, _ := c.Flags().GetBool("silent")
		return v
	}
	return !rawOutputCommands[c.CommandPath()] && appConfig != nil && appConfig.Silent
}

// sessionSaveNotice is the function the root installs with
// auth.SetSaveFailureNotifier. A refreshed OAuth session that neither the
// keychain nor the 0600 file took is logged and, unless the run is silent,
// said once on stderr, terminal or not: nothing recovers it, since the next
// command presents the stored refresh token, which the server has already
// rotated, and the server then revokes the whole chain. The command itself
// goes on with the new token it holds.
func sessionSaveNotice(cmd *cobra.Command, silent bool) func(error) {
	var once sync.Once
	return func(err error) {
		if appLogger != nil {
			appLogger.Warn("session_save_failed", "err", err.Error())
		}
		if silent {
			return
		}
		once.Do(func() {
			ui.Fprintln(cmd.ErrOrStderr(), sessionSaveWarning(err))
		})
	}
}

// sessionSaveWarning is the one wording of a lost session save, shared by
// the root and the console.
func sessionSaveWarning(err error) string {
	return "warning: your sign-in session was refreshed but could not be saved (" + err.Error() +
		"); this command goes on, but the next one will ask you to run 'truestamp auth login' again"
}
