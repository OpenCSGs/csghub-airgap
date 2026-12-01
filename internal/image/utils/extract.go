package utils

import (
	"bytes"
	"csghub-airgap/internal/log"
	"regexp"
	"strings"
	"text/template"
	"unicode"

	"go.yaml.in/yaml/v3"
)

type ExtractRule struct {
	Name        string              // Rule name, e.g., "csi" / "engine"
	Path        string              // Supports wildcard *, e.g., "csi.*" or "image.*"
	Template    string              // Template to construct image, e.g., "{{ if .registry }}{{ .registry }}/{{ else }}docker.io/{{ end }}{{ .repository }}:{{ .tag }}"
	ReplaceFunc func(string) string // Optional post-processing function for the extracted image string
}

type ExtractOption struct {
	FromValues bool
	FromKind   string
	Rules      []ExtractRule
}

var imgRegex2 = regexp.MustCompile(`^[a-zA-Z0-9.-]+(:[0-9]+)?/[a-zA-Z0-9_\-./]+(:[a-zA-Z0-9_\-.]+|@sha256:[a-f0-9]{64})$`)

// ExtractAllImages Merge chart images + values images, remove duplicates
func ExtractAllImages(manifest string, values []string, opt ExtractOption) []string {
	set := map[string]struct{}{}

	// 1. Images already in YAML
	for _, img := range Extract(manifest) {
		set[img] = struct{}{}
	}

	for _, value := range values {
		var valuesMap map[string]interface{}
		if err := yaml.Unmarshal([]byte(value), &valuesMap); err != nil {
			log.Fatalf("yaml parse error: %v", err)
		}

		// 2. Extract images from values.yaml
		if opt.FromValues || opt.FromKind != "" {
			imgs := ExtractImagesFromGeneric(valuesMap, opt.Rules)
			for _, img := range imgs {
				set[img] = struct{}{}
			}
		}
	}

	// 3. Remove duplicates and output
	var result []string
	for img := range set {
		result = append(result, img)
	}

	return result
}

// ExtractImagesFromGeneric Extract images from values.yaml according to rules
func ExtractImagesFromGeneric(values map[string]interface{}, rules []ExtractRule) []string {
	var result []string
	for _, rule := range rules {
		items := Walk(values, strings.Split(rule.Path, "."))
		tmpl, err := template.New("").Parse(rule.Template)
		if err != nil {
			log.Warnf("parse template error for rule %s: %v", rule.Name, err)
			continue
		}
		for _, item := range items {
			switch v := item.(type) {
			case string:
				img := strings.TrimSpace(v)
				if img == "" {
					continue
				}
				if rule.ReplaceFunc != nil {
					img = rule.ReplaceFunc(img)
				}
				result = append(result, img)
			case map[string]interface{}:
				var buf bytes.Buffer
				err = tmpl.Execute(&buf, v)
				if err != nil {
					log.Warnf("template execute error for rule %s: %v", rule.Name, err)
					continue
				}
				img := strings.TrimSpace(buf.String())
				if img == "" {
					continue
				}
				if rule.ReplaceFunc != nil {
					img = rule.ReplaceFunc(img)
				}
				result = append(result, img)
			}
		}
	}

	return result
}

// Extract all images from Manifests
func Extract(manifest string) []string {
	imgRegex1 := `image:\s*["']?([a-zA-Z0-9./:-]+(?:@[a-f0-9]+)?)["']?`

	imageSet := make(map[string]struct{})
	for _, img := range ExtractByRegex(manifest, imgRegex1) {
		if imgRegex2.MatchString(img) {
			imageSet[img] = struct{}{}
		}
	}

	var images []string
	for img := range imageSet {
		images = append(images, img)
	}

	return images
}

// ExtractEmbedded extracts image refs embedded in string values, such as TOML
// `image = "..."` lines and `*_IMAGE: "..."` env entries. These refs never
// appear as pod image fields, so the YAML regex cannot see them.
func ExtractEmbedded(manifest string) []string {
	patterns := []string{
		`(?m)^\s*image\s*=\s*"([^"]+)"`,
		`(?m)^\s*-\s*image\s*:\s*"?([^\s"']+)"?\s*$`,
		`(?m)^\s*[A-Za-z0-9_]*IMAGE[A-Za-z0-9_]*:\s*"?([^\s"']+)"?\s*$`,
	}

	seen := make(map[string]struct{})
	var images []string
	for _, pattern := range patterns {
		for _, img := range ExtractByRegex(manifest, pattern) {
			if !looksLikeImageRef(img) {
				continue
			}
			if _, ok := seen[img]; ok {
				continue
			}
			seen[img] = struct{}{}
			images = append(images, img)
		}
	}

	return images
}

// looksLikeImageRef reports whether v resembles a container image reference
// rather than a URL, version string, or policy keyword.
func looksLikeImageRef(v string) bool {
	if strings.Contains(v, "://") || strings.IndexFunc(v, unicode.IsSpace) != -1 {
		return false
	}
	return strings.Contains(v, "/") || strings.Contains(v, ":")
}

// ExtractByRegex extracts all unique matches from the given manifest string
// based on the provided regular expression pattern. The pattern must contain
// at least one capturing group. Returns a slice of matched strings with duplicates removed.
func ExtractByRegex(manifest string, pattern string) []string {
	var results []string
	seen := make(map[string]struct{})

	re := regexp.MustCompile(pattern)
	matches := re.FindAllStringSubmatch(manifest, -1)

	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		item := match[1]
		if _, ok := seen[item]; !ok {
			results = append(results, item)
			seen[item] = struct{}{}
		}
	}

	return results
}

// Walk traverse map/slice, supports * wildcard
func Walk(data interface{}, path []string) []interface{} {
	if len(path) == 0 {
		return []interface{}{data}
	}

	switch node := data.(type) {
	case map[string]interface{}:
		key := path[0]
		if key == "*" {
			var result []interface{}
			for _, v := range node {
				result = append(result, Walk(v, path[1:])...)
			}
			return result
		}
		if v, ok := node[key]; ok {
			return Walk(v, path[1:])
		}
	case map[interface{}]interface{}:
		key := path[0]
		if key == "*" {
			var result []interface{}
			for _, v := range node {
				result = append(result, Walk(v, path[1:])...)
			}
			return result
		}
		if v, ok := node[key]; ok {
			return Walk(v, path[1:])
		}
	case []interface{}:
		var result []interface{}
		for _, item := range node {
			result = append(result, Walk(item, path)...)
		}
		return result
	}
	return nil
}
