package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFirewallRequestParity(t *testing.T) {
	var bodies []map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		bodies = append(bodies, body)
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = w.Write([]byte(`{"data":{"id":1,"private_network":true,"rules":[{"protocol":"tcp","action":"deny","enabled":false}]}}`))
	}))
	defer server.Close()
	c := NewClient(server.URL, "token")
	c.HTTPClient = server.Client()
	ctx := context.Background()
	off := false
	rules := []FirewallRule{{Protocol: "tcp", Action: "deny", Enabled: &off}, {Protocol: "icmp"}}
	created, err := c.CreateFirewall(ctx, "web", rules, &off)
	if err != nil || created.Data.PrivateNetwork == nil || !*created.Data.PrivateNetwork ||
		created.Data.Rules[0].Enabled == nil || *created.Data.Rules[0].Enabled || created.Data.Rules[0].Action != "deny" {
		t.Fatalf("create = %#v, %v", created, err)
	}
	if _, err := c.UpdateFirewall(ctx, 1, "web", []FirewallRule{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateFirewall(ctx, "web", nil); err != nil {
		t.Fatal(err)
	}
	if string(bodies[0]["private_network"]) != "false" || string(bodies[0]["rules"]) != `[{"action":"deny","enabled":false,"protocol":"tcp"},{"protocol":"icmp"}]` {
		t.Fatalf("create body = %s, %s", bodies[0]["private_network"], bodies[0]["rules"])
	}
	if string(bodies[1]["rules"]) != "[]" || bodies[1]["private_network"] != nil {
		t.Fatalf("update body = %v", bodies[1])
	}
	if bodies[2]["rules"] != nil || bodies[2]["private_network"] != nil {
		t.Fatalf("default create body = %v", bodies[2])
	}
}
