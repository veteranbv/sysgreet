package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
)

// ErrUserCanceled indicates the user chose to cancel during an interactive prompt.
var ErrUserCanceled = errors.New("sysgreet bootstrap canceled by user")

// Action describes what happened during bootstrap.
type Action string

const (
	ActionSkipped     Action = "skipped"
	ActionCreated     Action = "created"
	ActionOverwritten Action = "overwritten"
	ActionKept        Action = "kept"
)

// IO bundles input/output writers used during bootstrap operations.
type IO struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

type Options struct {
	FlagPolicy  string
	EnvPolicy   string
	Interactive bool
}

// Result captures the outcome of the bootstrap flow.
type Result struct {
	Action     Action
	ConfigPath string
	BackupPath string
	Policy     PolicyValue
	Prompted   bool
}

func normalizeIO(ioCfg IO) IO {
	if ioCfg.Stdin == nil {
		ioCfg.Stdin = strings.NewReader("")
	}
	if ioCfg.Stdout == nil {
		ioCfg.Stdout = io.Discard
	}
	if ioCfg.Stderr == nil {
		ioCfg.Stderr = io.Discard
	}
	return ioCfg
}

// Bootstrap ensures the sysgreet configuration exists according to policy.
func Bootstrap(ctx context.Context, cfgPath string, ioCfg IO, opts Options) (Result, error) {
	ioCfg = normalizeIO(ioCfg)

	if cfgPath == "" {
		return Result{}, fmt.Errorf("bootstrap: config path required")
	}

	if ctx == nil {
		ctx = context.Background()
	}

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	resolution, err := ResolvePolicy(opts.FlagPolicy, opts.EnvPolicy, opts.Interactive)
	if err != nil {
		return Result{}, err
	}

	now := time.Now()

	result := Result{
		ConfigPath: cfgPath,
		Policy:     resolution.Value,
	}

	info, statErr := os.Stat(cfgPath)
	if errors.Is(statErr, fs.ErrNotExist) {
		// A link whose target is missing, say on a drive that is not mounted,
		// is still the user's config.
		info, statErr = os.Lstat(cfgPath)
	}
	if statErr == nil {
		if info.IsDir() {
			return result, fmt.Errorf("bootstrap: config path %s is a directory", cfgPath)
		}
		policy := resolution.Value
		if policy == PolicyPrompt && !resolution.Interactive {
			policy = PolicyKeep
		}
		return handleExistingConfig(ctx, cfgPath, ioCfg, result, policy, now)
	}

	// statErr is non-nil here; check if it's something other than "not exists"
	if !errors.Is(statErr, fs.ErrNotExist) {
		return result, fmt.Errorf("bootstrap: stat config: %w", statErr)
	}

	return createNewConfig(ctx, cfgPath, ioCfg.Stderr, result, now)
}

func handleExistingConfig(ctx context.Context, cfgPath string, ioCfg IO, result Result, policy PolicyValue, now time.Time) (Result, error) {
	switch policy {
	case PolicyKeep:
		result.Action = ActionKept
		logStatus(ioCfg.Stderr, result.Action, cfgPath, "")
		return result, nil
	case PolicyOverwrite:
		return overwriteConfig(ctx, cfgPath, ioCfg.Stderr, result, now)
	case PolicyPrompt:
		return handlePromptOverwrite(ctx, cfgPath, ioCfg, result, now)
	default:
		return result, fmt.Errorf("bootstrap: unsupported policy %s", policy)
	}
}

func overwriteConfig(ctx context.Context, cfgPath string, stderr io.Writer, result Result, now time.Time) (Result, error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	data, err := renderDefaultConfig(now, cfgPath)
	if err != nil {
		return result, fmt.Errorf("bootstrap: render default config: %w", err)
	}
	// The new file must be complete before the old one moves, or a full disk
	// would leave no config at all.
	tmpPath, err := writeTempFile(cfgPath, data, 0o644)
	if err != nil {
		return result, fmt.Errorf("bootstrap: write default config: %w", err)
	}
	backupPath, err := replaceWithBackup(tmpPath, cfgPath, now)
	if err != nil {
		_ = os.Remove(tmpPath)
		return result, fmt.Errorf("bootstrap: replace existing config: %w", err)
	}
	result.Action = ActionOverwritten
	result.BackupPath = backupPath
	logStatus(stderr, result.Action, cfgPath, backupPath)
	return result, nil
}

func handlePromptOverwrite(ctx context.Context, cfgPath string, ioCfg IO, result Result, now time.Time) (Result, error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	outcome, err := PromptForOverwrite(ioCfg, cfgPath)
	if err != nil {
		return result, err
	}
	result.Prompted = true
	switch outcome.Decision {
	case PromptKeep:
		result.Action = ActionKept
		logStatus(ioCfg.Stderr, result.Action, cfgPath, "")
		return result, nil
	case PromptOverwrite:
		return overwriteConfig(ctx, cfgPath, ioCfg.Stderr, result, now)
	case PromptCancel:
		result.Action = ActionSkipped
		return result, ErrUserCanceled
	default:
		return result, fmt.Errorf("bootstrap: unknown prompt decision %s", outcome.Decision)
	}
}

// createNewConfig writes the starter config. The policy only governs what
// happens to an existing file, so a missing one is always created.
func createNewConfig(ctx context.Context, cfgPath string, stderr io.Writer, result Result, now time.Time) (Result, error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}

	data, err := renderDefaultConfig(now, cfgPath)
	if err != nil {
		return result, fmt.Errorf("bootstrap: render default config: %w", err)
	}

	if err := AtomicWriteFile(cfgPath, data, 0o644); err != nil {
		return result, fmt.Errorf("bootstrap: write default config: %w", err)
	}

	result.Action = ActionCreated
	logStatus(stderr, result.Action, cfgPath, "")
	return result, nil
}
