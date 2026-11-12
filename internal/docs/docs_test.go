package docs

import (
	"encoding/json"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestOpenAPISpecParsesAndDocumentsAnalysisAPI(t *testing.T) {
	source, err := files.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := yaml.YAMLToJSON(source)
	if err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	var document struct {
		Paths      map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err = json.Unmarshal(spec, &document); err != nil {
		t.Fatal(err)
	}
	for path, method := range map[string]string{
		"/api/v1/projects/{projectId}/versions/{versionId}/analysis":                  "put",
		"/api/v1/projects/{projectId}/versions/{versionId}/analyses":                  "get",
		"/api/v1/projects/{projectId}/versions/{versionId}/analysis/events/{eventId}": "patch",
		"/api/v1/projects/{projectId}/analyses/{analysisId}":                          "get",
		"/api/v1/projects/{projectId}/analysis-reviews":                               "get",
	} {
		if _, ok := document.Paths[path][method]; !ok {
			t.Errorf("missing %s %s", method, path)
		}
	}
	for _, name := range []string{"FusionPayload", "FusionEvent", "AnalysisResult", "AnalysisEvent", "AnalysisReview"} {
		if _, ok := document.Components.Schemas[name]; !ok {
			t.Errorf("missing schema %s", name)
		}
	}
}
