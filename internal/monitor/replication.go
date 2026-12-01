package monitor

// DistinctReplicas collapses the pg_stat_replication rows one client keeps
// open. During a replica join, pg_basebackup holds several WAL sender
// connections that all report the same application_name (startup, backup,
// and the WAL stream for the copy), which would otherwise show a single
// replica several times. The most informative row wins: the one reporting
// the most LSN stages, then the most advanced state. Rows without an
// application_name are kept as-is; they cannot be told apart.
func DistinctReplicas(rows []ReplicationStatus) []ReplicationStatus {
	out := make([]ReplicationStatus, 0, len(rows))
	positions := map[string]int{}
	for _, row := range rows {
		if row.ApplicationName == "" {
			out = append(out, row)
			continue
		}
		position, seen := positions[row.ApplicationName]
		if !seen {
			positions[row.ApplicationName] = len(out)
			out = append(out, row)
			continue
		}
		// A later row only replaces the first when it says more; ties keep
		// the row that appeared first in the sample.
		if moreInformativeReplicationRow(row, out[position]) {
			out[position] = row
		}
	}
	return out
}

func moreInformativeReplicationRow(candidate, current ReplicationStatus) bool {
	candidateLSNs, currentLSNs := replicationLSNCount(candidate), replicationLSNCount(current)
	if candidateLSNs != currentLSNs {
		return candidateLSNs > currentLSNs
	}
	return replicationStateRank(candidate.State) > replicationStateRank(current.State)
}

func replicationLSNCount(row ReplicationStatus) int {
	count := 0
	for _, lsn := range []string{row.SentLSN, row.WriteLSN, row.FlushLSN, row.ReplayLSN} {
		if lsn != "" {
			count++
		}
	}
	return count
}

func replicationStateRank(state string) int {
	switch state {
	case "streaming":
		return 4
	case "catchup":
		return 3
	case "backup":
		return 2
	case "startup":
		return 1
	default:
		return 0
	}
}
