package deploy_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// Criterion 25.
func TestDown(t *testing.T) {
	all := []string{"nommie-staging_default", "nommie-staging_edge", "nommie-staging_poller", "nommie-staging-publish_default"}
	// up is a site with everything there, beside what is not the site's.
	up := func(w *world) {
		w.stacks = []string{
			"nommie-staging", "nommie-staging-monitoring", "nommie-staging-publish", "nommie-stagingx", "nommie-staging-migrate",
		}
		for _, network := range all {
			w.networks[network] = true
		}
	}
	others := []string{"nommie-staging-monitoring", "nommie-stagingx"}
	removals := []string{
		"remove stack nommie-staging-migrate", "remove stack nommie-staging-publish", "remove stack nommie-staging",
	}
	down := func(name string, prepare func(w *world), check func(t *testing.T, w *world, took time.Duration, err error)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld()
				prepare(w)
				start := time.Now()
				err := w.deploy().Down(t.Context())
				check(t, w, time.Since(start), err)
			})
		})
	}
	succeeds := func(name string, prepare func(w *world), after time.Duration, want, stacks []string) {
		down(name, prepare, func(t *testing.T, w *world, took time.Duration, err error) {
			ok(t, err)
			within(t, took, after)
			expect(t, w, want)
			if !slices.Equal(w.stacks, stacks) {
				t.Errorf("the stacks left are %q, want %q", w.stacks, stacks)
			}
			for _, network := range all {
				if w.has(network) {
					t.Errorf("done while %s is there", network)
				}
			}
		})
	}

	succeeds("the site's stacks", up, 0, removals, others)
	succeeds("one stack alone", func(w *world) { w.stacks = []string{"nommie-staging"} }, 0,
		removals[2:], []string{})
	succeeds("nothing there", func(w *world) { w.first() }, 0, nil, nil)
	for _, network := range all {
		succeeds("waits for "+network, func(w *world) {
			up(w)
			w.lingers[network] = 20 * s
		}, 20*s, removals, others)
	}
	// A deploy that failed between making the edge network and the stack.
	succeeds("an edge network that no stack holds", func(w *world) {
		w.first()
		w.networks["nommie-staging_edge"] = true
	}, 0, []string{"remove network nommie-staging_edge"}, nil)
	succeeds("an edge network held for a while", func(w *world) {
		w.first()
		w.networks["nommie-staging_edge"] = true
		w.edgeHeld = 20 * s
	}, 20*s, []string{"remove network nommie-staging_edge"}, nil)

	down("a network that stays", func(w *world) {
		up(w)
		w.lingers["nommie-staging_default"] = time.Hour
	}, func(t *testing.T, w *world, took time.Duration, err error) {
		if err == nil {
			t.Errorf("done while a network is there")
		}
		within(t, took, 60*s)
	})
	down("the stacks cannot be listed", func(w *world) { up(w); w.fail["stack ls"] = errDaemon },
		func(t *testing.T, w *world, took time.Duration, err error) {
			if err == nil {
				t.Errorf("done")
			}
			within(t, took, 0)
			expect(t, w, nil)
		})
	for _, network := range all {
		down("the lookup of "+network+" fails", func(w *world) { up(w); w.fail["network ls "+network] = errDaemon },
			func(t *testing.T, w *world, took time.Duration, err error) {
				if err == nil {
					t.Errorf("done")
				}
				within(t, took, 0)
			})
	}
}
