package cli

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/eggoor/eMuster/internal/agent"
	"github.com/eggoor/eMuster/internal/browser"
	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/secret"
)

type deps struct {
	now            func() time.Time
	lookPath       func(string) (string, error)
	newSecret      func(specs map[string]config.SecretSpec, userConfigDir string, env func(string) string) secret.Store
	runAgent       func(ctx context.Context, p config.Provider, workdir, briefPath, logPath string, secrets secret.Store, env []string) (agent.Result, error)
	runCmd         func(ctx context.Context, argv []string, dir string) ([]byte, error)
	runInteractive func(ctx context.Context, argv []string, dir string, stdin io.Reader, stdout, stderr io.Writer) error
	openURL        func(string) error
	httpClient     *http.Client
	sleep          func(context.Context, time.Duration) error
	// isTerminal reports whether someone can answer a question on stdin.
	isTerminal func(stdin io.Reader) bool
}

func defaultDeps() deps {
	return deps{
		now:            time.Now,
		lookPath:       exec.LookPath,
		newSecret:      secret.New,
		runAgent:       agent.Run,
		runCmd:         defaultRunCmd,
		runInteractive: defaultRunInteractive,
		openURL:        browser.Open,
		httpClient:     &http.Client{},
		sleep:          sleepContext,
		isTerminal:     readerIsTerminal,
	}
}

func readerIsTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && secret.IsTerminal(f)
}

// sleepContext waits for d, or until ctx ends, whose error it then returns.
func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func defaultRunCmd(ctx context.Context, argv []string, dir string) ([]byte, error) {
	if len(argv) == 0 {
		return nil, os.ErrInvalid
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	return cmd.CombinedOutput()
}

func defaultRunInteractive(ctx context.Context, argv []string, dir string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(argv) == 0 {
		return os.ErrInvalid
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

var cliDeps = defaultDeps()
