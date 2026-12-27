package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"testing"
)

func TestBuildNodeArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "default_server_invocation", want: []string{defaultNodeBinary, defaultServerEntry}},
		{name: "extra_arguments_forwarded", args: []string{"--experimental-flag"}, want: []string{defaultNodeBinary, defaultServerEntry, "--experimental-flag"}},
		{name: "immich_admin_suppresses_warnings", args: []string{immichAdminCommand, "reset-admin-password"}, want: []string{defaultNodeBinary, "--no-warnings", defaultServerEntry, immichAdminCommand, "reset-admin-password"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BuildNodeArgs(tt.args); !slices.Equal(got, tt.want) {
				t.Fatalf("BuildNodeArgs(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

func TestDefaultCreateCommand(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name     string
		argv     []string
		wantArgs []string
	}{
		{name: "empty_argv_uses_default_node_binary", wantArgs: []string{defaultNodeBinary}},
		{name: "explicit_argv_preserved", argv: []string{defaultNodeBinary, defaultServerEntry}, wantArgs: []string{defaultNodeBinary, defaultServerEntry}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := defaultCreateCommand(ctx, tt.argv)
			if !slices.Equal(cmd.Args, tt.wantArgs) {
				t.Fatalf("args = %v, want %v", cmd.Args, tt.wantArgs)
			}
			if cmd.WaitDelay != defaultWaitDelay {
				t.Fatalf("WaitDelay = %v, want %v", cmd.WaitDelay, defaultWaitDelay)
			}
		})
	}

	t.Run("cancel_before_start_returns_nil", func(t *testing.T) {
		if err := defaultCreateCommand(ctx, nil).Cancel(); err != nil {
			t.Fatalf("Cancel() unexpected error: %v", err)
		}
	})

	t.Run("cancel_signals_running_process", func(t *testing.T) {
		cmd := exec.CommandContext(ctx, "sleep", "10")
		cancelFn := cancelCommand(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatalf("Start() unexpected error: %v", err)
		}
		if err := cancelFn(); err != nil {
			t.Fatalf("cancelFn() unexpected error: %v", err)
		}
		if waitErr := cmd.Wait(); !IsTermination(ctx, waitErr) {
			t.Fatalf("expected termination error, got %v", waitErr)
		}
	})

	t.Run("cancel_after_exit_returns_error", func(t *testing.T) {
		cmd := exec.CommandContext(ctx, "true")
		cancelFn := cancelCommand(cmd)
		if err := cmd.Run(); err != nil {
			t.Fatalf("Run() unexpected error: %v", err)
		}
		if err := cancelFn(); err == nil {
			t.Fatal("expected error signaling finished process")
		}
	})
}

func TestDefaultExecProcess(t *testing.T) {
	ctx := context.Background()
	origCreate := createCommand
	t.Cleanup(func() { createCommand = origCreate })

	tests := []struct {
		create  func(context.Context, []string) *exec.Cmd
		name    string
		wantErr bool
	}{
		{name: "missing_binary_errors", create: mockNonExistentCommand, wantErr: true},
		{name: "nonzero_exit_errors", create: mockFailingCommand, wantErr: true},
		{name: "success_returns_nil", create: mockSuccessfulCommand},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			createCommand = tt.create
			err := defaultExecProcess(ctx, []string{"node"}, []string{"FOO=BAR"})
			if tt.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestIsTerminationAndExitCode(t *testing.T) {
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	sigTermErr := exec.CommandContext(context.Background(), "sh", "-c", "kill -TERM $$").Run()
	sigKillErr := exec.CommandContext(context.Background(), "sh", "-c", "kill -KILL $$").Run()
	exitFailErr := exec.CommandContext(context.Background(), "false").Run()

	tests := []struct {
		ctx      context.Context
		err      error
		name     string
		wantTerm bool
		wantCode int
	}{
		{name: "nil_error", ctx: context.Background(), wantCode: 0},
		{name: "canceled_context", ctx: canceledCtx, err: errMockExec, wantTerm: true, wantCode: 1},
		{name: "sigterm_exit", ctx: context.Background(), err: sigTermErr, wantTerm: true, wantCode: 0},
		{name: "sigkill_exit", ctx: context.Background(), err: sigKillErr, wantTerm: true, wantCode: 137},
		{name: "nonzero_exit", ctx: context.Background(), err: exitFailErr, wantCode: 1},
		{name: "generic_error", ctx: context.Background(), err: errMockExec, wantCode: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsTermination(tt.ctx, tt.err); got != tt.wantTerm {
				t.Fatalf("IsTermination() = %v, want %v", got, tt.wantTerm)
			}
			if got := ExitCode(tt.err); got != tt.wantCode {
				t.Fatalf("ExitCode() = %d, want %d", got, tt.wantCode)
			}
		})
	}
}

func TestRun(t *testing.T) {
	origExec, origEnviron, origLookup, origHealth := execProcess, getEnviron, lookupEnv, checkHealth
	t.Cleanup(func() {
		execProcess, getEnviron, lookupEnv, checkHealth = origExec, origEnviron, origLookup, origHealth
	})
	lookupEnv, checkHealth, getEnviron, execProcess = mockLookupEnvEmpty, mockCheckHealth, mockGetEnvironEmpty, mockExecSuccess

	tests := []struct {
		setup   func()
		wantErr error
		name    string
		args    []string
	}{
		{name: "healthcheck_success", args: []string{healthcheckCommand}, setup: func() { healthState.err = nil }},
		{name: "healthcheck_extra_args", args: []string{healthcheckCommand, "extra"}, setup: func() { healthState.err = nil }, wantErr: errUnexpectedHealthArgs},
		{name: "healthcheck_failure", args: []string{healthcheckCommand}, setup: func() { healthState.err = errMockHealth }, wantErr: errMockHealth},
		{name: "server_exec_success", setup: func() { getEnviron, execProcess = mockGetEnvironEmpty, mockExecSuccess }},
		{name: "server_exec_failure", setup: func() { getEnviron, execProcess = mockGetEnvironEmpty, mockExecFail }, wantErr: errMockExec},
		{name: "env_prepare_failure", setup: func() { getEnviron, execProcess = mockGetEnvironInvalidSecret, mockExecSuccess }, wantErr: os.ErrNotExist},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recordedExecArgs, recordedExecEnv = nil, nil
			tt.setup()
			err := Run(context.Background(), tt.args)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Run() error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Run() unexpected error: %v", err)
			}
			if len(tt.args) == 0 && (len(recordedExecArgs) == 0 || recordedExecArgs[0] != defaultNodeBinary) {
				t.Fatalf("Run() argv = %v, want leading %q", recordedExecArgs, defaultNodeBinary)
			}
		})
	}
}

