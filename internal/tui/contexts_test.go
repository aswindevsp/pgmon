package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"pgmon/internal/monitor"
)

func TestContextPickerFiltersAndSelectsContext(t *testing.T) {
	picker := contextPickerModel{
		cfg:      monitor.Config{Context: "old", Namespace: "production", Cluster: "database"},
		previous: discoveryModel{cfg: monitor.Config{Context: "old"}, width: 80, height: 24},
		contexts: []string{"alpha", "beta", "gamma", "prod-eu", "prod-us"},
		width:    80,
		height:   24,
	}
	var updated tea.Model = picker
	for _, r := range "PROD" {
		updated, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	picker = updated.(contextPickerModel)
	if picker.filter != "PROD" {
		t.Fatalf("filter=%q", picker.filter)
	}
	if matches := picker.filteredContexts(); !reflect.DeepEqual(matches, []string{"prod-eu", "prod-us"}) {
		t.Fatalf("matches=%v", matches)
	}
	if view := picker.View(); !strings.Contains(view, "prod-eu") || !strings.Contains(view, "prod-us") || !strings.Contains(view, "2 contexts found") {
		t.Fatalf("filtered view missing rows or count: %q", view)
	}
	updated, _ = picker.Update(tea.KeyMsg{Type: tea.KeyDown})
	picker = updated.(contextPickerModel)
	if picker.cursor != 1 {
		t.Fatalf("cursor=%d", picker.cursor)
	}
	updated, cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	discovery, ok := updated.(discoveryModel)
	if !ok || cmd == nil {
		t.Fatalf("selection did not start discovery: %#v", updated)
	}
	want := monitor.Config{Context: "prod-us"}
	if discovery.cfg != want || !discovery.loading || discovery.width != 80 || discovery.height != 24 {
		t.Fatalf("discovery target=%+v", discovery)
	}

	// Selecting the same context keeps the command-line scope filters.
	picker.cfg = monitor.Config{Context: "prod-us", Namespace: "cnpg", Cluster: "database"}
	picker.filter, picker.cursor = "prod-us", 0
	updated, cmd = picker.Update(tea.KeyMsg{Type: tea.KeyEnter})
	discovery, ok = updated.(discoveryModel)
	if !ok || cmd == nil {
		t.Fatalf("same-context selection did not start discovery: %#v", updated)
	}
	if discovery.cfg != picker.cfg {
		t.Fatalf("same-context selection lost scope: %+v", discovery.cfg)
	}
}

func TestContextPickerEscClearsFilterThenReturns(t *testing.T) {
	previous := discoveryModel{cfg: monitor.Config{Context: "old"}, width: 80, height: 24, contextPrompted: true}
	picker := contextPickerModel{
		cfg:      previous.cfg,
		previous: previous,
		contexts: []string{"alpha", "beta"},
		filter:   "be",
		width:    80,
		height:   24,
	}
	updated, cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEsc})
	picker, ok := updated.(contextPickerModel)
	if !ok || cmd != nil || picker.filter != "" {
		t.Fatalf("first esc did not clear search: %#v", updated)
	}
	updated, cmd = picker.Update(tea.KeyMsg{Type: tea.KeyEsc})
	got, ok := updated.(discoveryModel)
	if !ok || cmd != nil || !got.contextPrompted || got.cfg.Context != "old" {
		t.Fatalf("second esc did not return to discovery: %#v", updated)
	}
}

func TestDashboardCOpensPickerAndEscRestartsDashboard(t *testing.T) {
	m := fixture(t, 1)
	m.sqlBusy, m.kubeBusy, m.replayBusy, m.busy = true, true, true, true
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	picker, ok := updated.(contextPickerModel)
	if !ok || cmd == nil || !picker.loading {
		t.Fatalf("c did not open the loading context picker: %#v", updated)
	}
	if previous, ok := picker.previous.(model); !ok || previous.cfg != m.cfg {
		t.Fatalf("picker lost the dashboard: %#v", picker.previous)
	}
	updated, cmd = picker.Update(tea.KeyMsg{Type: tea.KeyEsc})
	back, ok := updated.(model)
	if !ok || cmd == nil {
		t.Fatalf("esc did not return to the dashboard: %#v", updated)
	}
	if back.sqlBusy || back.kubeBusy || back.replayBusy || back.busy {
		t.Fatalf("busy flags survived the picker: sql=%v kube=%v replay=%v busy=%v", back.sqlBusy, back.kubeBusy, back.replayBusy, back.busy)
	}
	if back.cfg != m.cfg || back.width != m.width || back.height != m.height {
		t.Fatalf("dashboard state changed: %+v", back.cfg)
	}
}

