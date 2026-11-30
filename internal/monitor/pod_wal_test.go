package monitor

import "testing"

func TestSlotForPodDoesNotConfuseShortNames(t *testing.T) {
	slots := []ReplicationSlotStatus{
		{SlotName: "_cnpg_cnpg_cluster_1", Active: true},
		{SlotName: "_cnpg_cnpg_cluster_15", Active: false},
		{SlotName: "_cnpg_cnpg_cluster_10", Active: true},
	}
	got := SlotForPod(slots, "cnpg-cluster-15")
	if got == nil || got.SlotName != "_cnpg_cnpg_cluster_15" {
		t.Fatalf("15 matched %+v", got)
	}
	got = SlotForPod(slots, "cnpg-cluster-1")
	if got == nil || got.SlotName != "_cnpg_cnpg_cluster_1" {
		t.Fatalf("1 matched %+v", got)
	}
	if SlotForPod(slots, "missing") != nil {
		t.Fatal("missing pod should not match a slot")
	}
}

func TestPodWALStatusesReportsEachInstance(t *testing.T) {
	lag := int64(512)
	retained := int64(19 << 30)
	replayLag := "00:00:00.203"
	s := Snapshot{
		Sql: SQLSnapshot{
			CurrentWALLSN: "1D24/3A34A130",
			TimelineID:    35,
			Replication: []ReplicationStatus{{
				ApplicationName: "cnpg-cluster-14", State: "streaming", SyncState: "async",
				ReplayLSN: "1D24/3A34A130", LagBytes: &lag, ReplayLag: &replayLag,
			}},
			ReplicationSlots: []ReplicationSlotStatus{
				{SlotName: "_cnpg_cnpg_cluster_14", Active: true},
				{SlotName: "_cnpg_cnpg_cluster_15", Active: false, RetainedBytes: &retained},
			},
		},
		ReplayProgress: map[string]WALReplayProgress{
			"cnpg-cluster-15": {
				Pod: "cnpg-cluster-15", State: "in archive recovery", Timeline: 33,
				Position: 0x1D1F800000F8, Live: 0x1D1F81000000,
			},
		},
	}
	s.Cluster.Status.CurrentPrimary = "cnpg-cluster-10"
	s.Cluster.Status.TimelineID = 35
	s.Cluster.Status.InstancesReportedState = map[string]InstanceReportedState{
		"cnpg-cluster-10": {IsPrimary: true, TimeLineID: 35},
		"cnpg-cluster-14": {TimeLineID: 35},
		"cnpg-cluster-15": {TimeLineID: 33},
	}
	s.Pods = []PodResource{
		podNamed("cnpg-cluster-10"),
		podNamed("cnpg-cluster-14"),
		podNamed("cnpg-cluster-15"),
	}

	got := PodWALStatuses(s, true)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3: %+v", len(got), got)
	}
	byName := map[string]PodWAL{}
	for _, w := range got {
		byName[w.Name] = w
	}
	primary := byName["cnpg-cluster-10"]
	if !primary.Primary || primary.Activity != PodWALWriting || primary.LSN != "1D24/3A34A130" || primary.Timeline != 35 {
		t.Fatalf("primary = %+v", primary)
	}
	if primary.BehindBytes == nil || *primary.BehindBytes != 0 {
		t.Fatalf("primary behind = %+v", primary.BehindBytes)
	}
	replica := byName["cnpg-cluster-14"]
	if replica.Activity != PodWALStreaming || replica.SyncState != "async" || replica.BehindBytes == nil || *replica.BehindBytes != 512 {
		t.Fatalf("streaming replica = %+v", replica)
	}
	stuck := byName["cnpg-cluster-15"]
	if !stuck.Diverged || stuck.Activity != PodWALDiverged || stuck.Timeline != 33 || stuck.ClusterTimeline != 35 {
		t.Fatalf("diverged replica = %+v", stuck)
	}
	if stuck.BehindBytes != nil {
		t.Fatalf("diverged replica must not report a catch-up distance: %+v", stuck.BehindBytes)
	}
	if stuck.LSN != "1D1F/81000000" || stuck.SlotRetained == nil || *stuck.SlotRetained != retained {
		t.Fatalf("diverged replica LSN/slot = %+v", stuck)
	}
}

func TestPodWALStatusesIgnoresStaleSenders(t *testing.T) {
	lag := int64(99)
	s := Snapshot{
		Sql: SQLSnapshot{
			CurrentWALLSN: "0/100000",
			Replication:   []ReplicationStatus{{ApplicationName: "postgres-2", State: "streaming", LagBytes: &lag}},
		},
	}
	s.Cluster.Status.CurrentPrimary = "postgres-1"
	s.Pods = []PodResource{podNamed("postgres-1"), podNamed("postgres-2")}
	got := PodWALStatuses(s, false)
	if len(got) != 2 || got[1].Activity != PodWALUnknown || got[1].BehindBytes != nil {
		t.Fatalf("stale SQL used as live: %+v", got)
	}
}

func TestPodWALStatusesArchiveCatchupSameTimeline(t *testing.T) {
	s := Snapshot{
		Sql: SQLSnapshot{CurrentWALLSN: "0/00200000", TimelineID: 4},
		ReplayProgress: map[string]WALReplayProgress{
			"postgres-2": {Pod: "postgres-2", Timeline: 4, Position: 512 << 10, Live: 512 << 10},
		},
	}
	s.Cluster.Status.CurrentPrimary = "postgres-1"
	s.Pods = []PodResource{podNamed("postgres-1"), podNamed("postgres-2")}
	got := PodWALStatuses(s, true)
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
	w := got[1]
	if w.Activity != PodWALArchive || w.Diverged {
		t.Fatalf("archive replica = %+v", w)
	}
	want, ok := ParseLSNBytes("0/00200000")
	if !ok {
		t.Fatal("fixture LSN")
	}
	if w.BehindBytes == nil || *w.BehindBytes != int64(want-512<<10) {
		t.Fatalf("behind = %+v, want %d", w.BehindBytes, int64(want-512<<10))
	}
}

func podNamed(name string) PodResource {
	var p PodResource
	p.Metadata.Name = name
	p.Status.Phase = "Running"
	return p
}
