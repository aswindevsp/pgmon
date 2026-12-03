package monitor

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestListContextsSortedAndDeduped(t *testing.T) {
	var calls [][]string
	result := ListContexts(func(args ...string) ([]byte, error) {
		calls = append(calls, args)
		return []byte("zeta\nalpha\n\n alpha \nbeta\nzeta\n"), nil
	})
	if result.Err != nil {
		t.Fatalf("unexpected error: %v", result.Err)
	}
	want := []string{"alpha", "beta", "zeta"}
	if !reflect.DeepEqual(result.Contexts, want) {
		t.Fatalf("contexts=%v want=%v", result.Contexts, want)
	}
	wantArgs := [][]string{{"config", "get-contexts", "-o", "name"}}
	if !reflect.DeepEqual(calls, wantArgs) {
		t.Fatalf("calls=%v want=%v", calls, wantArgs)
	}
}

func TestListContextsReportsReadError(t *testing.T) {
	result := ListContexts(func(...string) ([]byte, error) {
		return nil, errors.New("kubectl: access denied")
	})
	if result.Err == nil || !strings.Contains(result.Err.Error(), "read kubeconfig contexts") {
		t.Fatalf("error was not wrapped: %v", result.Err)
	}
	if len(result.Contexts) != 0 {
		t.Fatalf("unexpected contexts on error: %v", result.Contexts)
	}
}
