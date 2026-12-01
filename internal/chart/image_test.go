package chart

import "testing"

func TestRuntimeImageRef(t *testing.T) {
	tests := []struct {
		name string
		img  string
		want string
	}{
		{
			name: "registry opencsg",
			img:  "registry.opencsg.com/opencsghq/foo:v1",
			want: "registry.opencsg.com/opencsghq/foo:v1",
		},
		{
			name: "registry quay",
			img:  "quay.io/opencsghq/foo:v1",
			want: "quay.io/opencsghq/foo:v1",
		},
		{
			name: "registry with port",
			img:  "localhost:5000/foo:v1",
			want: "localhost:5000/foo:v1",
		},
		{
			name: "localhost without port",
			img:  "localhost/foo:v1",
			want: "localhost/foo:v1",
		},
		{
			name: "bare name",
			img:  "nginx",
			want: "docker.io/nginx",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runtimeImageRef(tt.img); got != tt.want {
				t.Fatalf("runtimeImageRef(%q) = %q, want %q", tt.img, got, tt.want)
			}
		})
	}
}

func TestImageRegComplete(t *testing.T) {
	tests := []struct {
		name string
		img  string
		want string
	}{
		{
			name: "already has registry",
			img:  "registry.opencsg.com/opencsghq/foo:v1",
			want: "registry.opencsg.com/opencsghq/foo:v1",
		},
		{
			name: "already has external registry",
			img:  "quay.io/opencsghq/foo:v1",
			want: "quay.io/opencsghq/foo:v1",
		},
		{
			name: "bare image",
			img:  "nginx:latest",
			want: "registry.opencsg.com/opencsghq/nginx:latest",
		},
		{
			name: "namespace only",
			img:  "opencsghq/foo:tag",
			want: "registry.opencsg.com/opencsghq/foo:tag",
		},
		{
			name: "double registry prefix",
			img:  "registry.opencsg.com/opencsghq/registry.opencsg.com/x:tag",
			want: "registry.opencsg.com/opencsghq/x:tag",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := imageRegComplete(tt.img); got != tt.want {
				t.Fatalf("imageRegComplete(%q) = %q, want %q", tt.img, got, tt.want)
			}
		})
	}
}
