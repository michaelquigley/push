package depot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVendorUnreadableLatest(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.WriteFile(source, []byte("local build"), 0644); err != nil {
		t.Fatal(err)
	}
	// a directory forces a read error even for a privileged user.
	if err := os.MkdirAll(filepath.Join(root, "tool", "latest"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Vendor(root, source, "tool", VendorOptions{}); err == nil || !strings.Contains(err.Error(), "reading latest") {
		t.Fatalf("expected an error reading latest, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "tool", "builds")); !os.IsNotExist(err) {
		t.Errorf("expected no builds directory, got %v", err)
	}
}
