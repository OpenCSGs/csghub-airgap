package utils

import (
	"reflect"
	"testing"
)

func TestExtractEmbedded(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		want     []string
	}{
		{
			name:     "toml image",
			manifest: `image = "registry.opencsg.com/opencsghq/dataflow:v2.7.0"`,
			want:     []string{"registry.opencsg.com/opencsghq/dataflow:v2.7.0"},
		},
		{
			name:     "env image unquoted",
			manifest: "CSGHUB_DATAFLOW_TEMPLATE_IMAGE: opencsghq/dataflow:v2.7.0-argo",
			want:     []string{"opencsghq/dataflow:v2.7.0-argo"},
		},
		{
			name:     "env image quoted",
			manifest: `SANDBOX_IMAGE: "opencsghq/sandbox:v1.2.3"`,
			want:     []string{"opencsghq/sandbox:v1.2.3"},
		},
		{
			name:     "single segment with tag",
			manifest: `- image: "nginx:latest"`,
			want:     []string{"nginx:latest"},
		},
		{
			name:     "image without tag",
			manifest: `- image: "opencsghq/foo"`,
			want:     []string{"opencsghq/foo"},
		},
		{
			name:     "list style image entry",
			manifest: `- image: "opencsghq/foo:v1"`,
			want:     []string{"opencsghq/foo:v1"},
		},
		{
			name:     "rejects url",
			manifest: `image = "https://example.com/opencsghq/foo:v1"`,
			want:     nil,
		},
		{
			name:     "rejects version",
			manifest: `image = "v1.2.3"`,
			want:     nil,
		},
		{
			name: "ignores yaml fields and urls",
			manifest: `imagePullPolicy: IfNotPresent
image: registry.opencsg.com/opencsghq/app:v1
CSGHUB_DATAFLOW_TEMPLATE_URL: https://example.com/templates/dataflow.yaml`,
			want: nil,
		},
		{
			name: "deduplicates across patterns",
			manifest: `image = "registry.opencsg.com/opencsghq/runner:v1"
RUNNER_IMAGE: "registry.opencsg.com/opencsghq/runner:v1"`,
			want: []string{"registry.opencsg.com/opencsghq/runner:v1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractEmbedded(tt.manifest)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ExtractEmbedded() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
