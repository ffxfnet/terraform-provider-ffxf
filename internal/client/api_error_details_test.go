package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestAPIErrorStructuredDetails(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "insufficient credit",
			body: `{"error":{"code":"insufficient_credit","message":"Not enough credit","details":{"required":"0.44","balance":"0.12","missing":"0.32","currency":"CAD","hours_covered":24}}}`,
			want: `: insufficient_credit: Not enough credit: details: {"required":"0.44","balance":"0.12","missing":"0.32","currency":"CAD","hours_covered":24}`,
		},
		{
			name: "invoice information",
			body: `{"error":{"code":"payment_required","message":"Pay invoice","details": { "invoice": { "id": 123, "url": "https://example.test/invoice" }, "amount": "7.30" }}}`,
			want: `: payment_required: Pay invoice: details: {"invoice":{"id":123,"url":"https://example.test/invoice"},"amount":"7.30"}`,
		},
		{name: "null details", body: `{"error":{"code":"x","message":"nope","details":null}}`, want: ": x: nope"},
		{name: "details without message", body: `{"error":{"details":{"invoice_id":42}}}`, want: `: details: {"invoice_id":42}`},
		{name: "no details", body: `{"error":{"code":"x","message":"nope"}}`, want: ": x: nope"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusPaymentRequired)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			err := NewClient(server.URL, "token").networkRequest(context.Background(), http.MethodPost, "/orders", nil, nil, http.StatusCreated)
			want := "API HTTP error 402 during POST /orders" + test.want
			if err == nil || err.Error() != want {
				t.Fatalf("error = %v, want %q", err, want)
			}
		})
	}
}

func TestTransientRetriesRateLimitAndOIDCUnavailable(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch attempts.Add(1) {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"Too many requests."}}`))
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"oidc_provider_unavailable","message":"The OIDC provider could not be reached."}}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()

	c := NewClient(server.URL, "token")
	c.RetryDelay = time.Millisecond
	if err := c.networkRequest(context.Background(), http.MethodDelete, "/firewalls/27/members/471", nil, nil, http.StatusNoContent); err != nil {
		t.Fatalf("networkRequest() unexpected error: %v", err)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("attempts = %d, want 3", got)
	}
}

func TestNonOIDC503DoesNotRetry(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"service_unavailable","message":"Maintenance"}}`))
	}))
	defer server.Close()

	c := NewClient(server.URL, "token")
	c.RetryDelay = time.Millisecond
	err := c.networkRequest(context.Background(), http.MethodDelete, "/firewalls/27/members/471", nil, nil, http.StatusNoContent)
	if err == nil {
		t.Fatal("expected error on non-OIDC 503")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}
