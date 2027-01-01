package light

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

// TestClientTransportIgnoresProxyEnvironment proves that the light client never
// consults the proxy environment. A configured HTTP_PROXY or HTTPS_PROXY must
// not be able to intercept requests addressed to a light on the local network.
func TestClientTransportIgnoresProxyEnvironment(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")

	client := New("192.0.2.50", DefaultPort, time.Second)

	if client.http == nil {
		t.Fatal("client HTTP client is nil")
	}
	transport, ok := effectiveTransport(client).(*http.Transport)
	if !ok {
		t.Fatalf("client transport has type %T, want *http.Transport", effectiveTransport(client))
	}
	if transport.Proxy != nil {
		t.Fatal("client transport has a Proxy function; a proxy in the environment could intercept light requests")
	}
}

// effectiveTransport returns the transport the client actually uses: the
// explicitly configured one, or the process-wide default when none is set.
func effectiveTransport(client *Client) http.RoundTripper {
	if client.http.Transport != nil {
		return client.http.Transport
	}
	return http.DefaultTransport
}

// TestClientTimeoutUnchanged proves that the explicit transport keeps the
// client timeout behavior of the constructor.
func TestClientTimeoutUnchanged(t *testing.T) {
	client := New("192.0.2.50", DefaultPort, 3*time.Second)
	if client.http.Timeout != 3*time.Second {
		t.Fatalf("client timeout = %v, want %v", client.http.Timeout, 3*time.Second)
	}
}

// TestNewUsesTheDefaultPortWhenNoPortIsGiven proves that a client built
// without an explicit port reaches the light on the documented port.
func TestNewUsesTheDefaultPortWhenNoPortIsGiven(t *testing.T) {
	client := New("192.0.2.50", 0, time.Second)
	want := "http://192.0.2.50:" + strconv.Itoa(DefaultPort) + "/elgato/lights"
	if client.endpoint != want {
		t.Fatalf("client endpoint = %q, want %q", client.endpoint, want)
	}
}

// TestNewTransportFallsBackToAPlainTransport proves that the transport keeps
// working when the process-wide default is not an *http.Transport.
func TestNewTransportFallsBackToAPlainTransport(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return nil, http.ErrUseLastResponse
	})

	transport := newTransport()
	if transport == nil {
		t.Fatal("newTransport() = nil")
	}
	if transport.Proxy != nil {
		t.Fatal(
			"the fallback transport has a Proxy function; a proxy in the environment could intercept light requests",
		)
	}
}

// roundTripperFunc adapts a function to the http.RoundTripper interface.
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

// TestClientTransportIsNotSharedDefault proves that the client does not mutate
// the process-wide default transport.
func TestClientTransportIsNotSharedDefault(t *testing.T) {
	client := New("192.0.2.50", DefaultPort, time.Second)
	transport, ok := client.http.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("client transport has type %T, want *http.Transport", client.http.Transport)
	}
	defaultTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t.Fatalf("http.DefaultTransport has type %T, want *http.Transport", http.DefaultTransport)
	}
	if transport == defaultTransport {
		t.Fatal("client uses http.DefaultTransport directly; mutating it would affect the whole process")
	}
}
