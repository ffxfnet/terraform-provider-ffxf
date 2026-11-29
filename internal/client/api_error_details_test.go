package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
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
