package monitor

import (
	"errors"
	"strings"
	"testing"
)

func TestDiscoverExactClusterNotFoundIsEmptySuccess(t *testing.T) {
	for _, message := range []string{
		`Error from server (NotFound): clusters.postgresql.cnpg.io "missing" not found`,
		`clusters.postgresql.cnpg.io "missing" NotFound`,
	} {
		t.Run(message, func(t *testing.T) {
			cfg := Config{Context: "custom", Namespace: "production", Cluster: "missing"}
			result := Discover(cfg, func(args ...string) ([]byte, error) {
				return nil, errors.New(message)
			})
			if result.Err != nil {
				t.Fatalf("exact NotFound must be an empty success: %v", result.Err)
			}
			if len(result.Clusters) != 0 {
				t.Fatalf("expected no clusters, got %+v", result.Clusters)
			}
			if result.Config != cfg {
				t.Fatalf("config changed: %+v", result.Config)
			}
		})
	}
}

func TestDiscoverKeepsOtherExactClusterErrors(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		err  error
	}{
		{"forbidden exact", Config{Context: "custom", Namespace: "production", Cluster: "missing"}, errors.New("Forbidden")},
		{"not found without exact scope", Config{Context: "custom", Cluster: "missing"}, errors.New(`clusters.postgresql.cnpg.io "missing" not found`)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := Discover(tc.cfg, func(...string) ([]byte, error) { return nil, tc.err })
			if result.Err == nil || !strings.Contains(result.Err.Error(), tc.err.Error()) {
				t.Fatalf("error was swallowed: %v", result.Err)
			}
		})
	}
}
