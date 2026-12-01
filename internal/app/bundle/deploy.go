package bundle

import (
	"bufio"
	"csghub-airgap/internal/chart"
	"csghub-airgap/internal/config"
	"csghub-airgap/internal/image"
	"csghub-airgap/internal/infra/kernel"
	osi "csghub-airgap/internal/infra/os"
	"csghub-airgap/internal/infra/pkg"
	"csghub-airgap/internal/k3s"
	"csghub-airgap/internal/log"
	"csghub-airgap/internal/spec"
	"csghub-airgap/internal/utils"
	"fmt"
	"os"
	"strings"
	"time"
)

func (s *Spec) Deploy() error {
	start := time.Now()

	// Dry-run is a pure preview: it prints the plan without executing it, so
	// it is allowed to run from any machine (even one that could not deploy).
	if !config.DryRun {
		if err := osi.CheckOS(); err != nil {
			return err
		}

		if err := osi.CheckArch(); err != nil {
			return err
		}
	}

	if err := checkDeployDiskSpace(s, osi.MinDeployFreeBytes); err != nil {
		return err
	}

	// Auto-disable nvdp (and the NVIDIA toolkit packages that feed it) when
	// the host has no NVIDIA GPU. This keeps the default `deploy` behaviour
	// safe on non-GPU clusters even though --skip nvdp now defaults to
	// false (i.e. "install"). Users who want to force-install anyway can
	// re-enable nvdp.Enabled in the bundle's metadata.yaml by hand.
	if !osi.HasNVIDIAGPU() {
		for i := range s.Charts {
			if s.Charts[i].ChartName == "nvidia-device-plugin" && s.Charts[i].Enabled {
				log.Warnf("No NVIDIA GPU detected on this host; auto-disabling nvdp chart")
				s.Charts[i].Enabled = false
			}
		}
	}

	switch {
	case s.SkipPkg:
		log.Infof("Skipping NVIDIA toolkit package install (--skip package)")
	case !nvdpEnabled(s.Charts):
		log.Infof("Skipping NVIDIA toolkit package install (nvdp chart disabled)")
	default:
		if err := pkg.InstallFrom(config.DefaultBaseDir); err != nil {
			return err
		}
	}

	// Kernel params (sysctl) tune the host for k3s. When k3s is not installed
	// by this tool (--skip k3s, user brought their own cluster), leave the host
	// sysctl settings alone.
	if !s.SkipK3s {
		if err := kernel.SetParams(nil); err != nil {
			return err
		}
	}

	if !s.SkipK3s {
		if err := k3s.Install(s.K3s); err != nil {
			return err
		}
	}

	// Pre-flight: multipathd interferes with Longhorn's block-device
	// handling. Stop and disable it (after a y/N prompt unless --quiet is
	// set) before any csghub chart that pulls in Longhorn gets installed.
	if err := checkMultipath(s.Quiet); err != nil {
		return err
	}

	for _, c := range s.Charts {
		if !c.Enabled {
			log.Debugf("Skipping disabled chart %s", c.ChartName)
			continue
		}

		// Main chart images: skip when --skip image.
		if !s.SkipImages {
			imageSpec := &spec.ImageSpec{
				Images:       nil,
				ChartName:    c.ChartName,
				ChartVersion: c.ChartVersion,
			}
			if err := image.Import(imageSpec); err != nil {
				return err
			}
		} else {
			log.Debugf("Skipping main image import for %s (--skip image)", c.ChartName)
		}

		// Runtime images: only the csghub chart has them, and only when the
		// user selected at least one at create time. Skip when --skip runtime.
		if !s.SkipRuntimeImages && c.RepoName == "csghub" && len(s.SelectedRuntimeImages) > 0 {
			imageSpec := &spec.ImageSpec{
				Images:       nil,
				ChartName:    fmt.Sprintf("%s-%s", c.ChartName, "runtime"),
				ChartVersion: c.ChartVersion,
			}
			if err := image.Import(imageSpec); err != nil {
				return err
			}
		} else {
			log.Debugf("Skipping runtime image import for %s (--skip runtime or no runtime images selected)", c.ChartName)
		}

		if s.SkipCharts {
			log.Debugf("Skipping chart install/upgrade for %s (--skip charts)", c.ChartName)
			continue
		}
		// Dry-run cannot query the cluster for existing releases, so it reports
		// the install/upgrade plan generically instead of calling chart.List.
		if config.DryRun || !chart.List(&c) {
			if err := chart.Install(&c); err != nil {
				return err
			}
		} else {
			if err := chart.Upgrade(&c); err != nil {
				return err
			}
		}
	}

	var domain string
	for i := range s.Charts {
		c := &s.Charts[i]
		if c.ChartName == "csghub" {
			domain, _ = utils.GetNestedString(c.Values, "global", "gateway", "external", "domain")
			break
		}
	}

	// Normalize domain:
	// - If more than 2 labels (e.g. a.b.example.com), keep last two → example.com
	// - If 2 or fewer (e.g. example.com), keep as is
	parts := strings.Split(domain, ".")
	if len(parts) > 2 {
		domain = strings.Join(parts[len(parts)-2:], ".")
	}

	// The k3s patch appends entries to /etc/hosts and patches the cluster's
	// CoreDNS (ConfigMap + Deployment + rollout restart) to route the csghub
	// subdomains to this host. When k3s was NOT installed by this tool
	// (--skip k3s, user brought their own cluster), that modifies system and
	// cluster state we did not set up, so ask for confirmation first. --quiet
	// skips the prompt and applies the patch by default; --dry-run only
	// previews it.
	if s.SkipK3s && !s.Quiet && !config.DryRun && !confirmPatch(domain) {
		log.Warnf("Skipping k3s patch (CoreDNS + /etc/hosts)")
	} else if err := k3s.PatchInstall(s.K3s, domain); err != nil {
		return err
	}

	log.Warn("Use 'kubectl get pods -n csghub' to check if service is ready")

	log.Infof("Deploy finished in %s", time.Since(start))

	return nil
}

