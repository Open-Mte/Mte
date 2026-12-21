package gitview

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// CommandLog describes a single Git command execution.
type CommandLog struct {
	Dir      string
	Args     []string
	Duration time.Duration
	Err      error
}

// Observer receives Git command execution events attached to a context.
type Observer func(CommandLog)

type observerKey struct{}

// WithObserver attaches a Git command observer to ctx.
func WithObserver(ctx context.Context, fn Observer) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, observerKey{}, fn)
}

func observerFromContext(ctx context.Context) Observer {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(observerKey{}).(Observer)
	return fn
}

// FormatCommand renders a concise, credential-safe summary such as
// "> git status --porcelain=v1 [10ms]".
func (l CommandLog) FormatCommand() string {
	args := cleanLogArgs(l.Args)
	ms := l.Duration.Milliseconds()
	if len(args) == 0 {
		return fmt.Sprintf("> git [%dms]", ms)
	}
	return fmt.Sprintf("> git %s [%dms]", strings.Join(args, " "), ms)
}

func observe(ctx context.Context, root string, args []string, start time.Time, err error) {
	fn := observerFromContext(ctx)
	if fn == nil {
		return
	}
	fn(CommandLog{
		Dir:      root,
		Args:     append([]string(nil), args...),
		Duration: time.Since(start),
		Err:      err,
	})
}

func outputCommand(ctx context.Context, root string, args ...string) ([]byte, error) {
	start := time.Now()
	out, err := command(ctx, root, args...).Output()
	observe(ctx, root, args, start, err)
	return out, err
}

func runOnly(ctx context.Context, root string, args ...string) error {
	start := time.Now()
	err := command(ctx, root, args...).Run()
	observe(ctx, root, args, start, err)
	return err
}

func runGitObserved(ctx context.Context, root string, args []string, cmd *exec.Cmd) error {
	start := time.Now()
	err := runGit(cmd)
	observe(ctx, root, args, start, err)
	return err
}

func cleanLogArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--no-pager", "--no-optional-locks":
			continue
		case "-c":
			if i+1 < len(args) {
				next := args[i+1]
				if strings.HasPrefix(next, "core.fsmonitor=") ||
					strings.HasPrefix(next, "core.hooksPath=") ||
					strings.HasPrefix(next, "filter.") ||
					strings.HasPrefix(next, "credential.interactive=") {
					i++
					continue
				}
			}
		}
		out = append(out, sanitizeLogArg(arg))
	}
	return out
}

func sanitizeLogArg(arg string) string {
	if strings.Contains(arg, "://") {
		if u, err := url.Parse(arg); err == nil && u.User != nil {
			u.User = url.User("redacted")
			arg = u.String()
		}
	}
	if arg == "" || strings.ContainsAny(arg, " \t\r\n") {
		return fmt.Sprintf("%q", arg)
	}
	return arg
}
