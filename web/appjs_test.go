package web

import (
	"os"
	"os/exec"
	"testing"
)

// There is no JS toolchain here, so app.js is checked with plain node.
func TestAppJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	// Read here too, so a change to either file is not hidden by the test cache.
	for _, name := range []string{"testdata/appjs_test.js", "static/js/app.js"} {
		if _, err := os.ReadFile(name); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command(node, "testdata/appjs_test.js").CombinedOutput(); err != nil {
		t.Fatalf("app.js: %v\n%s", err, out)
	}
}
