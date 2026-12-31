// Package site asks a deployed site, through Caddy, whether it answers.
package site

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Ask asks a site, such as https://localhost:8443, for its page and for one
// call of the API that only a backend answers, until both answer or limit has
// passed.
//
// It is asked on this host's own address, with the site's name and port: many
// home routers do not pass a request for their own outside address back in.
// Being reachable from outside is checked by hand.
func Ask(ctx context.Context, address string, limit time.Duration) error {
	return ask(ctx, address, limit, (&net.Dialer{}).DialContext)
}

type dial func(ctx context.Context, network, address string) (net.Conn, error)

func ask(ctx context.Context, address string, limit time.Duration, connect dial) error {
	at, err := url.Parse(address)
	if err != nil || at.Host == "" {
		return fmt.Errorf("%s is not the address of a site", address)
	}
	ctx, cancel := context.WithTimeoutCause(ctx, limit, errTime)
	defer cancel()
	client := newClient(at.Hostname(), connect)
	address = strings.TrimSuffix(address, "/")

	page, api := false, false
	for {
		page = page || pageAnswers(ctx, client, address)
		api = api || backendAnswers(ctx, client, address)
		if page && api {
			return nil
		}
		wait := time.NewTimer(time.Second)
		select {
		case <-wait.C:
			continue
		case <-ctx.Done():
			wait.Stop()
		}
		if cause := context.Cause(ctx); !errors.Is(cause, errTime) {
			return cause
		}
		var failures []error
		if !page {
			failures = append(failures, fmt.Errorf("the page did not answer 200 with the app within %s", limit))
		}
		if !api {
			failures = append(failures, fmt.Errorf("the API did not answer GetMe from a backend within %s", limit))
		}
		return errors.Join(failures...)
	}
}

var errTime = errors.New("the time is up")

func newClient(host string, connect dial) *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		// A site that sends the caller elsewhere has not
		// answered.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				_, port, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				return connect(ctx, network, net.JoinHostPort("127.0.0.1", port))
			},
			// Caddy may be replaced between two requests.
			DisableKeepAlives: true,
			// Caddy's own certificate on localhost is trusted by nothing here.
			// Every other site's certificate is checked.
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: host == "localhost" || strings.HasSuffix(host, ".localhost"), //nolint:gosec // as said above
			},
		},
	}
}

func pageAnswers(ctx context.Context, client *http.Client, address string) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/", nil)
	if err != nil {
		return false
	}
	status, body := send(client, request)
	return status == http.StatusOK && strings.Contains(body, `<div id="root">`)
}

// backendAnswers makes a GetMe with no session and no compatibility number,
// which is refused with the API's own error, whichever refusal comes first. Its
// detail is a type only a backend writes, which shows that a backend answered
// and not Caddy's page. Sending no number keeps this the same whatever the
// number is.
func backendAnswers(ctx context.Context, client *http.Client, address string) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		address+"/api/nommie.v1.UserService/GetMe", strings.NewReader("{}"))
	if err != nil {
		return false
	}
	request.Header.Set("Content-Type", "application/json")
	_, body := send(client, request)
	return strings.Contains(body, `"type":"nommie.v1.ErrorDetail"`)
}

// send gives the status and the body, or 0 for a request with no answer.
func send(client *http.Client, request *http.Request) (status int, body string) {
	response, err := client.Do(request)
	if err != nil {
		return 0, ""
	}
	text, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err := errors.Join(err, response.Body.Close()); err != nil {
		return 0, ""
	}
	return response.StatusCode, string(text)
}
