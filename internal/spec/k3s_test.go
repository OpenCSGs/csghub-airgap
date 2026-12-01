package spec

import "testing"

func TestK3sDataDirDefault(t *testing.T) {
	ks := &K3sSpec{}
	if got := ks.DataDir(); got != DefaultK3sDataDir {
		t.Errorf("DataDir() = %q, want %q", got, DefaultK3sDataDir)
	}
}

func TestK3sDataDirOverride(t *testing.T) {
	ks := &K3sSpec{InstallArgs: map[string]string{"--data-dir": "/data/k3s"}}
	if got := ks.DataDir(); got != "/data/k3s" {
		t.Errorf("DataDir() = %q, want %q", got, "/data/k3s")
	}
}
