package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateAgentIDPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "agent_id")
	id1, err := LoadOrCreateAgentID(path)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}
	if len(id1) != 36 {
		t.Fatalf("agent id length = %d, want 36 (%q)", len(id1), id1)
	}
	id2, err := LoadOrCreateAgentID(path)
	if err != nil {
		t.Fatalf("second load: %v", err)
	}
	if id1 != id2 {
		t.Fatalf("agent id changed: %q -> %q", id1, id2)
	}
}

func TestLoadOrCreateAgentIDReplacesEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent_id")
	if err := os.WriteFile(path, []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := LoadOrCreateAgentID(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(id) != 36 {
		t.Fatalf("agent id = %q", id)
	}
}
