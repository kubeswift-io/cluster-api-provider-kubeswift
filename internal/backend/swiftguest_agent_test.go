package backend

import (
	"testing"

	infrav1 "github.com/kubeswift-io/cluster-api-provider-kubeswift/api/v1alpha1"
)

func TestRenderSwiftGuest_GuestAgent(t *testing.T) {
	cases := map[string]struct {
		agent *infrav1.SwiftGuestAgent
		want  bool
	}{
		"unset":    {nil, false},
		"disabled": {&infrav1.SwiftGuestAgent{}, false},
		"enabled":  {&infrav1.SwiftGuestAgent{Enabled: true}, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			req, cfg := testRenderRequest(nil, "")
			cfg.GuestAgent = c.agent
			spec := renderSwiftGuest(req, cfg).Object["spec"].(map[string]interface{})
			got, set := spec["guestAgent"]
			if !c.want {
				// An existing machine must render as before this field existed.
				if set {
					t.Fatalf("spec.guestAgent present without being asked for: %v", got)
				}
				return
			}
			if m, ok := got.(map[string]interface{}); !ok || m["enabled"] != true {
				t.Fatalf("spec.guestAgent = %v, want {enabled: true}", got)
			}
		})
	}
}
