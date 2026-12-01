package os

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckDiskSpaceEnoughSpace(t *testing.T) {
	dir := t.TempDir()
	if err := CheckDiskSpace(dir, 0); err != nil {
		t.Fatalf("CheckDiskSpace(%q, 0) returned error: %v", dir, err)
	}
}

func TestCheckDiskSpaceInsufficient(t *testing.T) {
	dir := t.TempDir()
	err := CheckDiskSpace(dir, ^uint64(0))
	if err == nil {
		t.Fatal("expected error for impossible disk space requirement")
	}
	msg := err.Error()
	if !strings.Contains(msg, dir) {
		t.Errorf("error %q does not contain path %q", msg, dir)
	}
	if !strings.Contains(msg, "GiB") {
		t.Errorf("error %q does not contain GiB", msg)
	}
	if !strings.Contains(msg, "requires at least") {
		t.Errorf("error %q does not contain required-space phrasing %q", msg, "requires at least")
	}
}

func TestCheckDiskSpaceMissingLeafFallsBackToAncestor(t *testing.T) {
	ancestor := t.TempDir()
	missing := filepath.Join(ancestor, "missing", "nested")

	err := CheckDiskSpace(missing, ^uint64(0))
	if err == nil {
		t.Fatal("expected error for impossible disk space requirement")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("error %q does not contain target path %q", err, missing)
	}
	if !strings.Contains(err.Error(), ancestor) {
		t.Errorf("error %q does not contain checked ancestor path %q", err, ancestor)
	}
}

func TestCheckDiskSpaceMissingPathInsufficient(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	err := CheckDiskSpace(missing, ^uint64(0))
	if err == nil {
		t.Fatal("expected error for impossible disk space requirement")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("error %q does not contain target path %q", err, missing)
	}
}

func TestCheckDiskSpacePathThroughRegularFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "regular-file")
	if err := os.WriteFile(file, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("failed to write regular file: %v", err)
	}

	invalid := filepath.Join(file, "nested")
	err := CheckDiskSpace(invalid, 0)
	if err == nil {
		t.Fatalf("expected error for path traversing a regular file %q", invalid)
	}
	if !strings.Contains(err.Error(), invalid) {
		t.Errorf("error %q does not contain target path %q", err, invalid)
	}
}
