//go:build integration

package api_test

import (
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
)

// compressMinBytes is the size from which the server compresses an answer.
const compressMinBytes = 10 << 10

// A client with Connect's defaults, as a browser's is, accepts gzip. A game
// answer is far below the threshold, so it comes back uncompressed.
func TestASmallAnswerComesBackUncompressed(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	ann := tb.seats[0]
	want := ann.game(tb.id)

	hc := &http.Client{}
	t.Cleanup(hc.CloseIdleConnections)
	req := connect.NewRequest(&nommiev1.GetGameRequest{GameId: tb.id})
	req.Header().Set("Cookie", sessionCookie+"="+ann.token)
	res, err := nommiev1connect.NewGameServiceClient(hc, g.base, compatible()).GetGame(t.Context(), req)
	if err != nil {
		t.Fatalf("GetGame with a client that accepts gzip: %v", err)
	}
	if got := res.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("the answer's Content-Encoding is %q, want none", got)
	}
	if !proto.Equal(res.Msg.GetGame(), want) {
		t.Errorf("the answer holds\n%v\nwant\n%v", res.Msg.GetGame(), want)
	}
}

// An answer of 10 KiB or more is compressed for a client that accepts gzip,
// and reads the same as the uncompressed answer.
func TestALargeAnswerComesBackCompressedAndReadsTheSame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	admin := g.newAdmin("Ada")
	for i := range 50 {
		g.personWithLongEmail("Person"+strings.Repeat("n", i%3), 250)
	}

	search := func(label string, opts ...connect.ClientOption) *connect.Response[nommiev1.SearchUsersResponse] {
		t.Helper()
		hc := &http.Client{}
		t.Cleanup(hc.CloseIdleConnections)
		opts = append(opts, compatible())
		req := connect.NewRequest(&nommiev1.SearchUsersRequest{Query: "long-email", PageSize: 50})
		req.Header().Set("Cookie", sessionCookie+"="+admin.token)
		res, err := nommiev1connect.NewAdminServiceClient(hc, g.base, opts...).SearchUsers(t.Context(), req)
		if err != nil {
			t.Fatalf("%s: SearchUsers: %v", label, err)
		}
		return res
	}

	plain := search("client that accepts no compression", connect.WithAcceptCompression("gzip", nil, nil))
	if got := len(plain.Msg.GetUsers()); got != 50 {
		t.Fatalf("the search answered %d users, want a page of 50", got)
	}
	if size := proto.Size(plain.Msg); size < compressMinBytes {
		t.Fatalf("the answer is %d bytes, below %d: the test no longer makes an answer large enough", size, compressMinBytes)
	} else {
		t.Logf("the answer is %d bytes", size)
	}
	if got := plain.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("a client that accepts no compression got Content-Encoding %q, want none", got)
	}

	zipped := search("client that accepts gzip")
	if got := zipped.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("the large answer's Content-Encoding is %q, want gzip", got)
	}
	if !proto.Equal(zipped.Msg, plain.Msg) {
		t.Errorf("the compressed answer holds\n%v\nwant\n%v", zipped.Msg, plain.Msg)
	}
}
