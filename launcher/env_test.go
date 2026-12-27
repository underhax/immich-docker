package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDefaultReadAndStatFile(t *testing.T) {
	tempDir := t.TempDir()
	secretFile := filepath.Join(tempDir, "secret.txt")
	largeFile := filepath.Join(tempDir, "large.txt")
	subDir := filepath.Join(tempDir, "subdir")
	if err := os.WriteFile(secretFile, []byte("fake-secret\n"), 0o600); err != nil {
		t.Fatalf("writing secret fixture: %v", err)
	}
	if err := os.WriteFile(largeFile, bytes.Repeat([]byte("a"), maxReadFileBytes+1), 0o600); err != nil {
		t.Fatalf("writing large fixture: %v", err)
	}
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatalf("creating subdir fixture: %v", err)
	}

	origClose, origReadAll, origStatOpen := closeResource, readAll, statOpenFile
	t.Cleanup(func() { closeResource, readAll, statOpenFile = origClose, origReadAll, origStatOpen })

	tests := []struct {
		setup   func()
		wantErr error
		name    string
		path    string
		want    string
	}{
		{name: "reads_regular_file", path: secretFile, want: "fake-secret\n"},
		{name: "rejects_relative_path", path: "relative/secret.txt", wantErr: errRelativePath},
		{name: "missing_parent_directory", path: filepath.Join(tempDir, "no-dir", "secret.txt"), wantErr: os.ErrNotExist},
		{name: "missing_file_in_existing_dir", path: filepath.Join(tempDir, "missing.txt"), wantErr: os.ErrNotExist},
		{name: "rejects_directory_path", path: subDir, wantErr: errNotRegularFile},
		{name: "propagates_stat_open_error", path: secretFile, setup: func() { statOpenFile = mockStatOpenFileFail }, wantErr: errMockStatOpen},
		{name: "rejects_oversized_file", path: largeFile, wantErr: errFileTooLarge},
		{name: "propagates_read_all_error", path: secretFile, setup: func() { readAll = mockReadAllFail }, wantErr: errMockReadAll},
		{name: "propagates_file_close_error", path: secretFile, setup: func() { closeResource = mockCloseResource; closeFailAtCall = 1 }, wantErr: errMockClose},
		{name: "propagates_root_close_error", path: secretFile, setup: func() { closeResource = mockCloseResource; closeFailAtCall = 2 }, wantErr: errMockClose},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			closeResource, readAll, statOpenFile = origClose, origReadAll, origStatOpen
			closeCallCount, closeFailAtCall = 0, 0
			if tt.setup != nil {
				tt.setup()
			}

			data, err := defaultReadFile(tt.path)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("defaultReadFile() error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("defaultReadFile() unexpected error: %v", err)
			}
			if string(data) != tt.want {
				t.Fatalf("defaultReadFile() = %q, want %q", data, tt.want)
			}
		})
	}

	if _, err := defaultStatFile(secretFile); err != nil {
		t.Fatalf("defaultStatFile() unexpected error: %v", err)
	}
	if _, err := defaultStatFile(filepath.Join(tempDir, "missing.txt")); err == nil {
		t.Fatal("defaultStatFile() expected error on missing file")
	}
}

func TestDefaultFileHelpers(t *testing.T) {
	if err := defaultCloseResource(&failingReadCloser{closeErr: errMockClose}); !errors.Is(err, errMockClose) {
		t.Fatalf("defaultCloseResource() error = %v, want %v", err, errMockClose)
	}
	if _, err := defaultReadAll(&failingReadCloser{readErr: errMockReadAll}); !errors.Is(err, errMockReadAll) {
		t.Fatalf("defaultReadAll() error = %v, want %v", err, errMockReadAll)
	}
	closedFile, err := os.CreateTemp(t.TempDir(), "closed-*")
	if err != nil {
		t.Fatalf("creating temp fixture: %v", err)
	}
	if closeErr := closedFile.Close(); closeErr != nil {
		t.Fatalf("closing temp fixture: %v", closeErr)
	}
	if _, statErr := defaultStatOpenFile(closedFile); statErr == nil {
		t.Fatal("defaultStatOpenFile() expected error on closed file")
	}
}

