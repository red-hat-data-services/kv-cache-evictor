package tmpfiles

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/llm-d-incubation/kv-cache-evictor/filesystem/internal/config"
	"github.com/llm-d-incubation/kv-cache-evictor/filesystem/internal/deleter"
	"github.com/llm-d-incubation/kv-cache-evictor/filesystem/internal/pending"
)

const probeSweepInterval = time.Minute

type Stats struct {
	Deleted       int
	SkippedRecent int
	Errors        int
}

type TemporaryFileCleaner struct {
	cachePath      string
	folderQueue    chan<- string
	logger         *slog.Logger
	deleter        *deleter.Deleter
	enabled        bool
	ownsProbeFiles bool
	batchSize      int
	pending        []string
	lastProbeSweep time.Time
	deleted        int
	skippedRecent  int
	errors         int
}

func NewTemporaryFileCleaner(
	cfg *config.Config,
	cachePath string,
	folderQueue chan<- string,
	logger *slog.Logger,
	ownsProbeFiles bool,
	limiter *deleter.DeletionLimiter,
) *TemporaryFileCleaner {
	batchSize := 1
	if cfg != nil && cfg.DeletionBatchSize > batchSize {
		batchSize = cfg.DeletionBatchSize
	}
	cleaner := &TemporaryFileCleaner{
		cachePath:      cachePath,
		folderQueue:    folderQueue,
		logger:         logger,
		ownsProbeFiles: ownsProbeFiles,
		batchSize:      batchSize,
	}
	if cfg == nil || !cfg.EnableTmpCleanup {
		return cleaner
	}
	cleaner.enabled = true
	cleaner.deleter = deleter.NewWithLimiter(cfg, nil, pending.NewPaths(), limiter)
	return cleaner
}

func (c *TemporaryFileCleaner) OnDiscovered(ctx context.Context, path string) {
	if !c.enabled {
		return
	}
	c.pending = append(c.pending, path)
	if len(c.pending) >= c.batchSize {
		c.flush(ctx)
	}
}

func (c *TemporaryFileCleaner) Tick(ctx context.Context, forceProbe bool) Stats {
	if !c.enabled {
		return c.Stats()
	}
	c.flush(ctx)
	if !c.ownsProbeFiles {
		return c.Stats()
	}

	now := time.Now()
	if !forceProbe && now.Sub(c.lastProbeSweep) < probeSweepInterval {
		return c.Stats()
	}
	c.lastProbeSweep = now
	c.discoverProbeFiles(ctx)
	c.flush(ctx)
	return c.Stats()
}

func (c *TemporaryFileCleaner) Stats() Stats {
	return Stats{Deleted: c.deleted, SkippedRecent: c.skippedRecent, Errors: c.errors}
}

func (c *TemporaryFileCleaner) flush(ctx context.Context) {
	if len(c.pending) == 0 {
		return
	}
	paths := c.pending
	c.pending = nil
	stats := c.deleter.DeleteTemporaryFiles(ctx, paths, c.folderQueue, c.logger)
	c.deleted += stats.Deleted
	c.skippedRecent += stats.SkippedRecent
	c.errors += stats.Errors
}

func (c *TemporaryFileCleaner) discoverProbeFiles(ctx context.Context) {
	entries, err := os.ReadDir(c.cachePath)
	if err != nil {
		if !os.IsNotExist(err) {
			c.logger.Warn("Cannot scan cache root for probe files", slog.String("path", c.cachePath), slog.Any("error", err))
		}
		return
	}

	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		if entry.Type().IsRegular() && IsProbeFile(entry.Name()) {
			c.OnDiscovered(ctx, filepath.Join(c.cachePath, entry.Name()))
			continue
		}
		if !entry.IsDir() {
			continue
		}

		children, err := os.ReadDir(filepath.Join(c.cachePath, entry.Name()))
		if err != nil {
			if !os.IsNotExist(err) {
				c.logger.Warn(
					"Cannot scan model directory for probe files",
					slog.String("path", filepath.Join(c.cachePath, entry.Name())),
					slog.Any("error", err),
				)
			}
			continue
		}
		for _, child := range children {
			if ctx.Err() != nil {
				return
			}
			if child.Type().IsRegular() && IsProbeFile(child.Name()) {
				c.OnDiscovered(ctx, filepath.Join(c.cachePath, entry.Name(), child.Name()))
			}
		}
	}
}
