package k3s

import (
	"crypto/sha256"
	"csghub-airgap/internal/config"
	"csghub-airgap/internal/infra/file"
	"csghub-airgap/internal/log"
	"csghub-airgap/internal/spec"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type Asset struct {
	Src        string `yaml:"src"`
	Dest       string `yaml:"dest"`
	Executable bool   `yaml:"executable"`
	Checksum   string `yaml:"checksum"`
}

func Download(ks *spec.K3sSpec) error {
	// The official release publishes sha256sum-<arch>.txt and helm publishes
	// <tarball>.sha256sum. Fetching them lets corrupt or incomplete downloads be
	// caught and re-fetched instead of being shipped in the bundle. Missing
	// checksums only warn, so an unreachable endpoint does not block create.
	// Dry-run skips the fetches entirely (they are live network calls).
	var binarySHA, imageSHA, helmSHA string
	if !config.DryRun {
		binarySHA, imageSHA, helmSHA = resolveChecksums(ks)
	}

	assets := []Asset{
		{
			Src:        ks.BinaryURL(),
			Dest:       ks.BinaryPath(),
			Executable: true,
			Checksum:   binarySHA,
		},
		{
			Src:      ks.ImageURL(),
			Dest:     ks.ImagePath(),
			Checksum: imageSHA,
		},
		{
			Src:        config.MaybeWrapProxy(ks.ScriptURL),
			Dest:       ks.ScriptPath(),
			Executable: true,
		},
		{
			Src:        "https://charts.opencsg.com/repository/scripts/coredns-custom-patch.sh",
			Dest:       filepath.Join(filepath.Dir(ks.ScriptPath()), "k3s-patch.sh"),
			Executable: true,
		},
		{
			Src:        ks.HelmBinaryURL(),
			Dest:       ks.HelmBinaryPath(),
			Executable: true,
			Checksum:   helmSHA,
		},
	}

	log.DebugFunc(func() string {
		data, _ := json.Marshal(assets)
		return fmt.Sprintf("Downloading assets: %s", data)
	})

	for _, asset := range assets {
		URL, err := url.Parse(asset.Src)
		if err != nil {
			return fmt.Errorf("cannot parse url %s: %v", asset.Src, err)
		}

		if asset.Checksum != "" {
			if err := file.DownloadFileWithChecksum(URL.String(), asset.Dest, asset.Checksum); err != nil {
				return err
			}
		} else if err := file.DownloadFile(URL.String(), asset.Dest); err != nil {
			return err
		}

		// Dry-run prints the curl command but writes nothing, so skip chmod.
		if config.DryRun {
			continue
		}
		if asset.Executable {
			if err := os.Chmod(asset.Dest, 0755); err != nil {
				return err
			}
		}
	}

	return nil
}

// resolveChecksums maps the published checksum files onto the assets Download
// fetches. Missing or unreachable checksums degrade to an empty value so
// verification is skipped instead of blocking create.
func resolveChecksums(ks *spec.K3sSpec) (binarySHA, imageSHA, helmSHA string) {
	checksums, err := fetchReleaseChecksums(ks)
	if err != nil {
		log.Warnf("Skipping k3s binary and airgap image checksum verification: %v", err)
	} else {
		binaryName := path.Base(ks.BinaryURL())
		binarySHA = checksums[binaryName]
		if binarySHA == "" {
			log.Warnf("Checksum for %s not found in release checksums; skipping verification", binaryName)
		}
		imageName := ks.ImageName()
		imageSHA = checksums[imageName]
		if imageSHA == "" {
			log.Warnf("Checksum for %s not found in release checksums; skipping verification", imageName)
		}
	}

	if sha, err := fetchSHA256(ks.HelmBinaryURL() + ".sha256sum"); err != nil {
		log.Warnf("Skipping helm checksum verification: %v", err)
	} else {
		helmSHA = sha
	}
	return binarySHA, imageSHA, helmSHA
}

// fetchReleaseChecksums downloads sha256sum-<arch>.txt from the k3s release and
// returns every listed asset keyed by filename. The file lists each asset as
// "<hash>  <filename>".
func fetchReleaseChecksums(ks *spec.K3sSpec) (map[string]string, error) {
	sumURL, err := url.JoinPath(ks.BaseURL(), fmt.Sprintf("sha256sum-%s.txt", config.DefaultArchitecture))
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(sumURL)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch checksum file %s: %v", sumURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch checksum file %s: %s", sumURL, resp.Status)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	checksums := make(map[string]string)
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			checksums[fields[1]] = fields[0]
		}
	}
	return checksums, nil
}

// fetchSHA256 downloads a checksum file whose first column is the SHA-256 hash,
// such as helm's <tarball>.sha256sum.
func fetchSHA256(rawURL string) (string, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(rawURL)
	if err != nil {
		return "", fmt.Errorf("failed to fetch checksum %s: %v", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to fetch checksum %s: %s", rawURL, resp.Status)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	fields := strings.Fields(string(body))
	if len(fields) == 0 {
		return "", fmt.Errorf("checksum file %s is empty", rawURL)
	}
	digest := fields[0]
	if len(digest) != sha256.Size*2 {
		return "", fmt.Errorf("checksum file %s does not contain a SHA-256 hash", rawURL)
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", fmt.Errorf("checksum file %s does not contain a SHA-256 hash", rawURL)
	}
	return digest, nil
}
