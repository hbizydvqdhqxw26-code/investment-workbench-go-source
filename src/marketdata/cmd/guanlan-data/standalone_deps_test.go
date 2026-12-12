package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestStandaloneDependencyGraph(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "go", "list", "-mod=readonly", "-deps", "./...")
			cmd.Dir = "../.."
			cmd.Env = append(os.Environ(), "GOWORK=off", "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list: %v\n%s", err, out)
			}
			for _, pkg := range strings.Fields(string(out)) {
				if strings.HasPrefix(pkg, "go-stock") || strings.HasPrefix(pkg, "github.com/wailsapp/") {
					t.Errorf("marketdata depends on desktop package %s", pkg)
				}
			}
		})
	}
}
