package bundle

import (
	"csghub-airgap/internal/config"
	"csghub-airgap/internal/spec"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDeployDataPaths(t *testing.T) {
	tests := []struct {
		name string
		spec *Spec
		want []string
	}{
		{
			name: "default paths",
			spec: &Spec{
				K3s: &spec.K3sSpec{},
				Charts: []spec.ChartSpec{
					{Name: "longhorn", ChartName: "longhorn", Enabled: true},
				},
			},
			want: []string{"/var/lib/rancher/k3s", "/var/lib/longhorn"},
		},
		{
			name: "data dir override",
			spec: &Spec{
				K3s: &spec.K3sSpec{InstallArgs: map[string]string{"--data-dir": "/data/k3s"}},
				Charts: []spec.ChartSpec{
					{
						Name:      "longhorn",
						ChartName: "longhorn",
						Enabled:   true,
						Values: map[string]interface{}{
							"defaultSettings": map[string]interface{}{
								"defaultDataPath": "/data/longhorn",
							},
						},
					},
				},
			},
			want: []string{"/data/k3s", "/data/longhorn"},
		},
		{
			name: "skip k3s",
			spec: &Spec{
				K3s:     &spec.K3sSpec{},
				SkipK3s: true,
				Charts: []spec.ChartSpec{
					{Name: "longhorn", ChartName: "longhorn", Enabled: true},
				},
			},
			want: []string{"/var/lib/longhorn"},
		},
		{
			name: "skip charts",
			spec: &Spec{
				K3s:        &spec.K3sSpec{},
				SkipCharts: true,
				Charts: []spec.ChartSpec{
					{Name: "longhorn", ChartName: "longhorn", Enabled: true},
				},
			},
			want: []string{"/var/lib/rancher/k3s"},
		},
		{
			name: "longhorn disabled",
			spec: &Spec{
				K3s: &spec.K3sSpec{},
				Charts: []spec.ChartSpec{
					{Name: "longhorn", ChartName: "longhorn", Enabled: false},
				},
			},
			want: []string{"/var/lib/rancher/k3s"},
		},
		{
			name: "longhorn missing default data path",
			spec: &Spec{
				K3s: &spec.K3sSpec{},
				Charts: []spec.ChartSpec{
					{
						Name:      "longhorn",
						ChartName: "longhorn",
						Enabled:   true,
						Values: map[string]interface{}{
							"defaultSettings": map[string]interface{}{
								"backupTarget": "s3://backup",
							},
						},
					},
				},
			},
			want: []string{"/var/lib/rancher/k3s", "/var/lib/longhorn"},
		},
		{
			name: "matched by name not chart name",
			spec: &Spec{
				K3s: &spec.K3sSpec{},
				Charts: []spec.ChartSpec{
					{Name: "longhorn", ChartName: "longhorn-upgrade", Enabled: true},
				},
			},
			want: []string{"/var/lib/rancher/k3s", "/var/lib/longhorn"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deployDataPaths(tt.spec)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("deployDataPaths() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckDeployDiskSpaceDryRunSkipsCheck(t *testing.T) {
	original := config.DryRun
	config.DryRun = true
	t.Cleanup(func() { config.DryRun = original })

	s := &Spec{
		K3s: &spec.K3sSpec{},
		Charts: []spec.ChartSpec{
			{Name: "longhorn", ChartName: "longhorn", Enabled: true},
		},
	}

	if err := checkDeployDiskSpace(s, math.MaxUint64); err != nil {
		t.Fatalf("checkDeployDiskSpace() in dry-run returned error: %v", err)
	}
}

func TestCheckDeployDiskSpaceSkipsEverything(t *testing.T) {
	s := &Spec{
		K3s:        &spec.K3sSpec{},
		SkipK3s:    true,
		SkipCharts: true,
		Charts: []spec.ChartSpec{
			{Name: "longhorn", ChartName: "longhorn", Enabled: true},
		},
	}

	if paths := deployDataPaths(s); len(paths) != 0 {
		t.Fatalf("deployDataPaths() = %v, want empty", paths)
	}

	if err := checkDeployDiskSpace(s, math.MaxUint64); err != nil {
		t.Fatalf("checkDeployDiskSpace() with everything skipped returned error: %v", err)
	}
}

func TestCheckDeployDiskSpaceInsufficientSpace(t *testing.T) {
	ancestor := t.TempDir()
	target := filepath.Join(ancestor, "k3s")

	s := &Spec{
		K3s: &spec.K3sSpec{InstallArgs: map[string]string{"--data-dir": target}},
	}

	err := checkDeployDiskSpace(s, math.MaxUint64)
	if err == nil {
		t.Fatal("expected error for impossible disk space requirement")
	}
	if !strings.Contains(err.Error(), target) {
		t.Errorf("error %q does not contain target path %q", err, target)
	}
	if !strings.Contains(err.Error(), "(on "+ancestor+")") {
		t.Errorf("error %q does not report the checked ancestor path %q", err, ancestor)
	}
}