func TestPrepareEnvironment(t *testing.T) {
	tests := []struct {
		files     map[string]string
		wantErr   error
		name      string
		goarch    string
		baseEnv   []string
		exists    []string
		wantItems []string
		wantGone  []string
		cpuCount  int
	}{
		{
			name: "loads_file_secret_strips_pointer_and_unsafe_env_vars",
			baseEnv: []string{
				"DB_PASSWORD=old",
				"DB_PASSWORD_FILE=/run/secrets/db_password",
				"LD_PRELOAD=/evil.so",
				"LD_AUDIT=/audit.so",
				"LD_DEBUG=all",
				"LD_LIBRARY_PATH=/tmp/lib",
				"GCONV_PATH=/tmp/gconv",
				"PERL5OPT=-Mevil",
				"PERL5LIB=/tmp/perl",
				"PERLLIB=/tmp/perl",
				"NODE_OPTIONS=--inspect",
				"OPENSSL_CONF=/tmp/openssl.cnf",
				"MAGICK_CODER_MODULE_PATH=/tmp/coders",
				"GIO_EXTRA_MODULES=/tmp/gio",
				"PATH=/tmp/evil",
				"MAGICK_CONFIGURE_PATH=/tmp/evil",
				"SSL_CERT_FILE=/tmp/evil.crt",
				"HOME=/root",
				"NODE_ENV=development",
				"NODE_VERSION=spoofed",
				"KEEP=1",
			},
			files: map[string]string{
				"/run/secrets/db_password": "fake-password\r\n",
				nodeVersionPath:            "26.15.1\n",
			},
			exists: []string{mimallocAmd64Path},
			wantItems: []string{
				"DB_PASSWORD=fake-password",
				"KEEP=1",
				"LD_PRELOAD=" + mimallocAmd64Path,
				"MIMALLOC_PURGE_DELAY=0",
				"PATH=/usr/local/bin:/usr/bin",
				"HOME=/tmp",
				"NODE_ENV=production",
				"NODE_VERSION=26.15.1",
				"MAGICK_CONFIGURE_PATH=/etc/ImageMagick",
				"SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt",
			},
			wantGone: []string{
				"DB_PASSWORD_FILE=/run/secrets/db_password",
				"LD_PRELOAD=/evil.so",
				"LD_AUDIT=/audit.so",
				"LD_DEBUG=all",
				"LD_LIBRARY_PATH=/tmp/lib",
				"GCONV_PATH=/tmp/gconv",
				"PERL5OPT=-Mevil",
				"PERL5LIB=/tmp/perl",
				"PERLLIB=/tmp/perl",
				"NODE_OPTIONS=--inspect",
				"NODE_VERSION=spoofed",
				"OPENSSL_CONF=/tmp/openssl.cnf",
				"MAGICK_CODER_MODULE_PATH=/tmp/coders",
				"GIO_EXTRA_MODULES=/tmp/gio",
			},
		},
		{
			name:    "credentials_directory_fallback_arm64",
			goarch:  "arm64",
			baseEnv: []string{"MIMALLOC_PURGE_DELAY=5", "UV_THREADPOOL_SIZE=12", "CPU_CORES=8", "CREDENTIALS_DIRECTORY=/run/systemd-dir"},
			files:   map[string]string{"/run/systemd-dir/REDIS_PASSWORD": "fake-redis-token\n"},
			exists:  []string{"/run/systemd-dir/REDIS_PASSWORD", mimallocArm64Path},
			wantItems: []string{
				"REDIS_PASSWORD=fake-redis-token",
				"LD_PRELOAD=" + mimallocArm64Path,
				"MIMALLOC_PURGE_DELAY=5",
				"UV_THREADPOOL_SIZE=12",
			},
			wantGone: []string{"CREDENTIALS_DIRECTORY=/run/systemd-dir"},
		},
		{
			name:     "ignores_relative_credentials_directory",
			baseEnv:  []string{"CREDENTIALS_DIRECTORY=relative/creds"},
			wantGone: []string{"REDIS_PASSWORD="},
		},
		{
			name:      "sets_uv_threadpool_above_four_cores",
			goarch:    "s390x",
			baseEnv:   []string{"INVALID_ENTRY_WITHOUT_EQUALS", "=empty-key"},
			cpuCount:  6,
			wantItems: []string{"UV_THREADPOOL_SIZE=6"},
			wantGone:  []string{"LD_PRELOAD="},
		},
		{
			name:     "omits_uv_threadpool_for_four_or_fewer_cores",
			baseEnv:  []string{"CPU_CORES=4"},
			files:    map[string]string{nodeVersionPath: "   \n"},
			wantGone: []string{"UV_THREADPOOL_SIZE=4", "NODE_VERSION="},
		},
		{
			name:    "missing_secret_file_returns_error",
			baseEnv: []string{"DB_URL_FILE=/run/secrets/absent_db_url"},
			wantErr: os.ErrNotExist,
		},
		{
			name:    "nul_byte_in_secret_returns_error",
			baseEnv: []string{"DB_URL_FILE=/run/secrets/nul_db_url"},
			files:   map[string]string{"/run/secrets/nul_db_url": "bad\x00value\n"},
			wantErr: errInvalidSecretValue,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cpuCount := tt.cpuCount
			if cpuCount == 0 {
				cpuCount = 2
			}
			setupEnvMocks(t, tt.files, tt.exists, cpuCount)

			goarch := tt.goarch
			if goarch == "" {
				goarch = "amd64"
			}
			got, err := PrepareEnvironment(tt.baseEnv, goarch)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("PrepareEnvironment() error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("PrepareEnvironment() unexpected error: %v", err)
			}

			for _, item := range tt.wantItems {
				if !slices.Contains(got, item) {
					t.Errorf("PrepareEnvironment() missing %q in %v", item, got)
				}
			}
			for _, absent := range tt.wantGone {
				if slices.Contains(got, absent) {
					t.Errorf("PrepareEnvironment() unexpectedly kept %q in %v", absent, got)
				}
			}
		})
	}
}
