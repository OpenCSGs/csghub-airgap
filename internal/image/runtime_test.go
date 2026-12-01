package image

import (
	"reflect"
	"testing"
)

func TestParseConfigData(t *testing.T) {
	tests := []struct {
		name          string
		category      string
		data          string
		computeFilter []string
		want          []RuntimeImageInfo
	}{
		{
			name:     "top-level image",
			category: "sandbox",
			data:     `{"engine_name":"sandbox","image":"registry.opencsg.com/opencsghq/sandbox:v1"}`,
			want: []RuntimeImageInfo{
				{Category: "sandbox", EngineName: "sandbox", Image: "registry.opencsg.com/opencsghq/sandbox:v1"},
			},
		},
		{
			name:     "engine images",
			category: "inference",
			data:     `{"engine_name":"vllm","engine_images":[{"image":"registry.opencsg.com/opencsghq/vllm:v1","compute_type":"gpu","engine_version":"0.1","driver_version":"550"}]}`,
			want: []RuntimeImageInfo{
				{
					Category:    "inference",
					EngineName:  "vllm",
					ComputeType: "gpu",
					Image:       "registry.opencsg.com/opencsghq/vllm:v1",
					EngineVer:   "0.1",
					DriverVer:   "550",
				},
			},
		},
		{
			name:          "compute filter",
			category:      "inference",
			data:          `{"engine_name":"vllm","engine_images":[{"image":"registry.opencsg.com/opencsghq/vllm-cpu:v1","compute_type":"cpu"},{"image":"registry.opencsg.com/opencsghq/vllm-gpu:v1","compute_type":"gpu"}]}`,
			computeFilter: []string{"gpu"},
			want: []RuntimeImageInfo{
				{Category: "inference", EngineName: "vllm", ComputeType: "gpu", Image: "registry.opencsg.com/opencsghq/vllm-gpu:v1"},
			},
		},
		{
			name:          "top-level image ignores compute filter",
			category:      "sandbox",
			data:          `{"engine_name":"sandbox","image":"registry.opencsg.com/opencsghq/sandbox:v1","engine_images":[{"image":"registry.opencsg.com/opencsghq/cpu:v1","compute_type":"cpu"}]}`,
			computeFilter: []string{"gpu"},
			want: []RuntimeImageInfo{
				{Category: "sandbox", EngineName: "sandbox", Image: "registry.opencsg.com/opencsghq/sandbox:v1"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseConfigData(tt.category, []byte(tt.data), tt.computeFilter)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parseConfigData() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
