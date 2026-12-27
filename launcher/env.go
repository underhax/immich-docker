package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	credentialsDirEnv   = "CREDENTIALS_DIRECTORY"
	ldPreloadEnv        = "LD_PRELOAD"
	mimallocDelayEnv    = "MIMALLOC_PURGE_DELAY"
	cpuCoresEnv         = "CPU_CORES"
	uvThreadpoolSizeEnv = "UV_THREADPOOL_SIZE"
	nodeVersionEnv      = "NODE_VERSION"
	nodeVersionPath     = "/build/node-version"

	mimallocAmd64Path = "/usr/lib/x86_64-linux-gnu/libmimalloc.so.3"
	mimallocArm64Path = "/usr/lib/aarch64-linux-gnu/libmimalloc.so.3"

	defaultUVThreadpoolLimit = 4
	maxReadFileBytes         = 64 * 1024
)

var (
	errRelativePath       = errors.New("file path must be absolute")
	errFileTooLarge       = errors.New("file exceeds maximum allowed size")
	errNotRegularFile     = errors.New("path is not a regular file")
	errInvalidSecretValue = errors.New("secret value contains NUL byte")
)

type envPair struct {
	key string
	val string
}

var (
	secretMappings = []envPair{
		{key: "DB_URL_FILE", val: "DB_URL"},
		{key: "DB_HOSTNAME_FILE", val: "DB_HOSTNAME"},
		{key: "DB_DATABASE_NAME_FILE", val: "DB_DATABASE_NAME"},
		{key: "DB_USERNAME_FILE", val: "DB_USERNAME"},
		{key: "DB_PASSWORD_FILE", val: "DB_PASSWORD"},
		{key: "REDIS_PASSWORD_FILE", val: "REDIS_PASSWORD"},
	}

	unsafeRuntimeEnvVars = []string{
		ldPreloadEnv, "LD_AUDIT", "LD_DEBUG", "LD_LIBRARY_PATH", "LD_PROFILE", "LD_ORIGIN_PATH",
		"GCONV_PATH", "HOSTALIASES", "RES_OPTIONS",
		"PERL5OPT", "PERL5LIB", "PERLLIB", "PERL5DB", "PERL5DB_THREADED",
		"NODE_OPTIONS", "NODE_EXTRA_CA_CERTS", "NODE_PATH",
		"OPENSSL_CONF", "OPENSSL_MODULES", "OPENSSL_ENGINES",
		"MAGICK_CODER_MODULE_PATH", "MAGICK_FILTER_MODULE_PATH", "MAGICK_HOME", "MAGICK_TEMPORARY_PATH",
		"GIO_EXTRA_MODULES", "GIOMODULEDIR", "GDK_PIXBUF_MODULE_FILE", "GDK_PIXBUF_MODULEDIR", "VIPS_MODULEDIR",
	}

	pinnedRuntimeEnvVars = []envPair{
		{key: "PATH", val: "/usr/local/bin:/usr/bin"},
		{key: "HOME", val: "/tmp"},
		{key: "NODE_ENV", val: "production"},
		{key: "MAGICK_CONFIGURE_PATH", val: "/etc/ImageMagick"},
		{key: "SSL_CERT_FILE", val: "/etc/ssl/certs/ca-certificates.crt"},
	}
)

func defaultCloseResource(c io.Closer) error {
	if err := c.Close(); err != nil {
		return fmt.Errorf("closing resource: %w", err)
	}
	return nil
}

func defaultReadAll(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading resource: %w", err)
	}
	return data, nil
}

func defaultStatOpenFile(f *os.File) (os.FileInfo, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stating open file: %w", err)
	}
	return info, nil
}

func defaultReadFile(path string) (data []byte, err error) {
	cleanPath := filepath.Clean(path)
	if !filepath.IsAbs(cleanPath) {
		return nil, fmt.Errorf("path %q: %w", cleanPath, errRelativePath)
	}

	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		return nil, fmt.Errorf("opening parent directory for %q: %w", cleanPath, err)
	}
	defer func() {
		if closeErr := closeResource(root); closeErr != nil && err == nil {
			err = fmt.Errorf("closing root for %q: %w", cleanPath, closeErr)
		}
	}()

	file, err := root.Open(filepath.Base(cleanPath))
	if err != nil {
		return nil, fmt.Errorf("opening %q: %w", cleanPath, err)
	}
	defer func() {
		if closeErr := closeResource(file); closeErr != nil && err == nil {
			err = fmt.Errorf("closing %q: %w", cleanPath, closeErr)
		}
	}()

	info, err := statOpenFile(file)
	if err != nil {
		return nil, fmt.Errorf("inspecting %q: %w", cleanPath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("opening %q: %w", cleanPath, errNotRegularFile)
	}

	data, err = readAll(io.LimitReader(file, maxReadFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %q: %w", cleanPath, err)
	}
	if len(data) > maxReadFileBytes {
		clear(data)
		return nil, fmt.Errorf("reading %q: %w", cleanPath, errFileTooLarge)
	}
	return data, nil
}

func defaultStatFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("stating %q: %w", path, err)
	}
	return info, nil
}

