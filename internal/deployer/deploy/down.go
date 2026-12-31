package deploy

import (
	"context"
	"fmt"
	"slices"
)

// Down takes the site down: it removes the stacks of the jobs and the main
// stack, each only when it is there, and waits until their networks are gone, so
// that the next deploy starts on a clean slate. Everything a deploy needs to
// bring the site back is kept: the volumes and so the data, the secrets, the
// stored values, the record of the last deploy, the images and their names, and
// monitoring. Of the Settings it reads Name, DownLimit, Log and
// Command.
func (d *Deploy) Down(ctx context.Context) error {
	stack := d.env.Stack()
	there, err := d.docker.Stacks(ctx)
	if err != nil {
		return err
	}
	removed := false
	// The job stacks first: one still attached to the network stops the main
	// stack's network from being removed.
	for _, name := range []string{stack + "-migrate", stack + "-publish", stack} {
		if !slices.Contains(there, name) {
			continue
		}
		if err := d.docker.RemoveStack(ctx, name); err != nil {
			return err
		}
		removed = true
	}
	// Removal goes on after the command returns, and the next deploy needs it
	// finished. A removal begun before this one is waited for too.
	left := []string{stack + "_default", stack + "_edge", stack + "_poller", stack + "-publish_default"}
	gone, err := wait(ctx, d.DownLimit, func() (bool, error) {
		for len(left) > 0 {
			has, err := d.docker.HasNetwork(ctx, left[0])
			if err != nil {
				return false, err
			}
			// The deploy makes the edge network before the stack, so one that
			// failed between the two leaves it with no stack to remove it. One in
			// use is refused, and is asked about again.
			if has && (left[0] != stack+"_edge" || d.docker.RemoveNetwork(ctx, left[0]) != nil) {
				return false, nil
			}
			left = left[1:]
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	if !gone {
		return fmt.Errorf("the network %s was not removed within %s", left[0], d.DownLimit)
	}
	if removed {
		d.log("%s is down: its data, secrets and values are kept", d.Name)
	} else {
		d.log("%s has none of its stacks: nothing to take down", d.Name)
	}
	return nil
}
