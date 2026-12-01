package os

import (
	"csghub-airgap/internal/log"
	"errors"
	"fmt"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// MinDeployFreeBytes is the minimum free space required on the deploy data
// filesystem; below 100 GiB k3s/containerd and Longhorn cannot be provisioned
// reliably.
const MinDeployFreeBytes uint64 = 100 << 30

// CheckDiskSpace verifies that the filesystem backing path has at least
// minFreeBytes available. The data directory may not exist before deploy, so a
// missing path falls back to its nearest existing ancestor: that is the
// filesystem the target will be created on.
func CheckDiskSpace(path string, minFreeBytes uint64) error {
	checkPath := path
	for {
		var st unix.Statfs_t
		err := unix.Statfs(checkPath, &st)
		if err == nil {
			if checkPath != path {
				// The target does not exist yet, so the free space that
				// matters is the one of the filesystem that will host it.
				log.Warnf("Path %s does not exist yet; checking disk space on existing ancestor %s", path, checkPath)
			}
			freeBytes := uint64(st.Bavail) * uint64(st.Bsize)
			if freeBytes < minFreeBytes {
				return fmt.Errorf(
					"not enough disk space for %s (on %s): %.1f GiB available, requires at least %.1f GiB",
					path,
					checkPath,
					float64(freeBytes)/(1<<30),
					float64(minFreeBytes)/(1<<30),
				)
			}
			return nil
		}

		if !errors.Is(err, unix.ENOENT) {
			return fmt.Errorf("failed to check disk space for %s (on %s): %w", path, checkPath, err)
		}

		parent := filepath.Dir(checkPath)
		if parent == checkPath {
			// Termination guard of the ancestor walk: the root directory is
			// always existing, so this only trips if statfs keeps failing.
			return fmt.Errorf("failed to check disk space for %s (on %s): no existing ancestor", path, checkPath)
		}
		checkPath = parent
	}
}
