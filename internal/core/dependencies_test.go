package core

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

type packageDeps struct {
	Imports []string
	Deps    []string
}

func listPackageDeps(t *testing.T, pkg string) packageDeps {
	t.Helper()
	cmd := exec.Command("go", "list", "-json=Imports,Deps", pkg)
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list %s: %v\n%s", pkg, err, out)
	}
	var result packageDeps
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestCoreDependencies(t *testing.T) {
	core := listPackageDeps(t, "cove/internal/core")
	// The four services can have their own dependencies, such as internal/process.
	for _, dep := range core.Imports {
		switch dep {
		case "cove/internal/agent", "cove/internal/git", "cove/internal/config", "cove/internal/i18n":
			continue
		}
		if strings.HasPrefix(dep, "cove/") {
			t.Errorf("unexpected direct core import %s", dep)
		}
	}
	for _, dep := range core.Deps {
		switch dep {
		case "cove/internal/ui", "cove/internal/components", "cove/internal/remote", "cove/cmd/cove-serve":
			t.Errorf("core depends on higher layer %s", dep)
		}
	}
}

func TestComponentsDependencies(t *testing.T) {
	for _, dep := range listPackageDeps(t, "cove/internal/components").Deps {
		if strings.HasPrefix(dep, "cove/") {
			t.Errorf("components depends on application package %s", dep)
		}
	}
}
