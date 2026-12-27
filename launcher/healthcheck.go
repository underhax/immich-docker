package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	defaultHealthHost    = "127.0.0.1"
	defaultHealthPort    = "2283"
	pingPath             = "/api/server/ping"
	expectedPongBody     = `{"res":"pong"}`
	maxResponseBodyBytes = 64
	apiWorkerName        = "api"
)

var (
	errUnhealthyResponse = errors.New("server ping reported unexpected body")
	errInvalidHealthHost = errors.New("healthcheck host must be a loopback address")
	errInvalidHealthPort = errors.New("healthcheck port must be between 1 and 65535")
)

func defaultGetTransport() http.RoundTripper {
	return &http.Transport{
		Proxy:              nil,
		DisableKeepAlives:  true,
		DisableCompression: true,
	}
}

func disableRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

func defaultCreateRequest(ctx context.Context, method, endpoint string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("creating HTTP request: %w", err)
	}
	return req, nil
}

var (
	getTransport  = defaultGetTransport
	createRequest = defaultCreateRequest
)

func parseWorkerList(raw string) (items []string, hasAny bool) {
	items = make([]string, 0, strings.Count(raw, ",")+1)
	for token := range strings.SplitSeq(raw, ",") {
		trimmed := strings.TrimSpace(token)
		if trimmed == "" {
			continue
		}
		items = append(items, trimmed)
	}
	return items, len(items) > 0
}

// IsAPIWorkerExcluded determines whether the HTTP API worker is disabled via
// include/exclude worker settings so microservice-only containers pass probes.
func IsAPIWorkerExcluded(include, exclude string) bool {
	excluded, _ := parseWorkerList(exclude)
	if slices.Contains(excluded, apiWorkerName) {
		return true
	}

	included, hasIncluded := parseWorkerList(include)
	return hasIncluded && !slices.Contains(included, apiWorkerName)
}

// ResolveHealthEndpoint builds a loopback-only HTTP URL for the Immich ping
// endpoint so probes cannot be redirected to arbitrary hosts via environment.
func ResolveHealthEndpoint(host, port string) (string, error) {
	trimmedHost := strings.TrimSpace(host)
	switch trimmedHost {
	case "", "0.0.0.0", "localhost":
		trimmedHost = defaultHealthHost
	case "::":
		trimmedHost = "::1"
	}

	ip := net.ParseIP(trimmedHost)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("host %q: %w", host, errInvalidHealthHost)
	}

	trimmedPort := strings.TrimSpace(port)
	if trimmedPort == "" {
		trimmedPort = defaultHealthPort
	}
	portNum, err := strconv.Atoi(trimmedPort)
	if err != nil || portNum < 1 || portNum > 65535 {
		return "", fmt.Errorf("port %q: %w", port, errInvalidHealthPort)
	}

	target := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(ip.String(), strconv.Itoa(portNum)),
		Path:   pingPath,
	}
	return target.String(), nil
}

// CheckHealth validates that the Immich HTTP API responds with the expected
// pong payload unless the API worker has been explicitly excluded.
func CheckHealth(ctx context.Context, getEnv func(string) string) (err error) {
	if IsAPIWorkerExcluded(getEnv("IMMICH_WORKERS_INCLUDE"), getEnv("IMMICH_WORKERS_EXCLUDE")) {
		return nil
	}

	endpoint, err := ResolveHealthEndpoint(getEnv("IMMICH_HOST"), getEnv("IMMICH_PORT"))
	if err != nil {
		return fmt.Errorf("resolving healthcheck endpoint: %w", err)
	}

	req, err := createRequest(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return fmt.Errorf("building healthcheck request: %w", err)
	}

	client := &http.Client{
		Timeout:       defaultHealthTimeout,
		Transport:     getTransport(),
		CheckRedirect: disableRedirect,
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("executing healthcheck request: %w", err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("closing healthcheck response body: %w", closeErr)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected healthcheck status code: %d", resp.StatusCode)
	}

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if readErr != nil {
		return fmt.Errorf("reading healthcheck response body: %w", readErr)
	}

	if strings.TrimSpace(string(body)) != expectedPongBody {
		return errUnhealthyResponse
	}

	return nil
}
