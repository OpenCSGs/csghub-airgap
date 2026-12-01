package command

import (
	"csghub-airgap/internal/spec"
	goflag "flag"
	"testing"

	"github.com/urfave/cli/v2"
)

// newApplyContext builds a cli.Context that exposes the --data flag the same
// way the deploy command does, so ApplyOverrides reads it as a real string.
func newApplyContext(t *testing.T, data string) *cli.Context {
	t.Helper()

	set := goflag.NewFlagSet("apply", goflag.ContinueOnError)
	set.String("data", "", "root data directory")
	if data != "" {
		if err := set.Set("data", data); err != nil {
			t.Fatalf("failed to set --data flag: %v", err)
		}
	}

	return cli.NewContext(cli.NewApp(), set, nil)
}

func newBundleSpec() *spec.BundleSpec {
	return &spec.BundleSpec{
		K3s: &spec.K3sSpec{
			InstallArgs: map[string]string{},
		},
		Charts: []spec.ChartSpec{
			{
				Name:   "longhorn",
				Values: map[string]interface{}{},
			},
		},
	}
}

func TestApplyOverridesDataDir(t *testing.T) {
	b := newBundleSpec()

	if err := ApplyOverrides(b, newApplyContext(t, "/data")); err != nil {
		t.Fatalf("ApplyOverrides() returned error: %v", err)
	}

	if got := b.K3s.InstallArgs["--data-dir"]; got != "/data/k3s" {
		t.Errorf("--data-dir = %q, want %q", got, "/data/k3s")
	}
}

func TestApplyOverridesDataDirWithoutInstallArgs(t *testing.T) {
	b := newBundleSpec()
	b.K3s.InstallArgs = nil

	if err := ApplyOverrides(b, newApplyContext(t, "/data")); err != nil {
		t.Fatalf("ApplyOverrides() returned error: %v", err)
	}

	if got := b.K3s.InstallArgs["--data-dir"]; got != "/data/k3s" {
		t.Errorf("--data-dir = %q, want %q", got, "/data/k3s")
	}
}

func TestApplyOverridesLonghornDataPath(t *testing.T) {
	b := newBundleSpec()

	if err := ApplyOverrides(b, newApplyContext(t, "/data")); err != nil {
		t.Fatalf("ApplyOverrides() returned error: %v", err)
	}

	chart := b.Charts[0]
	defaultSettings, ok := chart.Values["defaultSettings"].(map[string]interface{})
	if !ok {
		t.Fatalf("longhorn values %v have no defaultSettings section", chart.Values)
	}
	if got := defaultSettings["defaultDataPath"]; got != "/data/longhorn" {
		t.Errorf("defaultSettings.defaultDataPath = %v, want %q", got, "/data/longhorn")
	}
}

func TestApplyOverridesWithoutData(t *testing.T) {
	b := newBundleSpec()

	if err := ApplyOverrides(b, newApplyContext(t, "")); err != nil {
		t.Fatalf("ApplyOverrides() returned error: %v", err)
	}

	if _, ok := b.K3s.InstallArgs["--data-dir"]; ok {
		t.Errorf("--data-dir = %q, want it unset", b.K3s.InstallArgs["--data-dir"])
	}
}
