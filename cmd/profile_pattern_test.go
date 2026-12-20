package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stuttgart-things/claims/internal/templates"
)

// A role profile's pattern (claim-machinery-api#208) is shown next to the
// template's: LabUL limits developers' namespace names to dev-<name>, and a
// listing with only the template's pattern called the name free.
func TestProfilePatternShown(t *testing.T) {
	p := templates.Parameter{Name: "name", Type: "string", Required: true,
		Pattern: "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$", ProfilePattern: "^dev-[a-z0-9-]{0,45}[a-z0-9]$"}

	if got := patterns(p); got != "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$ and ^dev-[a-z0-9-]{0,45}[a-z0-9]$" {
		t.Errorf("patterns = %q", got)
	}
	if got := patterns(templates.Parameter{Pattern: "^a"}); got != "^a" {
		t.Errorf("template pattern only: %q", got)
	}

	var out bytes.Buffer
	tmpl := &templates.ClaimTemplate{}
	tmpl.Metadata.Name = "xr-namespace-minimal"
	tmpl.Spec.Parameters = []templates.Parameter{p}
	if err := printTemplate(&out, tmpl, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "and ^dev-[a-z0-9-]{0,45}[a-z0-9]$") {
		t.Errorf("claims templates does not show the profile pattern:\n%s", out.String())
	}

	if m := mcpParameterFrom(p); m.ProfilePattern != p.ProfilePattern || m.Pattern != p.Pattern {
		t.Errorf("get_template parameter %+v", m)
	}
}
