package ytmusicclient

import (
	"net/http"
	"testing"
)

func TestNewHTTPClientHasNoTimeout(t *testing.T) {
	t.Parallel()

	httpClient := newHTTPClient("http://127.0.0.1:8080")
	if httpClient.Timeout != 0 {
		t.Fatalf("expected HTTP client Timeout == 0, got %v", httpClient.Timeout)
	}
	if httpClient.Transport != nil {
		t.Fatalf("expected nil Transport for http:// address, got %T", httpClient.Transport)
	}

	httpsClient := newHTTPClient("https://example.com")
	if httpsClient.Timeout != 0 {
		t.Fatalf("expected HTTPS client Timeout == 0, got %v", httpsClient.Timeout)
	}
	transport, ok := httpsClient.Transport.(*http.Transport)
	if !ok || transport == nil {
		t.Fatalf("expected *http.Transport for https:// address, got %T", httpsClient.Transport)
	}
	if transport.TLSClientConfig == nil {
		t.Fatal("expected non-nil TLSClientConfig for https:// address")
	}
}
