// Package main implements a static launcher and healthcheck binary for the
// scratch Immich server image, replacing shell startup and curl probe scripts.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"
)

const (
	defaultNodeBinary    = "/usr/local/bin/node"
	defaultServerEntry   = "/usr/src/app/server/dist/main.js"
	healthcheckCommand   = "healthcheck"
	immichAdminCommand   = "immich-admin"
	defaultHealthTimeout = 3 * time.Second
	defaultWaitDelay     = 5 * time.Second
)

var errUnexpectedHealthArgs = errors.New("healthcheck does not accept extra arguments")

func cancelCommand(cmd *exec.Cmd) func() error {
	return func() error {
		if cmd.Process != nil {
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				return fmt.Errorf("sending SIGTERM to server: %w", err)
			}
		}
		return nil
	}
}

func defaultCreateCommand(ctx context.Context, argv []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, defaultNodeBinary)
	if len(argv) > 0 {
		cmd.Args = argv
	}
	cmd.Cancel = cancelCommand(cmd)
	cmd.WaitDelay = defaultWaitDelay
	return cmd
}

func defaultExecProcess(ctx context.Context, argv, env []string) error {
	cmd := createCommand(ctx, argv)
	cmd.Env = env
	defer func() {
		cmd.Env = nil
		clear(env)
	}()
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting %s: %w", defaultNodeBinary, err)
	}

	cmd.Env = nil
	clear(env)
	runtime.GC()

	if waitErr := cmd.Wait(); waitErr != nil {
		return fmt.Errorf("running %s: %w", defaultNodeBinary, waitErr)
	}
	return nil
}

func defaultGetEnviron() []string {
	return os.Environ()
}

func defaultLookupEnv(key string) string {
	return os.Getenv(key)
}

var (
	createCommand = defaultCreateCommand
	execProcess   = defaultExecProcess
	exitFunc      = os.Exit
	getEnviron    = defaultGetEnviron
	lookupEnv     = defaultLookupEnv
	checkHealth   = CheckHealth
)

// BuildNodeArgs constructs the argv slice for node so immich-admin runs with
// warnings suppressed to match the official startup wrapper behavior.
func BuildNodeArgs(args []string) []string {
	if len(args) > 0 && args[0] == immichAdminCommand {
		argv := make([]string, 0, len(args)+3)
		argv = append(argv, defaultNodeBinary, "--no-warnings", defaultServerEntry)
		return append(argv, args...)
	}

	argv := make([]string, 0, len(args)+2)
	argv = append(argv, defaultNodeBinary, defaultServerEntry)
	return append(argv, args...)
}

func waitSignal(err error) (syscall.Signal, bool) {
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return 0, false
	}
	status, statusOk := exitErr.Sys().(syscall.WaitStatus)
	if !statusOk || !status.Signaled() {
		return 0, false
	}
	return status.Signal(), true
}

// IsTermination determines whether a process exit resulted from a graceful
// orchestration signal so routine container stops exit cleanly with status 0.
func IsTermination(ctx context.Context, err error) bool {
	if errors.Is(ctx.Err(), context.Canceled) {
		return true
	}
	if sig, ok := waitSignal(err); ok {
		return sig == syscall.SIGTERM || sig == syscall.SIGINT || sig == syscall.SIGKILL
	}
	return false
}

// ExitCode extracts the exit status from a child error so orchestrators and
// CLI callers observe accurate termination codes from node and immich-admin.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if sig, ok := waitSignal(err); ok {
		if sig == syscall.SIGTERM || sig == syscall.SIGINT {
			return 0
		}
		return 128 + int(sig)
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}
	return 1
}

// Run dispatches either the internal HTTP healthcheck or prepares the runtime
// environment and executes the Immich Node.js server with signal forwarding.
func Run(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == healthcheckCommand {
		if len(args) > 1 {
			return errUnexpectedHealthArgs
		}
		healthCtx, cancel := context.WithTimeout(ctx, defaultHealthTimeout)
		defer cancel()
		if err := checkHealth(healthCtx, lookupEnv); err != nil {
			return fmt.Errorf("healthcheck failed: %w", err)
		}
		return nil
	}

	env, err := PrepareEnvironment(getEnviron(), runtime.GOARCH)
	if err != nil {
		return fmt.Errorf("preparing environment: %w", err)
	}

	argv := BuildNodeArgs(args)
	if execErr := execProcess(ctx, argv, env); execErr != nil {
		return fmt.Errorf("starting server: %w", execErr)
	}

	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := Run(ctx, os.Args[1:]); err != nil {
		if IsTermination(ctx, err) {
			exitFunc(0)
			return
		}
		fmt.Fprintf(os.Stderr, "%v\n", err)
		exitFunc(ExitCode(err))
	}
}
