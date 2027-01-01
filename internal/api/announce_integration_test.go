//go:build integration

package api_test

import (
	"errors"
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// The change has committed, so a failure to announce it fails nothing.
func TestAFailedAnnouncementDoesNotFailTheCall(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	host, guest := g.person("Host"), g.person("Guest")
	id, version := host.create("")
	notifier.failWith(errors.New("the announcement was lost"))

	joined, err := gcall(guest, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: version})
	if err != nil {
		t.Fatalf("JoinGame failed because its announcement did: %v", err)
	}
	if got := host.current(id); got != joined.GetVersion() || got == version {
		t.Errorf("the game is at version %d; the join answered %d from %d", got, joined.GetVersion(), version)
	}
}
