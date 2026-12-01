package monitor

import (
	"reflect"
	"testing"
)

func TestDistinctReplicasCollapsesOneJoinClient(t *testing.T) {
	rows := []ReplicationStatus{
		{ApplicationName: "cnpg-cluster-14", State: "streaming", SyncState: "async",
			SentLSN: "1/100", WriteLSN: "1/100", FlushLSN: "1/100", ReplayLSN: "1/100"},
		{ApplicationName: "cnpg-cluster-17-join", State: "startup", SyncState: "async"},
		{ApplicationName: "cnpg-cluster-17-join", State: "backup", SyncState: "async"},
		{ApplicationName: "cnpg-cluster-17-join", State: "streaming", SyncState: "async",
			SentLSN: "1/100", WriteLSN: "1/100", FlushLSN: "1/100"},
	}
	got := DistinctReplicas(rows)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2: %+v", len(got), got)
	}
	if got[0].ApplicationName != "cnpg-cluster-14" {
		t.Fatalf("first row = %q, want cnpg-cluster-14", got[0].ApplicationName)
	}
	if got[1].ApplicationName != "cnpg-cluster-17-join" || got[1].State != "streaming" || got[1].ReplayLSN != "" {
		t.Fatalf("join row = %+v, want its streaming connection", got[1])
	}
}

func TestDistinctReplicasPrefersAdvancedStateOnEqualLSNs(t *testing.T) {
	rows := []ReplicationStatus{
		{ApplicationName: "orders-db-2", State: "startup", SentLSN: "0/10"},
		{ApplicationName: "orders-db-2", State: "streaming", SentLSN: "0/10"},
	}
	got := DistinctReplicas(rows)
	if len(got) != 1 || got[0].State != "streaming" {
		t.Fatalf("rows = %+v, want one streaming row", got)
	}
}

func TestDistinctReplicasKeepsFirstRowOnFullTie(t *testing.T) {
	rows := []ReplicationStatus{
		{ApplicationName: "orders-db-2", State: "streaming", SentLSN: "0/10"},
		{ApplicationName: "orders-db-2", State: "streaming", SentLSN: "0/20"},
	}
	got := DistinctReplicas(rows)
	if len(got) != 1 || got[0].SentLSN != "0/10" {
		t.Fatalf("rows = %+v, want the first row kept", got)
	}
}

func TestDistinctReplicasKeepsUnnamedAndDifferentlyNamedRows(t *testing.T) {
	rows := []ReplicationStatus{
		{State: "startup"},
		{State: "backup"},
		{ApplicationName: "orders-db-2", State: "streaming"},
		{ApplicationName: "orders-db-3", State: "streaming"},
		{State: "catchup"},
	}
	want := append([]ReplicationStatus(nil), rows...)
	got := DistinctReplicas(rows)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
}
