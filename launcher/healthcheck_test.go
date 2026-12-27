package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHealthTransportAndRequestHelpers(t *testing.T) {
	transport, ok := defaultGetTransport().(*http.Transport)
	if !ok || transport == nil {
		t.Fatal("defaultGetTransport() did not return non-nil *http.Transport")
	}
	if transport.Proxy != nil {
		t.Fatal("defaultGetTransport() must disable HTTP proxy")
	}
	if !transport.DisableKeepAlives {
		t.Fatal("defaultGetTransport() must disable keep-alives")
	}
	if !transport.DisableCompression {
		t.Fatal("defaultGetTransport() must disable compression")
	}

	if err := disableRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("disableRedirect() = %v, want %v", err, http.ErrUseLastResponse)
	}

	if _, err := defaultCreateRequest(context.Background(), http.MethodGet, "http://127.0.0.1:2283/api/server/ping", http.NoBody); err != nil {
		t.Fatalf("defaultCreateRequest() unexpected error: %v", err)
	}
	if _, err := defaultCreateRequest(context.Background(), "BAD METHOD", "http://127.0.0.1:2283/api/server/ping", http.NoBody); err == nil {
		t.Fatal("defaultCreateRequest() expected error on invalid method")
	}
}

func TestIsAPIWorkerExcluded(t *testing.T) {
	tests := []struct {
		name    string
		include string
		exclude string
		want    bool
	}{
		{name: "defaults_run_api", want: false},
		{name: "include_with_api", include: "api, microservices", want: false},
		{name: "include_without_api", include: "microservices", want: true},
		{name: "include_only_commas_treated_empty", include: " , ", want: false},
		{name: "exclude_api", exclude: "api", want: true},
		{name: "exclude_overrides_include", include: "api,microservices", exclude: "microservices, api", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsAPIWorkerExcluded(tt.include, tt.exclude); got != tt.want {
				t.Fatalf("IsAPIWorkerExcluded(%q, %q) = %v, want %v", tt.include, tt.exclude, got, tt.want)
			}
		})
	}
}

func TestResolveHealthEndpoint(t *testing.T) {
	tests := []struct {
		wantErr error
		name    string
		host    string
		port    string
		want    string
	}{
		{name: "defaults", want: "http://127.0.0.1:2283/api/server/ping"},
		{name: "ipv4_wildcard", host: "0.0.0.0", port: "3000", want: "http://127.0.0.1:3000/api/server/ping"},
		{name: "localhost_maps_loopback", host: "localhost", port: "2283", want: "http://127.0.0.1:2283/api/server/ping"},
		{name: "ipv6_wildcard", host: "::", port: "2283", want: "http://[::1]:2283/api/server/ping"},
		{name: "ipv6_loopback", host: "::1", port: "8080", want: "http://[::1]:8080/api/server/ping"},
		{name: "rejects_non_loopback_host", host: "immich.example.com", port: "8080", wantErr: errInvalidHealthHost},
		{name: "rejects_zero_port", host: defaultHealthHost, port: "0", wantErr: errInvalidHealthPort},
		{name: "rejects_high_port", host: defaultHealthHost, port: "70000", wantErr: errInvalidHealthPort},
		{name: "rejects_non_numeric_port", host: defaultHealthHost, port: "abc", wantErr: errInvalidHealthPort},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveHealthEndpoint(tt.host, tt.port)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ResolveHealthEndpoint(%q, %q) error = %v, want %v", tt.host, tt.port, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveHealthEndpoint(%q, %q) unexpected error: %v", tt.host, tt.port, err)
			}
			if got != tt.want {
				t.Fatalf("ResolveHealthEndpoint(%q, %q) = %q, want %q", tt.host, tt.port, got, tt.want)
			}
		})
	}
}

func TestCheckHealth(t *testing.T) {
	origTransport := getTransport
	origCreateReq := createRequest
	t.Cleanup(func() {
		getTransport = origTransport
		createRequest = origCreateReq
	})

	getTransport = mockGetTransport

	tests := []struct {
		env       map[string]string
		transport http.RoundTripper
		createReq func(context.Context, string, string, io.Reader) (*http.Request, error)
		name      string
		wantErr   bool
	}{
		{
			name: "skips_when_api_excluded",
			env:  map[string]string{"IMMICH_WORKERS_EXCLUDE": "api"},
			transport: &mockRoundTripper{
				err: errMockNetwork,
			},
		},
		{
			name:    "invalid_endpoint_host",
			env:     map[string]string{"IMMICH_HOST": "immich.example.org"},
			wantErr: true,
		},
		{
			name: "healthy_pong_response",
			transport: &mockRoundTripper{
				statusCode: http.StatusOK,
				body:       io.NopCloser(strings.NewReader(expectedPongBody + "\n")),
			},
		},
		{
			name:      "request_builder_error",
			createReq: mockFailingCreateRequest,
			transport: &mockRoundTripper{
				statusCode: http.StatusOK,
			},
			wantErr: true,
		},
		{
			name: "network_error",
			transport: &mockRoundTripper{
				err: errMockNetwork,
			},
			wantErr: true,
		},
		{
			name: "non_200_status",
			transport: &mockRoundTripper{
				statusCode: http.StatusServiceUnavailable,
				body:       io.NopCloser(strings.NewReader(expectedPongBody)),
			},
			wantErr: true,
		},
		{
			name: "body_read_error",
			transport: &mockRoundTripper{
				statusCode: http.StatusOK,
				body:       &failingReadCloser{readErr: errMockBodyRead},
			},
			wantErr: true,
		},
		{
			name: "body_close_error",
			transport: &mockRoundTripper{
				statusCode: http.StatusOK,
				body:       &failingReadCloser{reader: strings.NewReader(expectedPongBody), closeErr: errMockClose},
			},
			wantErr: true,
		},
		{
			name: "unexpected_payload",
			transport: &mockRoundTripper{
				statusCode: http.StatusOK,
				body:       io.NopCloser(strings.NewReader(`{"res":"fail"}`)),
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			activeTransport = tt.transport
			if tt.createReq != nil {
				createRequest = tt.createReq
			} else {
				createRequest = defaultCreateRequest
			}

			envFn := func(key string) string {
				return tt.env[key]
			}
			err := CheckHealth(context.Background(), envFn)
			if tt.wantErr && err == nil {
				t.Fatal("CheckHealth() expected error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("CheckHealth() unexpected error: %v", err)
			}
		})
	}
}
