package file

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDownloadOnce(t *testing.T) {
	const (
		existingLocal = "existing-local-file"
		resumedBody   = "0123456789"
		restartBody   = "abc"
		shortBody     = "0123456789"
	)

	cases := []struct {
		name       string
		local      string
		handler    func(getCalls *int) http.Handler
		wantReused bool
		wantErr    string
		wantBody   string
		wantGET    int
	}{
		{
			name:  "head failure reuses local file without get",
			local: existingLocal,
			handler: func(getCalls *int) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodHead {
						http.Error(w, "head unavailable", http.StatusInternalServerError)
						return
					}
					*getCalls++
					_, _ = w.Write([]byte("remote"))
				})
			},
			wantReused: true,
			wantBody:   existingLocal,
			wantGET:    0,
		},
		{
			name:  "range request resumes partial file",
			local: resumedBody[:4],
			handler: func(getCalls *int) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodHead {
						w.Header().Set("Content-Length", strconv.Itoa(len(resumedBody)))
						return
					}
					*getCalls++
					start := parseRangeStart(r.Header.Get("Range"))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = w.Write([]byte(resumedBody[start:]))
				})
			},
			wantBody: resumedBody,
			wantGET:  1,
		},
		{
			name:  "matching local size reuses without get",
			local: resumedBody,
			handler: func(getCalls *int) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodHead {
						w.Header().Set("Content-Length", strconv.Itoa(len(resumedBody)))
						return
					}
					*getCalls++
					http.Error(w, "unexpected GET", http.StatusInternalServerError)
				})
			},
			wantReused: true,
			wantBody:   resumedBody,
			wantGET:    0,
		},
		{
			name:  "server ignoring range returns full body without duplicate prefix",
			local: resumedBody[:5],
			handler: func(getCalls *int) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodHead {
						w.Header().Set("Content-Length", strconv.Itoa(len(resumedBody)))
						return
					}
					*getCalls++
					_, _ = w.Write([]byte(resumedBody))
				})
			},
			wantBody: resumedBody,
			wantGET:  1,
		},
		{
			name:  "local larger than remote restarts download",
			local: restartBody + "stale",
			handler: func(getCalls *int) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodHead {
						w.Header().Set("Content-Length", strconv.Itoa(len(restartBody)))
						return
					}
					*getCalls++
					_, _ = w.Write([]byte(restartBody))
				})
			},
			wantBody: restartBody,
			wantGET:  1,
		},
		{
			name: "short response reports incomplete download",
			handler: func(getCalls *int) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodHead {
						w.Header().Set("Content-Length", strconv.Itoa(len(shortBody)))
						return
					}
					*getCalls++
					_, _ = w.Write([]byte(shortBody[:4]))
				})
			},
			wantErr: "incomplete download",
			wantGET: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			getCalls := 0
			srv := httptest.NewServer(tc.handler(&getCalls))
			defer srv.Close()

			savePath := filepath.Join(t.TempDir(), "asset.bin")
			if tc.local != "" {
				if err := os.WriteFile(savePath, []byte(tc.local), 0644); err != nil {
					t.Fatal(err)
				}
			}

			reused, err := downloadOnce(srv.URL, savePath, 5)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if reused != tc.wantReused {
				t.Errorf("reused = %v, want %v", reused, tc.wantReused)
			}
			if getCalls != tc.wantGET {
				t.Errorf("GET calls = %d, want %d", getCalls, tc.wantGET)
			}
			if tc.wantBody != "" {
				got, err := os.ReadFile(savePath)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != tc.wantBody {
					t.Errorf("file = %q, want %q", got, tc.wantBody)
				}
			}
		})
	}
}

func TestDownloadFileWithChecksum(t *testing.T) {
	const body = "already-downloaded"
	expected := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))

	cases := []struct {
		name        string
		local       string
		wantMinReqs int
		wantReqs    int
	}{
		{
			name:     "matching local file skips http",
			local:    body,
			wantReqs: 0,
		},
		{
			name:        "corrupt local file is downloaded again",
			local:       "corrupt",
			wantMinReqs: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Method == http.MethodHead {
					w.Header().Set("Content-Length", strconv.Itoa(len(body)))
					return
				}
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()

			savePath := filepath.Join(t.TempDir(), "asset.bin")
			if err := os.WriteFile(savePath, []byte(tc.local), 0644); err != nil {
				t.Fatal(err)
			}

			if err := DownloadFileWithChecksum(srv.URL, savePath, expected); err != nil {
				t.Fatalf("DownloadFileWithChecksum: %v", err)
			}
			if tc.wantMinReqs > 0 {
				if requests < tc.wantMinReqs {
					t.Errorf("requests = %d, want at least %d", requests, tc.wantMinReqs)
				}
			} else if requests != tc.wantReqs {
				t.Errorf("requests = %d, want %d", requests, tc.wantReqs)
			}

			got, err := os.ReadFile(savePath)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != body {
				t.Errorf("file = %q, want %q", got, body)
			}
		})
	}
}

func parseRangeStart(header string) int {
	value := strings.TrimSuffix(strings.TrimPrefix(header, "bytes="), "-")
	start, _ := strconv.Atoi(value)
	return start
}
