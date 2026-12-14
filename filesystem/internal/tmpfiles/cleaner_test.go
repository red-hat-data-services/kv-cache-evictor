package tmpfiles

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/llm-d-incubation/kv-cache-evictor/filesystem/internal/config"
)

func TestCleanerDeletesOnlyStaleBlockTemporaryFiles(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	bucket := filepath.Join(cachePath, "model_r0", "abc", "de_g0")
	if err := os.MkdirAll(bucket, 0o750); err != nil {
		t.Fatal(err)
	}

	stale := filepath.Join(bucket, "abcdef0123456789.bin_1.tmp")
	fresh := filepath.Join(bucket, "abcdef0123456789.bin_2.tmp")
	finalBlock := filepath.Join(bucket, "abcdef0123456789.bin")
	unrelated := filepath.Join(bucket, "unrelated.tmp")
	for _, path := range []string{stale, fresh, finalBlock, unrelated} {
		if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	cfg := cleanupTestConfig(root, 4)
	cleaner := NewTemporaryFileCleaner(cfg, cachePath, nil, slog.New(slog.DiscardHandler), false, nil)
	cleaner.OnDiscovered(context.Background(), stale)
	cleaner.OnDiscovered(context.Background(), fresh)
	cleaner.Tick(context.Background(), false)

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale temporary file still exists: %v", err)
	}
	for _, path := range []string{fresh, finalBlock, unrelated} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file %q was removed: %v", path, err)
		}
	}
	stats := cleaner.Stats()
	if stats.Deleted != 1 || stats.SkippedRecent != 1 {
		t.Fatalf("temporary-file stats = %+v, want one deleted and one skipped", stats)
	}
}

func TestCleanerIsDisabledByDefault(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	if err := os.MkdirAll(cachePath, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cachePath, "abcdef.bin_1.tmp")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	cfg := cleanupTestConfig(root, 4)
	cfg.EnableTmpCleanup = false
	cleaner := NewTemporaryFileCleaner(cfg, cachePath, nil, slog.New(slog.DiscardHandler), false, nil)
	cleaner.OnDiscovered(context.Background(), path)
	cleaner.Tick(context.Background(), true)

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cleanup removed a file while disabled: %v", err)
	}
	if stats := cleaner.Stats(); stats.Deleted != 0 {
		t.Fatalf("cleanup deleted %d files while disabled", stats.Deleted)
	}
}

func TestCleanerDryRunCountsButKeepsFile(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	if err := os.MkdirAll(cachePath, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cachePath, "abcdef.bin_1.tmp")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	cfg := cleanupTestConfig(root, 4)
	cfg.DryRun = true
	cleaner := NewTemporaryFileCleaner(cfg, cachePath, nil, slog.New(slog.DiscardHandler), false, nil)
	cleaner.OnDiscovered(context.Background(), path)
	cleaner.Tick(context.Background(), false)

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("dry run removed the file: %v", err)
	}
	if stats := cleaner.Stats(); stats.Deleted != 1 {
		t.Fatalf("dry-run deleted count = %d, want 1", stats.Deleted)
	}
}

func TestCleanerPreservesFileTouchedDuringScan(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	if err := os.MkdirAll(cachePath, 0o750); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(cachePath, "abcdef.bin_1.tmp")
	second := filepath.Join(cachePath, "abcdef.bin_2.tmp")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}

	cfg := cleanupTestConfig(root, 3)
	cleaner := NewTemporaryFileCleaner(cfg, cachePath, nil, slog.New(slog.DiscardHandler), false, nil)
	cleaner.OnDiscovered(context.Background(), first)
	cleaner.OnDiscovered(context.Background(), second)
	if err := os.Chtimes(second, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	cleaner.Tick(context.Background(), false)

	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatalf("first stale file still exists: %v", err)
	}
	if _, err := os.Stat(second); err != nil {
		t.Fatalf("file touched during the scan was removed: %v", err)
	}
	if stats := cleaner.Stats(); stats.Deleted != 1 || stats.SkippedRecent != 1 {
		t.Fatalf("temporary-file stats = %+v, want one deleted and one skipped", stats)
	}
}

