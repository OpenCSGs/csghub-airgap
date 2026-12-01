package file

import (
	"crypto/sha256"
	"csghub-airgap/internal/config"
	"csghub-airgap/internal/log"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/schollz/progressbar/v3"
)

const (
	DefaultRetry   = 3
	DefaultTimeout = 10
)

// DownloadFile is a generic file download function
func DownloadFile(url, savePath string) error {
	if config.DryRun {
		log.Infof("[DRY-RUN] $ curl -fL -C - -o %s %s", savePath, url)
		return nil
	}

	dir := filepath.Dir(savePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %v", dir, err)
	}

	var lastErr error
	for i := 0; i <= DefaultRetry; i++ {
		if i > 0 {
			log.Warnf("Download failed, retry attempt %d/%d for %s: %v", i, DefaultRetry, filepath.Base(savePath), lastErr)
			time.Sleep(time.Duration(i) * 2 * time.Second) // exponential backoff
		}

		reused, err := downloadOnce(url, savePath, DefaultTimeout)
		if err != nil {
			lastErr = err
			continue
		}

		// Verify downloaded file is not empty
		fi, err := os.Stat(savePath)
		if err != nil {
			lastErr = fmt.Errorf("failed to verify file: %v", err)
			log.Error(lastErr)
			continue
		} else if fi.Size() == 0 {
			lastErr = errors.New("downloaded file is empty")
			log.Error(lastErr)
			_ = os.Remove(savePath)
			continue
		}

		if reused {
			log.Infof("File already available: %s", savePath)
		} else {
			log.Infof("File downloaded successfully: %s", savePath)
		}
		return nil
	}

	return fmt.Errorf("download failed after %d retries: %v", DefaultRetry, lastErr)
}

// DownloadFileWithChecksum downloads url to savePath and verifies the resulting
// file against the expected SHA-256. DownloadFile only checks that the file is
// non-empty, so a partial download resumed into the wrong bytes, or a corrupt
// file returned by a mirror/proxy, silently passes as success. On a mismatch
// the file is deleted and re-downloaded from scratch (fresh, no resume) before
// giving up.
func DownloadFileWithChecksum(url, savePath, expected string) error {
	if expected == "" {
		return DownloadFile(url, savePath)
	}

	if _, err := os.Stat(savePath); err == nil {
		actual, err := sha256Hex(savePath)
		if err != nil {
			return fmt.Errorf("failed to compute sha256 of %s: %v", savePath, err)
		}
		if actual == expected {
			log.Infof("SHA-256 already verified, reusing %s", filepath.Base(savePath))
			return nil
		}
		log.Warnf("SHA-256 mismatch for %s (expected %s, got %s); deleting local file", filepath.Base(savePath), expected, actual)
		if err := os.Remove(savePath); err != nil {
			return fmt.Errorf("failed to remove %s: %v", savePath, err)
		}
	}

	for attempt := 0; ; attempt++ {
		if err := DownloadFile(url, savePath); err != nil {
			return err
		}

		actual, err := sha256Hex(savePath)
		if err != nil {
			return fmt.Errorf("failed to compute sha256 of %s: %v", savePath, err)
		}
		if actual == expected {
			log.Infof("SHA-256 verified: %s", filepath.Base(savePath))
			return nil
		}

		if attempt >= DefaultRetry {
			return fmt.Errorf("sha256 verification failed for %s: expected %s, got %s", savePath, expected, actual)
		}
		log.Warnf("SHA-256 mismatch for %s (expected %s, got %s); deleting and re-downloading from scratch", filepath.Base(savePath), expected, actual)
		_ = os.Remove(savePath)
	}
}

// sha256Hex returns the lowercase hex SHA-256 of the file at path.
func sha256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// downloadOnce performs a single download attempt, reusing a complete local
// file or resuming a partial one when the remote size can be determined.
func downloadOnce(url, savePath string, timeout int) (bool, error) {
	client := &http.Client{
		Transport: &http.Transport{
			DisableCompression: true,
			DialContext: (&net.Dialer{
				Timeout:   time.Duration(timeout) * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		},
	}

	var localSize int64
	if fi, err := os.Stat(savePath); err == nil {
		localSize = fi.Size()
	}

	// HEAD gives the remote size used for reuse and resume. A failed HEAD must
	// not fail the download; it only disables size checks for this attempt.
	fileSize := int64(-1)
	headFailed := false
	headReq, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return false, err
	}
	headResp, err := client.Do(headReq)
	if err != nil {
		headFailed = true
		log.Warnf("HEAD request for %s failed, size check skipped: %v", filepath.Base(savePath), err)
	} else {
		defer headResp.Body.Close()
		if headResp.StatusCode != http.StatusOK {
			headFailed = true
			log.Warnf("HEAD request for %s returned %s, size check skipped", filepath.Base(savePath), headResp.Status)
		} else if cl := headResp.Header.Get("Content-Length"); cl != "" {
			if size, err := strconv.ParseInt(cl, 10, 64); err == nil {
				fileSize = size
			}
		}
	}

	if localSize > 0 && fileSize <= 0 {
		if headFailed {
			log.Warnf("Reusing existing file without size verification: %s", filepath.Base(savePath))
		} else {
			log.Infof("File exists and Content-Length not provided, skipping download: %s", filepath.Base(savePath))
		}
		return true, nil
	}

	var startPos int64 = 0
	if fileSize > 0 {
		switch {
		case localSize == fileSize:
			log.Infof("File already fully downloaded: %s (%d bytes)", filepath.Base(savePath), fileSize)
			return true, nil
		case localSize > fileSize:
			log.Warnf("Local file %s is larger than remote (%d > %d bytes), re-downloading from scratch", filepath.Base(savePath), localSize, fileSize)
		case localSize > 0:
			startPos = localSize
			log.Infof("Partial file found, resuming from: %d/%d", startPos, fileSize)
		}
	}

	// GET request
	getReq, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return false, err
	}
	if startPos > 0 {
		getReq.Header.Set("Range", fmt.Sprintf("bytes=%d-", startPos))
	}

	resp, err := client.Do(getReq)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return false, fmt.Errorf("GET request failed: %s", resp.Status)
	}

	// If a Range was requested but the server ignored it (returned 200 with the
	// full body), appending would duplicate data. Fall back to a full re-download.
	if startPos > 0 && resp.StatusCode != http.StatusPartialContent {
		log.Warnf("Server did not honor Range request, restarting download of %s", filepath.Base(savePath))
		startPos = 0
	}

	// Open file for writing. O_APPEND for resume; when restarting from the
	// beginning (fresh download or server ignored Range) truncate so stale
	// bytes from a previous partial file are not left behind.
	flags := os.O_CREATE | os.O_WRONLY
	if startPos > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(savePath, flags, 0755)
	if err != nil {
		return false, err
	}
	defer f.Close()

	var writer io.Writer = f
	if fileSize > 0 {
		bar := progressbar.DefaultBytes(
			fileSize,
			fmt.Sprintf("Downloading %s", filepath.Base(savePath)),
		)
		bar.Set64(startPos)
		writer = io.MultiWriter(f, bar)
	} else {
		log.Infof("Downloading %s...", filepath.Base(savePath))
	}

	n, err := io.Copy(writer, resp.Body)
	if err != nil {
		return false, fmt.Errorf("failed to write file: %v", err)
	}

	written := startPos + n
	if fileSize > 0 && written != fileSize {
		return false, fmt.Errorf("incomplete download: wrote %d of %d bytes", written, fileSize)
	}

	return false, nil
}
