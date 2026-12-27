package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"
)

type mockHealthState struct {
	err error
}

type mockFileInfo struct{}

func (mockFileInfo) Name() string       { return "fixture" }
func (mockFileInfo) Size() int64        { return 0 }
func (mockFileInfo) Mode() fs.FileMode  { return 0o600 }
func (mockFileInfo) ModTime() time.Time { return time.Time{} }
func (mockFileInfo) IsDir() bool        { return false }
func (mockFileInfo) Sys() any           { return nil }

type mockRoundTripper struct {
	err        error
	body       io.ReadCloser
	statusCode int
}

func (m *mockRoundTripper) RoundTrip(_ *http.Request) (*http.Response, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &http.Response{StatusCode: m.statusCode, Body: m.body, Header: make(http.Header)}, nil
}

type failingReadCloser struct {
	reader   io.Reader
	readErr  error
	closeErr error
}

func (f *failingReadCloser) Read(p []byte) (int, error) {
	if f.reader != nil {
		return f.reader.Read(p)
	}
	return 0, f.readErr
}

func (f *failingReadCloser) Close() error { return f.closeErr }

var (
	errMockExec     = errors.New("simulated exec failure")
	errMockHealth   = errors.New("simulated healthcheck failure")
	errMockStat     = errors.New("simulated stat failure")
	errMockStatOpen = errors.New("simulated open file stat failure")
	errMockReadAll  = errors.New("simulated read all failure")
	errMockClose    = errors.New("simulated close failure")
	errMockNetwork  = errors.New("simulated network error")
	errMockBodyRead = errors.New("simulated body read error")
	errMockRequest  = errors.New("simulated request build error")
)

var (
	recordedExecArgs []string
	recordedExecEnv  []string
	recordedExitCode int
	healthState      = &mockHealthState{}
	mockFiles        map[string][]byte
	mockExistPaths   map[string]bool
	mockCPUCount     int
	closeCallCount   int
	closeFailAtCall  int
	activeTransport  http.RoundTripper
)

func setupEnvMocks(t *testing.T, files map[string]string, exists []string, cpuCount int) {
	t.Helper()
	origRead, origStat, origCPU := readFile, statFile, numCPU
	mockFiles = make(map[string][]byte, len(files))
	for k, v := range files {
		mockFiles[k] = []byte(v)
	}
	mockExistPaths = make(map[string]bool, len(exists))
	for _, p := range exists {
		mockExistPaths[p] = true
	}
	mockCPUCount = cpuCount
	readFile, statFile, numCPU = mockReadFile, mockStatFile, mockNumCPU
	t.Cleanup(func() { readFile, statFile, numCPU = origRead, origStat, origCPU })
}

func mockExecSuccess(_ context.Context, argv, env []string) error {
	recordedExecArgs, recordedExecEnv = argv, env
	return nil
}

func mockExecFail(_ context.Context, _, _ []string) error { return errMockExec }

func mockExecTerminated(ctx context.Context, _, _ []string) error {
	return exec.CommandContext(ctx, "sh", "-c", "kill -TERM $$").Run()
}

func mockSuccessfulCommand(ctx context.Context, _ []string) *exec.Cmd {
	return exec.CommandContext(ctx, "true")
}

func mockFailingCommand(ctx context.Context, _ []string) *exec.Cmd {
	return exec.CommandContext(ctx, "false")
}

func mockNonExistentCommand(ctx context.Context, _ []string) *exec.Cmd {
	return exec.CommandContext(ctx, "/nonexistent/immich-node-binary")
}

func mockExitCapture(code int)      { recordedExitCode = code }
func mockGetEnvironEmpty() []string { return []string{} }
func mockGetEnvironInvalidSecret() []string {
	return []string{"DB_PASSWORD_FILE=/nonexistent/secret-fixture"}
}
func mockLookupEnvEmpty(_ string) string                             { return "" }
func mockCheckHealth(_ context.Context, _ func(string) string) error { return healthState.err }

func mockReadFile(path string) ([]byte, error) {
	if data, ok := mockFiles[path]; ok {
		copied := make([]byte, len(data))
		copy(copied, data)
		return copied, nil
	}
	return nil, os.ErrNotExist
}

func mockStatFile(path string) (os.FileInfo, error) {
	if mockExistPaths[path] {
		return mockFileInfo{}, nil
	}
	return nil, errMockStat
}

func mockStatOpenFileFail(_ *os.File) (os.FileInfo, error) { return nil, errMockStatOpen }
func mockNumCPU() int                                      { return mockCPUCount }
func mockReadAllFail(_ io.Reader) ([]byte, error)          { return nil, errMockReadAll }

func mockCloseResource(c io.Closer) error {
	closeCallCount++
	origErr := c.Close()
	if closeCallCount == closeFailAtCall {
		return errMockClose
	}
	return origErr
}

func mockGetTransport() http.RoundTripper { return activeTransport }

func mockFailingCreateRequest(_ context.Context, _, _ string, _ io.Reader) (*http.Request, error) {
	return nil, errMockRequest
}
