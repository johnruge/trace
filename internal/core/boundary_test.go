package core

import (
	"os/exec"
	"strings"
	"testing"
)

// The core must stay usable by future source packs, such as research papers.
func TestCoreDoesNotDependOnStockPack(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "./...").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.Contains(string(out), "/internal/stockpack") {
		t.Fatal("internal/core imports internal/stockpack")
	}
}
