// Package tmpfiles recognizes and cleans temporary files left by the vLLM
// filesystem cache tier.
package tmpfiles

import (
	"os"
	"regexp"
	"time"
)

var (
	// uuidHex is a UUID rendered as 32 hexadecimal characters without dashes.
	uuidHex = `[0-9a-fA-F]{32}`

	// blockFilePattern matches vLLM block-write temporary files:
	// <hex-block-hash>.bin_<decimal-or-UUID>.tmp.
	// Example: abcdef0123456789.bin_1.tmp.
	blockFilePattern = regexp.MustCompile(`^[0-9a-fA-F]+\.bin_(?:[0-9]+|` + uuidHex + `)\.tmp$`)

	// probeFilePattern matches O_DIRECT and checksum-xattr probe files:
	// .o_direct_probe_<decimal-or-UUID>.tmp or .xattr_probe_<decimal-or-UUID>.tmp.
	probeFilePattern = regexp.MustCompile(`^\.(?:o_direct_probe|xattr_probe)_(?:[0-9]+|` + uuidHex + `)\.tmp$`)

	// gdsProbePattern matches GDS probe files: .gds_probe_<UUID>.tmp.
	// Example: .gds_probe_3f2504e04f8941d39a0c0ab5ae1254af.tmp.
	gdsProbePattern = regexp.MustCompile(`^\.gds_probe_` + uuidHex + `\.tmp$`)
)

func IsBlockFile(name string) bool {
	return blockFilePattern.MatchString(name)
}

func IsProbeFile(name string) bool {
	return probeFilePattern.MatchString(name) || gdsProbePattern.MatchString(name)
}

func IsStale(path string, minAge time.Duration, now time.Time) bool {
	if minAge <= 0 {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return now.Sub(info.ModTime()) >= minAge
}