// deployDataPaths returns the directories where k3s and Longhorn write their
// data, so the disk check runs against the filesystems that actually grow.
func deployDataPaths(s *Spec) []string {
	var paths []string
	if !s.SkipK3s {
		paths = append(paths, s.K3s.DataDir())
	}
	if !s.SkipCharts {
		for _, c := range s.Charts {
			// Match on the bundle-level chart name, the same identity
			// apply.go uses for --skip and --set.
			if c.Name != "longhorn" || !c.Enabled {
				continue
			}
			dataPath, _ := utils.GetNestedString(c.Values, "defaultSettings", "defaultDataPath")
			if dataPath == "" {
				dataPath = "/var/lib/longhorn"
			}
			paths = append(paths, dataPath)
			break
		}
	}
	return paths
}

// checkDeployDiskSpace verifies the filesystems that the deploy will write to
// have enough free space. Dry-run is a pure preview, so it skips the check.
func checkDeployDiskSpace(s *Spec, minFreeBytes uint64) error {
	if config.DryRun {
		return nil
	}
	for _, p := range deployDataPaths(s) {
		if err := osi.CheckDiskSpace(p, minFreeBytes); err != nil {
			return err
		}
	}
	return nil
}

// confirmPatch asks the operator whether to run the k3s patch script, which
// appends entries to /etc/hosts and patches the cluster's CoreDNS to resolve
// the csghub subdomains (csghub/minio/casdoor/...) to this host. Used when
// deploying against a cluster that this tool did not install (--skip k3s), so
// invasive system and cluster changes are not applied silently. Returns true
// to proceed, false to skip.
func confirmPatch(domain string) bool {
	log.Warnf("Deploying without k3s installed by this tool (--skip k3s)")
	log.Warnf("The k3s patch will modify system + cluster state:")
	log.Warnf("  - append %s host entries to /etc/hosts", domain)
	log.Warnf("  - create %s zones in the cluster CoreDNS (csghub/minio/casdoor/runner/...) and restart it", domain)
	fmt.Print("Apply the k3s patch (CoreDNS + /etc/hosts)? [y/N]: ")
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		log.Warnf("Could not read user input; skipping k3s patch")
		return false
	}
	answer := strings.TrimSpace(strings.ToLower(line))
	return answer == "y" || answer == "yes"
}

// nvdpEnabled returns true if the nvdp chart (nvidia-device-plugin) is set
// to install in this bundle. Used to gate NVIDIA toolkit package download
// and install: when the nvdp chart is disabled (via --skip nvdp or because
// no GPU was detected) the package operations are skipped too, since the
// toolkit libraries have no consumer.
func nvdpEnabled(charts []spec.ChartSpec) bool {
	for _, c := range charts {
		if c.ChartName == "nvidia-device-plugin" {
			return c.Enabled
		}
	}
	return false
}