func TestDashboardCKeyStaysInFilterAndConfirmPrompt(t *testing.T) {
	m := fixture(t, 1)
	m.filtering = true
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	m = updated.(model)
	if m.filter != "c" {
		t.Fatalf("typing c in the filter did not append: %q", m.filter)
	}
	m.filtering = false
	m.switchoverConfirm = &switchoverConfirm{primary: "postgres-1", target: "postgres-2"}
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if _, ok := updated.(model); !ok || cmd != nil {
		t.Fatal("c must be inactive while a confirmation is open")
	}
}

func TestContextPickerViewFitsTerminalAndKeepsSelection(t *testing.T) {
	picker := contextPickerModel{
		cfg:    monitor.Config{Context: "context-000"},
		notice: strings.Repeat("No CloudNativePG clusters found in this context. ", 12),
	}
	for i := 0; i < 100; i++ {
		picker.contexts = append(picker.contexts, fmt.Sprintf("context-%03d", i))
	}
	for _, width := range []int{32, 60, 100} {
		for _, height := range []int{10, 24, 40} {
			picker.width, picker.height = width, height
			updated, _ := picker.Update(tea.KeyMsg{Type: tea.KeyEnd})
			p := updated.(contextPickerModel)
			view := p.View()
			lines := strings.Split(view, "\n")
			if len(lines) != height {
				t.Fatalf("%dx%d: %d lines", width, height, len(lines))
			}
			for _, line := range lines {
				if lipgloss.Width(line) > width {
					t.Fatalf("%dx%d: line exceeds width: %q", width, height, line)
				}
			}
			selected := p.contexts[p.cursor]
			if !strings.Contains(view, selected) {
				t.Fatalf("%dx%d: selected context %q scrolled out of view", width, height, selected)
			}
			if width == 100 && height == 24 && !strings.Contains(view, "Showing") {
				t.Fatalf("%dx%d: scrolling position missing: %q", width, height, view)
			}
		}
	}
}

func TestDiscoveryContextKeyOpensPickerWhileLoading(t *testing.T) {
	cfg := monitor.Config{Context: "staging"}
	screen := discoveryModel{cfg: cfg, width: 80, height: 24, loading: true}
	updated, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("C")})
	picker, ok := updated.(contextPickerModel)
	if !ok || cmd == nil || !picker.loading {
		t.Fatalf("C did not open the picker during discovery: %#v", updated)
	}
	// A discovery result that arrives while the picker is open is kept for the
	// screen returned by esc instead of being dropped.
	updated, _ = picker.Update(monitor.DiscoveryResult{Config: cfg})
	picker = updated.(contextPickerModel)
	updated, cmd = picker.Update(tea.KeyMsg{Type: tea.KeyEsc})
	back, ok := updated.(discoveryModel)
	if !ok || cmd != nil || back.loading || len(back.clusters) != 0 {
		t.Fatalf("esc did not return the settled discovery screen: %#v", updated)
	}
	if !strings.Contains(back.View(), "Press c to choose another Kubernetes cluster") {
		t.Fatalf("settled discovery screen does not offer c: %q", back.View())
	}
}

