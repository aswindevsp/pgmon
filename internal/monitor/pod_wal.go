package monitor

import (
	"fmt"
	"sort"
	"strings"
)

const (
	PodWALWriting   = "writing WAL"
	PodWALStreaming = "streaming"
	PodWALArchive   = "archive recovery"
	PodWALJoining   = "joining"
	PodWALDiverged  = "timeline diverged"
	PodWALNoSender  = "no WAL sender"
	PodWALUnknown   = "unknown"
)

// PodWAL is what one instance is doing and how far its WAL cursor sits from
// the primary. Catch-up bytes are only set when the replica can still follow
// the primary timeline; a diverged replica reports slot retention instead.
type PodWAL struct {
	Name            string
	Primary         bool
	Activity        string
	State           string
	SyncState       string
	Timeline        int
	ClusterTimeline int
	LSN             string
	BehindBytes     *int64
	ReplayLag       string
	SlotName        string
	SlotActive      bool
	SlotRetained    *int64
	Diverged        bool
	Joining         bool
}

// PodWALStatuses reports every instance pod (plus in-flight join names) with
// role, activity, WAL position, and backlog. sqlLive gates primary SQL: stale
// senders and LSNs are never presented as current. Control-file replay and
// CNPG reported timelines remain usable without a live SQL sample.
func PodWALStatuses(s Snapshot, sqlLive bool) []PodWAL {
	clusterTLI := s.Sql.TimelineID
	if clusterTLI == 0 {
		clusterTLI = s.Cluster.Status.TimelineID
	}
	primary := s.Cluster.Status.CurrentPrimary
	if primary == "" {
		primary = s.Cluster.Status.TargetPrimary
	}
	senders := map[string]ReplicationStatus{}
	var currentLSN string
	slots := []ReplicationSlotStatus(nil)
	if sqlLive {
		currentLSN = s.Sql.CurrentWALLSN
		slots = s.Sql.ReplicationSlots
		for _, r := range s.Sql.Replication {
			if r.ApplicationName != "" {
				senders[r.ApplicationName] = r
			}
		}
	}
	joins := map[string]ReplicaJoin{}
	for _, join := range ReplicaJoins(s, sqlLive) {
		joins[join.Name] = join
	}
	names := instanceWALNames(s, primary, joins)
	out := make([]PodWAL, 0, len(names))
	for _, name := range names {
		w := PodWAL{
			Name:            name,
			Primary:         name != "" && name == primary,
			Activity:        PodWALUnknown,
			ClusterTimeline: clusterTLI,
			Timeline:        reportedTimeline(s, name),
		}
		if p, ok := s.ReplayProgress[name]; ok && p.Timeline > 0 {
			w.Timeline = p.Timeline
		}
		if slot := SlotForPod(slots, name); slot != nil {
			w.SlotName = slot.SlotName
			w.SlotActive = slot.Active
			w.SlotRetained = slot.RetainedBytes
		}
		switch {
		case w.Primary:
			w.Activity = PodWALWriting
			w.LSN = currentLSN
			if w.Timeline == 0 {
				w.Timeline = clusterTLI
			}
			zero := int64(0)
			w.BehindBytes = &zero
		case joins[name].Name != "":
			w.Activity = PodWALJoining
			w.Joining = true
		default:
			if r, ok := senders[name]; ok {
				fillStreamingWAL(&w, r, currentLSN)
			} else if p, ok := s.ReplayProgress[name]; ok {
				fillReplayWAL(&w, p, currentLSN, clusterTLI)
			} else if sqlLive {
				w.Activity = PodWALNoSender
			}
		}
		if !w.Primary && !w.Joining && w.Timeline > 0 && clusterTLI > 0 && w.Timeline != clusterTLI {
			w.Diverged = true
			w.Activity = PodWALDiverged
			w.BehindBytes = nil
		}
		out = append(out, w)
	}
	return out
}

func fillStreamingWAL(w *PodWAL, r ReplicationStatus, currentLSN string) {
	w.Activity = PodWALStreaming
	w.State = r.State
	w.SyncState = r.SyncState
	w.LSN = r.ReplayLSN
	if r.ReplayLag != nil {
		w.ReplayLag = *r.ReplayLag
	}
	if r.LagBytes != nil && *r.LagBytes >= 0 {
		n := *r.LagBytes
		w.BehindBytes = &n
		return
	}
	if n, ok := lsnBehind(currentLSN, r.ReplayLSN); ok {
		w.BehindBytes = &n
	}
}

func fillReplayWAL(w *PodWAL, p WALReplayProgress, currentLSN string, clusterTLI int) {
	w.Activity = PodWALArchive
	w.State = p.State
	if p.Timeline > 0 {
		w.Timeline = p.Timeline
	}
	cursor := replayCursor(p)
	if cursor > 0 {
		w.LSN = FormatLSN(cursor)
	}
	if p.Timeline > 0 && clusterTLI > 0 && p.Timeline != clusterTLI {
		w.Diverged = true
		w.Activity = PodWALDiverged
		return
	}
	if n, ok := lsnBehind(currentLSN, w.LSN); ok {
		w.BehindBytes = &n
	}
}

func replayCursor(p WALReplayProgress) uint64 {
	if p.Live > p.Position {
		return p.Live
	}
	return p.Position
}

func lsnBehind(current, replica string) (int64, bool) {
	a, okA := ParseLSNBytes(current)
	b, okB := ParseLSNBytes(replica)
	if !okA || !okB || b > a {
		return 0, false
	}
	return int64(a - b), true
}

// FormatLSN renders a byte offset as PostgreSQL LSN text.
func FormatLSN(pos uint64) string {
	return fmt.Sprintf("%X/%08X", pos>>32, pos&0xFFFFFFFF)
}

func reportedTimeline(s Snapshot, name string) int {
	if st, ok := s.Cluster.Status.InstancesReportedState[name]; ok {
		return st.TimeLineID
	}
	return 0
}

func instanceWALNames(s Snapshot, primary string, joins map[string]ReplicaJoin) []string {
	seen := map[string]bool{}
	var names []string
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	add(primary)
	var replicas []string
	for _, pod := range s.Pods {
		name := pod.Metadata.Name
		if name == "" || name == primary {
			continue
		}
		job := false
		for _, owner := range pod.Metadata.OwnerReferences {
			if owner.Kind == "Job" {
				job = true
				break
			}
		}
		if job {
			continue
		}
		replicas = append(replicas, name)
	}
	sort.Strings(replicas)
	for _, name := range replicas {
		add(name)
	}
	var joinNames []string
	for name := range joins {
		if !seen[name] {
			joinNames = append(joinNames, name)
		}
	}
	sort.Strings(joinNames)
	for _, name := range joinNames {
		add(name)
	}
	return names
}

// SlotForPod finds the physical replication slot CloudNativePG keeps for an
// instance. Slot names use underscores; a short name must not match a longer
// sibling (cluster-1 vs cluster-15).
func SlotForPod(slots []ReplicationSlotStatus, pod string) *ReplicationSlotStatus {
	if pod == "" {
		return nil
	}
	want := strings.ReplaceAll(pod, "-", "_")
	for i := range slots {
		name := slots[i].SlotName
		if !strings.HasSuffix(name, want) {
			continue
		}
		prefix := strings.TrimSuffix(name, want)
		if prefix == "" || strings.HasSuffix(prefix, "_") {
			return &slots[i]
		}
	}
	return nil
}