func TestCleanerRunsWithoutDiskPressureDeletion(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	if err := os.MkdirAll(cachePath, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cachePath, "abcdef.bin_1.tmp")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	cleaner := NewTemporaryFileCleaner(cleanupTestConfig(root, 4), cachePath, nil, slog.New(slog.DiscardHandler), false, nil)
	cleaner.OnDiscovered(context.Background(), path)
	cleaner.Tick(context.Background(), false)

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("cleanup did not run without disk-pressure deletion: %v", err)
	}
}

func TestCleanerDeletesGDSAndXattrTemporaryFiles(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	modelPath := filepath.Join(cachePath, "model")
	bucket := filepath.Join(modelPath+"_r0", "abc", "de_g0")
	if err := os.MkdirAll(modelPath, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bucket, 0o750); err != nil {
		t.Fatal(err)
	}

	blockTemp := filepath.Join(bucket, "abcdef0123456789.bin_3f2504e04f8941d39a0c0ab5ae1254af.tmp")
	xattrProbe := filepath.Join(modelPath, ".xattr_probe_3f2504e04f8941d39a0c0ab5ae1254af.tmp")
	gdsProbe := filepath.Join(modelPath, ".gds_probe_3f2504e04f8941d39a0c0ab5ae1254af.tmp")
	for _, path := range []string{blockTemp, xattrProbe, gdsProbe} {
		if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}

	cleaner := NewTemporaryFileCleaner(cleanupTestConfig(root, 4), cachePath, nil, slog.New(slog.DiscardHandler), true, nil)
	cleaner.OnDiscovered(context.Background(), blockTemp)
	cleaner.Tick(context.Background(), true)

	for _, path := range []string{blockTemp, xattrProbe, gdsProbe} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary file %q still exists: %v", path, err)
		}
	}
	if stats := cleaner.Stats(); stats.Deleted != 3 {
		t.Fatalf("deleted %d temporary files, want 3", stats.Deleted)
	}
}

func TestCleanerIgnoresSymlinkAndDisappearedFile(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	if err := os.MkdirAll(cachePath, 0o750); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(cachePath, "target")
	if err := os.WriteFile(target, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(cachePath, "abcdef.bin_1.tmp")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatal(err)
	}

	cleaner := NewTemporaryFileCleaner(cleanupTestConfig(root, 4), cachePath, nil, slog.New(slog.DiscardHandler), false, nil)
	cleaner.OnDiscovered(context.Background(), link)
	cleaner.OnDiscovered(context.Background(), filepath.Join(cachePath, "missing.bin_1.tmp"))
	cleaner.Tick(context.Background(), false)

	if _, err := os.Stat(link); err != nil {
		t.Fatalf("temporary-file symlink was removed: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("symlink target was removed: %v", err)
	}
	stats := cleaner.Stats()
	if stats.Deleted != 0 || stats.Errors != 0 {
		t.Fatalf("temporary-file stats = %+v, want no deletions or errors", stats)
	}
}

func TestProbeCleanupHasOneOwner(t *testing.T) {
	root := t.TempDir()
	cachePath := filepath.Join(root, "cache")
	modelPath := filepath.Join(cachePath, "model")
	if err := os.MkdirAll(modelPath, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(modelPath, ".o_direct_probe_7.tmp")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	cfg := cleanupTestConfig(root, 4)
	nonOwner := NewTemporaryFileCleaner(cfg, cachePath, nil, slog.New(slog.DiscardHandler), false, nil)
	nonOwner.Tick(context.Background(), true)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("non-owner removed the probe file: %v", err)
	}

	owner := NewTemporaryFileCleaner(cfg, cachePath, nil, slog.New(slog.DiscardHandler), true, nil)
	owner.Tick(context.Background(), true)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("owner did not remove the probe file: %v", err)
	}
	if stats := owner.Stats(); stats.Deleted != 1 {
		t.Fatalf("owner deleted %d probe files, want 1", stats.Deleted)
	}
}

func cleanupTestConfig(root string, batchSize int) *config.Config {
	return &config.Config{
		PVCMountPath:         root,
		CacheDirectory:       "cache",
		DeletionBatchSize:    batchSize,
		EnableTmpCleanup:     true,
		TmpFileMinAgeMinutes: 60,
	}
}
