package k3s

import (
	"csghub-airgap/internal/config"
	"csghub-airgap/internal/spec"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestFetchReleaseChecksums(t *testing.T) {
	arch := config.DefaultArchitecture
	proxy := config.UseProxy
	t.Cleanup(func() {
		config.DefaultArchitecture = arch
		config.UseProxy = proxy
	})
	config.DefaultArchitecture = "amd64"
	config.UseProxy = false

	cases := []struct {
		name string
		body string
		want map[string]string
	}{
		{
			name: "parses all listed assets",
			body: "aaa  k3s\nbbb  k3s-airgap-images-amd64.tar.zst\nccc  k3s-arm64\n",
			want: map[string]string{
				"k3s":                             "aaa",
				"k3s-airgap-images-amd64.tar.zst": "bbb",
				"k3s-arm64":                       "ccc",
			},
		},
		{
			name: "ignores malformed lines",
			body: "aaa  k3s\nnot-a-checksum\n",
			want: map[string]string{"k3s": "aaa"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			ks := &spec.K3sSpec{ReleaseURL: srv.URL}
			got, err := fetchReleaseChecksums(ks)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("checksums = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFetchSHA256(t *testing.T) {
	const digest = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

	cases := []struct {
		name    string
		body    string
		want    string
		wantErr bool
	}{
		{
			name: "two column checksum",
			body: digest + "  helm-v3.20.1-linux-amd64.tar.gz\n",
			want: digest,
		},
		{
			name: "single column checksum",
			body: digest + "\n",
			want: digest,
		},
		{
			name:    "empty checksum",
			body:    " \n",
			wantErr: true,
		},
		{
			name:    "html error page is rejected",
			body:    "<html>proxy error</html>\n",
			wantErr: true,
		},
		{
			name:    "non-hex checksum is rejected",
			body:    strings.Repeat("z", 64) + "\n",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			got, err := fetchSHA256(srv.URL)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("checksum = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveChecksums(t *testing.T) {
	arch := config.DefaultArchitecture
	proxy := config.UseProxy
	t.Cleanup(func() {
		config.DefaultArchitecture = arch
		config.UseProxy = proxy
	})
	config.UseProxy = false

	const (
		version   = "v1.34.5+k3s1"
		helmSHA   = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
		binarySHA = "1111111111111111111111111111111111111111111111111111111111111111"
		imageSHA  = "2222222222222222222222222222222222222222222222222222222222222222"
	)

	cases := []struct {
		name            string
		arch            string
		releaseBody     string
		helmBody        string
		wantBinary      string
		wantImage       string
		wantHelm        string
		wantReleasePath string
		wantHelmPath    string
	}{
		{
			name: "amd64 assets",
			arch: "amd64",
			releaseBody: binarySHA + "  k3s\n" +
				imageSHA + "  k3s-airgap-images-amd64.tar.zst\n",
			helmBody:        helmSHA + "  helm-v3.20.1-linux-amd64.tar.gz\n",
			wantBinary:      binarySHA,
			wantImage:       imageSHA,
			wantHelm:        helmSHA,
			wantReleasePath: "/download/" + version + "/sha256sum-amd64.txt",
			wantHelmPath:    "/helm-v3.20.1-linux-amd64.tar.gz.sha256sum",
		},
		{
			name: "arm64 assets",
			arch: "arm64",
			releaseBody: binarySHA + "  k3s-arm64\n" +
				imageSHA + "  k3s-airgap-images-arm64.tar.zst\n",
			helmBody:        helmSHA + "  helm-v3.20.1-linux-arm64.tar.gz\n",
			wantBinary:      binarySHA,
			wantImage:       imageSHA,
			wantHelm:        helmSHA,
			wantReleasePath: "/download/" + version + "/sha256sum-arm64.txt",
			wantHelmPath:    "/helm-v3.20.1-linux-arm64.tar.gz.sha256sum",
		},
		{
			name:            "missing asset filename yields empty checksum",
			arch:            "amd64",
			releaseBody:     imageSHA + "  k3s-airgap-images-amd64.tar.zst\n",
			helmBody:        helmSHA + "  helm-v3.20.1-linux-amd64.tar.gz\n",
			wantBinary:      "",
			wantImage:       imageSHA,
			wantHelm:        helmSHA,
			wantReleasePath: "/download/" + version + "/sha256sum-amd64.txt",
			wantHelmPath:    "/helm-v3.20.1-linux-amd64.tar.gz.sha256sum",
		},
		{
			name:            "html helm checksum yields empty checksum",
			arch:            "amd64",
			releaseBody:     binarySHA + "  k3s\n" + imageSHA + "  k3s-airgap-images-amd64.tar.zst\n",
			helmBody:        "<html>proxy error</html>\n",
			wantBinary:      binarySHA,
			wantImage:       imageSHA,
			wantHelm:        "",
			wantReleasePath: "/download/" + version + "/sha256sum-amd64.txt",
			wantHelmPath:    "/helm-v3.20.1-linux-amd64.tar.gz.sha256sum",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config.DefaultArchitecture = tc.arch

			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				switch r.URL.Path {
				case tc.wantReleasePath:
					_, _ = w.Write([]byte(tc.releaseBody))
				case tc.wantHelmPath:
					_, _ = w.Write([]byte(tc.helmBody))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			ks := &spec.K3sSpec{
				ReleaseURL:  srv.URL,
				HelmURL:     srv.URL,
				HelmVersion: "v3.20.1",
				TargetOS:    "linux",
				InstallEnvs: map[string]string{"INSTALL_K3S_VERSION": version},
			}

			binarySHA, imageSHA, helmSHA := resolveChecksums(ks)
			if binarySHA != tc.wantBinary {
				t.Errorf("binary checksum = %q, want %q", binarySHA, tc.wantBinary)
			}
			if imageSHA != tc.wantImage {
				t.Errorf("image checksum = %q, want %q", imageSHA, tc.wantImage)
			}
			if helmSHA != tc.wantHelm {
				t.Errorf("helm checksum = %q, want %q", helmSHA, tc.wantHelm)
			}
			wantPaths := []string{tc.wantReleasePath, tc.wantHelmPath}
			if !reflect.DeepEqual(paths, wantPaths) {
				t.Errorf("request paths = %v, want %v", paths, wantPaths)
			}
		})
	}
}
