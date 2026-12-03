package monitor

import (
	"fmt"
	"sort"
	"strings"
)

// ContextList is the kubeconfig context list result used by the context picker.
type ContextList struct {
	Contexts []string
	Err      error
}

// ListContexts returns sorted, deduplicated kubeconfig context names.
// Optional runner mirrors Discover's injectable kubectl runner for tests.
func ListContexts(runner ...func(...string) ([]byte, error)) ContextList {
	run := discoveryKubectl
	if len(runner) > 0 && runner[0] != nil {
		run = runner[0]
	}
	out, err := run("config", "get-contexts", "-o", "name")
	if err != nil {
		return ContextList{Err: fmt.Errorf("read kubeconfig contexts: %w", err)}
	}
	seen := make(map[string]struct{})
	var contexts []string
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		contexts = append(contexts, name)
	}
	sort.Strings(contexts)
	return ContextList{Contexts: contexts}
}