func TestMainExitBehavior(t *testing.T) {
	origArgs, origExit, origHealth, origExec, origEnviron := os.Args, exitFunc, checkHealth, execProcess, getEnviron
	t.Cleanup(func() {
		os.Args, exitFunc, checkHealth, execProcess, getEnviron = origArgs, origExit, origHealth, origExec, origEnviron
	})

	os.Args = []string{"immich-launcher", healthcheckCommand}
	exitFunc, checkHealth = mockExitCapture, mockCheckHealth

	recordedExitCode, healthState.err = -1, nil
	main()
	if recordedExitCode != -1 {
		t.Fatalf("expected no exit on success, got %d", recordedExitCode)
	}

	healthState.err = errMockHealth
	main()
	if recordedExitCode != 1 {
		t.Fatalf("expected exit 1 on failure, got %d", recordedExitCode)
	}

	os.Args = []string{"immich-launcher"}
	getEnviron, execProcess, recordedExitCode = mockGetEnvironEmpty, mockExecTerminated, -1
	main()
	if recordedExitCode != 0 {
		t.Fatalf("expected exit 0 on termination, got %d", recordedExitCode)
	}
}

func TestDefaultHelpers(t *testing.T) {
	if defaultGetEnviron() == nil {
		t.Fatal("defaultGetEnviron() returned nil")
	}
	if defaultLookupEnv("PATH") == "" {
		t.Log("PATH is empty in test environment")
	}
}
