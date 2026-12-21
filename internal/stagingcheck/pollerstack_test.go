//go:build staging

package stagingcheck

import "testing"

// After the deploy of local staging the poller exists and wants no replica.
func TestLocalPollerServiceIsIdle(t *testing.T) {
	if got := replicas(t, "nommie-local_poller"); got != "0/0" {
		t.Errorf("nommie-local_poller replicas = %s, want 0/0", got)
	}
}