func TestDiscoveryIgnoresResultForAnotherContext(t *testing.T) {
	var stale monitor.ClusterResource
	stale.Metadata.Namespace, stale.Metadata.Name = "ns", "db"
	for _, result := range []monitor.DiscoveryResult{
		{Config: monitor.Config{Context: "old"}, Clusters: []monitor.ClusterResource{stale}},
		{Clusters: []monitor.ClusterResource{stale}},
	} {
		screen := discoveryModel{cfg: monitor.Config{Context: "new"}, width: 80, height: 24, loading: true}
		updated, cmd := screen.Update(result)
		got, ok := updated.(discoveryModel)
		if !ok || cmd != nil || !got.loading || got.cfg.Context != "new" || len(got.clusters) != 0 {
			t.Fatalf("stale context result was applied: %#v", updated)
		}
	}
}

func TestContextPickerMarksCurrentAndSearchesWithSpaces(t *testing.T) {
	picker := contextPickerModel{
		cfg:      monitor.Config{Context: "team staging"},
		contexts: []string{"prod", "team staging"},
		width:    100,
		height:   24,
	}
	if view := picker.View(); !strings.Contains(view, "team staging") || !strings.Contains(view, "(current)") {
		t.Fatalf("current context not marked: %q", view)
	}
	updated, _ := picker.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("team")})
	picker = updated.(contextPickerModel)
	updated, _ = picker.Update(tea.KeyMsg{Type: tea.KeySpace})
	picker = updated.(contextPickerModel)
	if picker.filter != "team " || !reflect.DeepEqual(picker.filteredContexts(), []string{"team staging"}) {
		t.Fatalf("space search filter=%q matches=%v", picker.filter, picker.filteredContexts())
	}
}

func TestEmptyDiscoveryAutoOpensPickerOnce(t *testing.T) {
	cfg := monitor.Config{Context: "staging", Namespace: "cnpg"}
	screen := discoveryModel{cfg: cfg, width: 100, height: 24, loading: true}
	updated, cmd := screen.Update(monitor.DiscoveryResult{Config: cfg})
	picker, ok := updated.(contextPickerModel)
	if !ok || cmd == nil {
		t.Fatalf("empty discovery did not open the picker: %#v", updated)
	}
	if !strings.Contains(picker.notice, "No CloudNativePG clusters") || !strings.Contains(picker.notice, "staging") || !strings.Contains(picker.notice, "cnpg") {
		t.Fatalf("notice=%q", picker.notice)
	}
	updated, cmd = picker.Update(tea.KeyMsg{Type: tea.KeyEsc})
	back, ok := updated.(discoveryModel)
	if !ok || cmd != nil || !back.contextPrompted {
		t.Fatalf("esc did not return to discovery: %#v", updated)
	}
	view := back.View()
	for _, want := range []string{"No CNPG clusters", "c change Kubernetes cluster", "r retry", "pgmon"} {
		if !strings.Contains(view, want) {
			t.Fatalf("discovery screen missing %q: %q", want, view)
		}
	}
	updated, cmd = back.Update(monitor.DiscoveryResult{Config: cfg})
	if _, ok := updated.(discoveryModel); !ok || cmd != nil {
		t.Fatal("an empty discovery re-opened the picker after esc")
	}
	updated, cmd = back.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if _, ok := updated.(discoveryModel); !ok || cmd == nil {
		t.Fatal("r did not restart discovery")
	}
}

func TestEmptyDiscoveryNoticeIncludesRequestedScope(t *testing.T) {
	for _, tc := range []struct {
		cfg  monitor.Config
		want []string
	}{
		{monitor.Config{Context: "ctx"}, []string{"No CloudNativePG clusters", `"ctx"`}},
		{monitor.Config{Context: "ctx", Namespace: "ns"}, []string{"No CloudNativePG clusters", `"ctx"`, `"ns"`}},
		{monitor.Config{Context: "ctx", Cluster: "db"}, []string{`Cluster "db" was not found`, `"ctx"`}},
		{monitor.Config{Context: "ctx", Namespace: "ns", Cluster: "db"}, []string{`Cluster "db" was not found`, `"ctx"`, `"ns"`}},
	} {
		notice := emptyDiscoveryNotice(tc.cfg)
		for _, want := range tc.want {
			if !strings.Contains(notice, want) {
				t.Fatalf("notice %q missing %q", notice, want)
			}
		}
	}
}
