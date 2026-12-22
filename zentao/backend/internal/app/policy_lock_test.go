package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPolicyBridgeConcurrentProcesses(t *testing.T) {
	const id = "persisted-rust-record"
	if source := os.Getenv("DBX_ZENTAO_TEST_AUDIT_WRITER"); source != "" {
		t.Setenv("DBX_PLUGIN_DATA_DIR", os.Getenv("DBX_ZENTAO_TEST_SHARED_DIR"))
		for i := 0; i < 11; i++ {
			if err := appendAudit(id, source, true); err != nil {
				t.Fatal(err)
			}
		}
		_, editErr := updatePolicy(id+"-conflict", map[string]any{"enabled": false, "revision": json.Number("0"), "allowedTools": []any{}}, false)
		if editErr == nil {
			if err := os.WriteFile(filepath.Join(os.Getenv("DBX_PLUGIN_DATA_DIR"), "winner-"+source), nil, 0600); err != nil {
				t.Fatal(err)
			}
		} else if !strings.Contains(editErr.Message, "权限已被更新") {
			t.Fatal(editErr)
		}
		return
	}
	t.Setenv("DBX_PLUGIN_DATA_DIR", t.TempDir())
	path, err := policyFile(id)
	if err != nil {
		t.Fatal(err)
	}
	// The previous Rust sidecar emitted this exact data shape and hexadecimal filename.
	if filepath.Base(path) != "7065727369737465642d727573742d7265636f7264" {
		t.Fatal(path)
	}
	if err := os.WriteFile(path, []byte(`{"policy":{"enabled":true,"allowedTools":["get_current_user"],"revision":8},"entries":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cmds := make([]*exec.Cmd, 3)
	for i := range cmds {
		c := exec.Command(os.Args[0], "-test.run=^TestPolicyBridgeConcurrentProcesses$")
		c.Env = append(os.Environ(), "DBX_ZENTAO_TEST_AUDIT_WRITER="+strconv.Itoa(i), "DBX_ZENTAO_TEST_SHARED_DIR="+os.Getenv("DBX_PLUGIN_DATA_DIR"))
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		cmds[i] = c
	}
	for _, c := range cmds {
		if err := c.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	winners, globErr := filepath.Glob(filepath.Join(os.Getenv("DBX_PLUGIN_DATA_DIR"), "winner-*"))
	if globErr != nil || len(winners) != 1 {
		t.Fatalf("optimistic save winners=%v err=%v", winners, globErr)
	}
	s, err := withPolicy(id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Entries) != 33 || !s.permits("get_current_user", false) || s.permits("create_bug", false) || s.Policy.Revision != 8 {
		t.Fatalf("policy=%+v, entries=%d", s.Policy, len(s.Entries))
	}
	if _, err := updatePolicy(id, map[string]any{"enabled": false, "revision": json.Number("7"), "allowedTools": []any{}}, false); err == nil {
		t.Fatal("accepted stale revision")
	}
	if _, err := updatePolicy(id, map[string]any{"enabled": false, "allowedTools": []any{}}, false); err == nil {
		t.Fatal("accepted missing revision")
	}
	if _, err := updatePolicy(id, map[string]any{"enabled": false, "revision": json.Number("8"), "allowedTools": []any{}}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := withPolicy(id, nil); err == nil {
		t.Fatal("accepted malformed policy")
	}
}

func TestMCPRoutesMatchToolSchemas(t *testing.T) {
	for _, tool := range toolDefinitions() {
		name := tool["name"].(string)
		if mcpRoutes[name] == "" || tool["annotations"].(map[string]any)["readOnlyHint"] != !isWriteTool(name) {
			t.Fatal(name)
		}
	}
	if len(mcpRoutes) != len(toolDefinitions()) {
		t.Fatal("tool routes out of sync")
	}
}