var (
	closeResource = defaultCloseResource
	readAll       = defaultReadAll
	statOpenFile  = defaultStatOpenFile
	readFile      = defaultReadFile
	statFile      = defaultStatFile
)

type envStore struct {
	values map[string]string
	order  []string
}

func newEnvStore(baseEnv []string) *envStore {
	store := &envStore{
		order:  make([]string, 0, len(baseEnv)),
		values: make(map[string]string, len(baseEnv)),
	}
	for _, entry := range baseEnv {
		key, val, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			continue
		}
		store.set(key, val)
	}
	return store
}

func (s *envStore) get(key string) string {
	return s.values[key]
}

func (s *envStore) set(key, val string) {
	if _, exists := s.values[key]; !exists {
		s.order = append(s.order, key)
	}
	s.values[key] = val
}

func (s *envStore) delete(key string) {
	delete(s.values, key)
}

func (s *envStore) toSlice() []string {
	result := make([]string, 0, len(s.values))
	for _, key := range s.order {
		if val, exists := s.values[key]; exists {
			result = append(result, key+"="+val)
		}
	}
	return result
}

func resolveSecretPath(store *envStore, mapping envPair) string {
	if filePath := store.get(mapping.key); filePath != "" {
		return filePath
	}

	credDir := store.get(credentialsDirEnv)
	if credDir == "" || !filepath.IsAbs(credDir) {
		return ""
	}

	candidate := filepath.Join(credDir, mapping.val)
	if _, err := statFile(candidate); err == nil {
		return candidate
	}
	return ""
}

func applySecrets(store *envStore) error {
	for _, mapping := range secretMappings {
		secretPath := resolveSecretPath(store, mapping)
		if secretPath == "" {
			continue
		}

		data, err := readFile(secretPath)
		if err != nil {
			return fmt.Errorf("loading secret %s from %q: %w", mapping.val, secretPath, err)
		}

		val := strings.TrimRight(string(data), "\r\n")
		clear(data)
		if strings.ContainsRune(val, '\x00') {
			return fmt.Errorf("secret %s: %w", mapping.val, errInvalidSecretValue)
		}
		store.set(mapping.val, val)
		store.delete(mapping.key)
	}
	store.delete(credentialsDirEnv)
	return nil
}

func mimallocPathForArch(goarch string) string {
	switch goarch {
	case "amd64":
		return mimallocAmd64Path
	case "arm64":
		return mimallocArm64Path
	default:
		return ""
	}
}

func configureNodeVersion(store *envStore) {
	data, err := readFile(nodeVersionPath)
	if err != nil {
		return
	}
	if ver := strings.TrimSpace(string(data)); ver != "" {
		store.set(nodeVersionEnv, ver)
	}
}

func configureMimalloc(store *envStore, goarch string) {
	for _, key := range unsafeRuntimeEnvVars {
		store.delete(key)
	}

	libPath := mimallocPathForArch(goarch)
	if libPath == "" {
		return
	}
	if _, err := statFile(libPath); err != nil {
		return
	}

	store.set(ldPreloadEnv, libPath)
	if store.get(mimallocDelayEnv) == "" {
		store.set(mimallocDelayEnv, "0")
	}
}

// PrepareEnvironment loads *_FILE and systemd credentials secrets into memory,
// strips pointer and unsafe loader variables, enforces libmimalloc preload,
// and tunes UV_THREADPOOL_SIZE based on the container CPU quota.
func PrepareEnvironment(baseEnv []string, goarch string) ([]string, error) {
	store := newEnvStore(baseEnv)
	if err := applySecrets(store); err != nil {
		return nil, err
	}

	configureMimalloc(store, goarch)
	configureNodeVersion(store)
	for _, kv := range pinnedRuntimeEnvVars {
		store.set(kv.key, kv.val)
	}

	if store.get(uvThreadpoolSizeEnv) == "" {
		cores := DetectCPUCores(store.get(cpuCoresEnv))
		if cores > defaultUVThreadpoolLimit {
			store.set(uvThreadpoolSizeEnv, strconv.Itoa(cores))
		}
	}

	return store.toSlice(), nil
}
