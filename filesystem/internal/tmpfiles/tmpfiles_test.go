package tmpfiles

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsBlockFile(t *testing.T) {
	tests := map[string]bool{
		"abcdef0123456789.bin_1.tmp":                                true,
		"ABCDEF0123456789.bin_9223372036854775807.tmp":              true,
		"abcdef0123456789.bin_3f2504e04f8941d39a0c0ab5ae1254af.tmp": true,
		"abcdef0123456789.bin":                                      false,
		"abcdef0123456789.bin.tmp":                                  false,
		"abcdef0123456789.bin_.tmp":                                 false,
		"abcdef0123456789.bin_-1.tmp":                               false,
		"abcdef0123456789.bin_1a.tmp":                               false,
		"abcdef0123456789.bin_3f2504e04f8941d39a0c0ab5ae1254.tmp":   false,
		"abcdef0123456789.bin_3g2504e04f8941d39a0c0ab5ae1254af.tmp": false,
		"notahash.bin_1.tmp":                                        false,
		".bin_1.tmp":                                                false,
		"foo.tmp":                                                   false,
		".o_direct_probe_1.tmp":                                     false,
		"config.json":                                               false,
	}

	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			if got := IsBlockFile(name); got != want {
				t.Fatalf("IsBlockFile(%q) = %v, want %v", name, got, want)
			}
		})
	}
}

func TestIsProbeFile(t *testing.T) {
	tests := map[string]bool{
		".o_direct_probe_1234567890.tmp":                       true,
		".o_direct_probe_3f2504e04f8941d39a0c0ab5ae1254af.tmp": true,
		".xattr_probe_1234567890.tmp":                          true,
		".xattr_probe_3f2504e04f8941d39a0c0ab5ae1254af.tmp":    true,
		".gds_probe_3f2504e04f8941d39a0c0ab5ae1254af.tmp":      true,
		"o_direct_probe_1.tmp":                                 false,
		".o_direct_probe.tmp":                                  false,
		".o_direct_probe_1.tmp.bak":                            false,
		".o_direct_probe_x.tmp":                                false,
		".gds_probe_1234567890.tmp":                            false,
		".gds_probe_3f2504e04f8941d39a0c0ab5ae1254.tmp":        false,
		"abcdef.bin_1.tmp":                                     false,
	}

	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			if got := IsProbeFile(name); got != want {
				t.Fatalf("IsProbeFile(%q) = %v, want %v", name, got, want)
			}
		})
	}
}

func TestIsStaleUsesModificationTime(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "abcdef.bin_1.tmp")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	oldAccess := now.Add(-time.Hour)
	recentModification := now.Add(-time.Minute)
	if err := os.Chtimes(path, oldAccess, recentModification); err != nil {
		t.Fatal(err)
	}
	if IsStale(path, 30*time.Minute, now) {
		t.Fatal("file with a recent mtime was treated as stale")
	}

	oldModification := now.Add(-30 * time.Minute)
	if err := os.Chtimes(path, now, oldModification); err != nil {
		t.Fatal(err)
	}
	if !IsStale(path, 30*time.Minute, now) {
		t.Fatal("file at the exact age boundary was not treated as stale")
	}
}

func TestIsStaleRejectsSymlinkAndMissingFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.WriteFile(target, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "abcdef.bin_1.tmp")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(target, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}

	if IsStale(link, time.Minute, now) {
		t.Fatal("symlink was treated as a stale regular file")
	}
	if IsStale(filepath.Join(root, "missing.bin_1.tmp"), time.Minute, now) {
		t.Fatal("missing file was treated as stale")
	}
}
