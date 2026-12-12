package truenas

import (
	"context"
	"errors"
	"testing"
	"time"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	return ctx
}

func TestClientLogsInAndQueriesPools(t *testing.T) {
	server := newFakeServer(t)
	client := NewClient(server.host(), testAPIKey, true)
	defer client.Close()

	pools, err := client.Pools(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(pools) != 2 || pools[0].Name != "tank" || pools[0].Status != "DEGRADED" || pools[0].Healthy {
		t.Fatalf("unexpected pools: %+v", pools)
	}

	tank := pools[0]
	if tank.Size != 1000 || tank.Allocated != 850 || tank.Free != 150 {
		t.Errorf("unexpected sizes: %+v", tank)
	}
	if tank.Scan == nil || tank.Scan.Errors != 2 || tank.Scan.EndTime.UnixMilli() != 1765003600000 {
		t.Errorf("unexpected scan: %+v", tank.Scan)
	}
	removed := tank.Topology.Data[0].Children[1]
	if removed.Status != "REMOVED" || removed.Disk != "" || removed.Stats.ChecksumErrors != 5 {
		t.Errorf("unexpected removed disk: %+v", removed)
	}
	if pools[1].Scan != nil {
		t.Errorf("boot-pool scan should be nil, got %+v", pools[1].Scan)
	}

	if _, err := client.Alerts(testContext(t)); err != nil {
		t.Fatal(err)
	}
	if got := server.loginCount(); got != 1 {
		t.Errorf("expected one login for a reused connection, got %d", got)
	}
}

func TestClientRejectsWrongAPIKey(t *testing.T) {
	server := newFakeServer(t)
	client := NewClient(server.host(), "wrong", true)
	defer client.Close()

	if _, err := client.Pools(testContext(t)); err == nil {
		t.Fatal("expected a login failure")
	}
}

func TestClientRejectsUnknownCertificate(t *testing.T) {
	server := newFakeServer(t)
	client := NewClient(server.host(), testAPIKey, false)
	defer client.Close()

	if _, err := client.Pools(testContext(t)); err == nil {
		t.Fatal("expected a certificate error with insecure_skip_verify off")
	}
}

func TestClientReturnsRPCErrorAndKeepsConnection(t *testing.T) {
	server := newFakeServer(t)
	server.setFailing("alert.list", true)
	client := NewClient(server.host(), testAPIKey, true)
	defer client.Close()

	_, err := client.Alerts(testContext(t))
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected an RPCError, got %v", err)
	}
	if _, err := client.Pools(testContext(t)); err != nil {
		t.Fatal(err)
	}
	if got := server.loginCount(); got != 1 {
		t.Errorf("an rpc error must not reconnect, got %d logins", got)
	}
}

func TestClientReconnectsAfterConnectionLoss(t *testing.T) {
	server := newFakeServer(t)
	client := NewClient(server.host(), testAPIKey, true)
	defer client.Close()

	if _, err := client.Pools(testContext(t)); err != nil {
		t.Fatal(err)
	}
	server.dropConnections()
	if _, err := client.Pools(testContext(t)); err == nil {
		t.Fatal("expected the call on the dead connection to fail")
	}
	if _, err := client.Pools(testContext(t)); err != nil {
		t.Fatalf("expected a reconnect, got %v", err)
	}
	if got := server.loginCount(); got != 2 {
		t.Errorf("expected a second login after reconnecting, got %d", got)
	}
}
