//go:build staging

package stagingcheck

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
)

const (
	// Caddy's default encode matcher compresses application/json answers of
	// at least minCaddyBytes; the backend compresses those of at least
	// minBackendBytes. An answer between them is compressed only if Caddy
	// compresses /api.
	minCaddyBytes   = 512
	minBackendBytes = 10 << 10
)

// An API answer too small for the backend to compress reaches a caller that
// accepts gzip uncompressed: Caddy leaves /api alone.
func TestSmallAPIAnswerIsNotCompressed(t *testing.T) {
	sess := sharedSession(t)
	ctx := t.Context()
	client := &http.Client{Transport: compatibleTransport{next: newTransport()}, Jar: sess.jar}
	games := nommiev1connect.NewGameServiceClient(client, siteURL+api.Prefix, connect.WithProtoJSON())

	created, err := games.CreateGame(ctx, connect.NewRequest(&nommiev1.CreateGameRequest{}))
	if err != nil {
		t.Fatalf("CreateGame: %v", err)
	}
	id, version := created.Msg.GetGameId(), created.Msg.GetVersion()

	offers, err := games.ListAIPlayers(ctx, connect.NewRequest(&nommiev1.ListAIPlayersRequest{}))
	if err != nil {
		t.Fatalf("ListAIPlayers: %v", err)
	}
	if len(offers.Msg.GetOfferedAi()) == 0 {
		t.Fatal("no AI player is offered")
	}
	offer := offers.Msg.GetOfferedAi()[0]
	difficulty := nommiev1.AiDifficulty_AI_DIFFICULTY_UNSPECIFIED
	if len(offer.GetDifficulties()) > 0 {
		difficulty = offer.GetDifficulties()[0]
	}
	for range 3 {
		added, err := games.AddAI(ctx, connect.NewRequest(&nommiev1.AddAIRequest{
			GameId: id, Version: version, Personality: offer.GetPersonality(), Difficulty: difficulty,
		}))
		if err != nil {
			t.Fatalf("AddAI: %v", err)
		}
		version = added.Msg.GetVersion()
	}
	ready, err := games.SetReady(ctx, connect.NewRequest(&nommiev1.SetReadyRequest{GameId: id, Version: version, Ready: true}))
	if err != nil {
		t.Fatalf("SetReady: %v", err)
	}
	if _, err := games.StartGame(ctx, connect.NewRequest(&nommiev1.StartGameRequest{GameId: id, Version: ready.Msg.GetVersion()})); err != nil {
		t.Fatalf("StartGame: %v", err)
	}

	// Plain net/http with Accept-Encoding set by hand: the transport then
	// leaves the body and the header as they arrived.
	body := fmt.Sprintf(`{"gameId":"%d"}`, id)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, siteURL+api.Prefix+"/nommie.v1.GameService/GetGame", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Encoding", "gzip")
	sendCompatibility(req)
	resp, err := newClient(sess.jar).Do(req)
	if err != nil {
		t.Fatalf("GetGame: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading GetGame: %v", err)
	}

	t.Logf("GetGame answer: %d bytes, Content-Encoding %q", len(got), resp.Header.Get("Content-Encoding"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GetGame = %d, want 200:\n%s", resp.StatusCode, got)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" {
		t.Fatalf("Content-Encoding = %q on a %d-byte answer, want none", enc, len(got))
	}
	if n := len(got); n < minCaddyBytes || n >= minBackendBytes {
		t.Fatalf("the answer is %d bytes: the check needs one from %d to under %d to tell Caddy from the backend", n, minCaddyBytes, minBackendBytes)
	}
}
