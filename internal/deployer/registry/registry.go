// Package registry reads the list of an image's tags from a registry's own
// API. Docker is not asked.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Credentials are asked for a token with, when both are set.
type Credentials struct{ User, Password string }

// Error is a list that could not be read. Denied says that the registry, or
// the address that gives its tokens, refused the caller; anything else, such
// as no connection or an answer that is not a list, is not known to be a
// refusal.
type Error struct {
	Denied bool
	What   string
}

func (e *Error) Error() string { return e.What }

// Word is denied or unknown, as deploy/scripts/ask-registry says it.
func (e *Error) Word() string {
	if e.Denied {
		return "denied"
	}
	return "unknown"
}

func denied(format string, args ...any) error {
	return &Error{Denied: true, What: fmt.Sprintf(format, args...)}
}

func unknown(format string, args ...any) error {
	return &Error{What: fmt.Sprintf(format, args...)}
}

// Image is an image in a registry, without a tag.
type Image struct{ host, name string }

// ParseImage reads <registry>/<name>.
func ParseImage(s string) (Image, bool) {
	host, name, ok := strings.Cut(s, "/")
	return Image{host, name}, ok && host != "" && name != "" && !strings.Contains(name, ":")
}

// scheme is http for a registry on this machine, and https for every other.
func (i Image) scheme() string {
	host, _, _ := strings.Cut(i.host, ":")
	if host == "localhost" || host == "127.0.0.1" {
		return "http"
	}
	return "https"
}

const maxPages = 1000

var (
	tagForm   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	nextLink  = regexp.MustCompile(`<([^>]*)>[^<]*rel="?next\b`)
	parameter = regexp.MustCompile(`[ ,]([a-z]+)="([^"]*)"`)
)

// Tags reads every tag the registry lists for the image, page tags at a time,
// following its Link header until there is no next page.
//
// A list is whole or absent: from part of a list the highest version would be
// an older one. When any request fails, a later page included, there is no
// list, and the error is an *Error.
//
// When the registry asks for a token (401 naming a Bearer realm), one is asked
// for by the rules of deploy/scripts/ask-registry. The registry names the
// address, and the credentials go to it: so it is asked over https alone, or
// over http for a registry that is itself asked over http. No redirect is
// followed, for the same reason.
func Tags(ctx context.Context, image Image, page int, credentials Credentials) ([]string, error) {
	client := &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	base := image.scheme() + "://" + image.host
	address := fmt.Sprintf("%s/v2/%s/tags/list?n=%d", base, image.name, page)

	token := ""
	a, err := get(ctx, client, address, token)
	if err != nil {
		return nil, err
	}
	if challenge, ok := bearer(a.header); ok && a.status == http.StatusUnauthorized {
		if token, err = askToken(ctx, client, image, challenge, credentials); err != nil {
			return nil, err
		}
		if a, err = get(ctx, client, address, token); err != nil {
			return nil, err
		}
	}

	var tags []string
	for n := 1; ; n++ {
		switch a.status {
		case http.StatusOK:
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, denied("the registry answered %d for page %d", a.status, n)
		default:
			return nil, unknown("the registry answered %d for page %d", a.status, n)
		}
		listed, ok := readTags(a.body)
		if !ok {
			return nil, unknown("page %d is not a list of tags", n)
		}
		tags = append(tags, listed...)

		// Link: </v2/<name>/tags/list?n=100&last=x>; rel="next"
		m := nextLink.FindStringSubmatch(a.header.Get("Link"))
		if m == nil {
			return tags, nil
		}
		if n == maxPages {
			return nil, unknown("the registry listed more than %d pages", maxPages)
		}
		next := m[1]
		if strings.HasPrefix(next, "/") {
			next = base + next
		} else if !strings.HasPrefix(next, base+"/") {
			return nil, unknown("the next page is at another address: %s", next)
		}
		if a, err = get(ctx, client, next, token); err != nil {
			return nil, err
		}
	}
}

// readTags reads the tags of one page: an array of strings, or null for an
// image with none.
func readTags(body []byte) ([]string, bool) {
	var page struct {
		Tags json.RawMessage `json:"tags"`
	}
	if err := json.Unmarshal(body, &page); err != nil || page.Tags == nil {
		return nil, false
	}
	var tags []string
	if err := json.Unmarshal(page.Tags, &tags); err != nil {
		return nil, false
	}
	for _, tag := range tags {
		if !tagForm.MatchString(tag) {
			return nil, false
		}
	}
	return tags, true
}

// bearer reads the parameters of a challenge that asks for a Bearer token.
func bearer(h http.Header) (map[string]string, bool) {
	values := h.Values("WWW-Authenticate")
	if len(values) == 0 {
		return nil, false
	}
	scheme, rest, ok := strings.Cut(values[len(values)-1], " ")
	if !ok || !strings.EqualFold(scheme, "bearer") {
		return nil, false
	}
	out := map[string]string{}
	for _, m := range parameter.FindAllStringSubmatch(" "+rest, -1) {
		out[m[1]] = m[2]
	}
	return out, true
}

func askToken(ctx context.Context, client *http.Client, image Image, challenge map[string]string, credentials Credentials) (string, error) {
	if challenge["realm"] == "" {
		return "", denied("the registry asked for a token and named no address for one")
	}
	address, err := url.Parse(challenge["realm"])
	if err != nil || address.Scheme != "https" && address.Scheme != image.scheme() {
		return "", unknown("the address that gives tokens is not one to ask over %s", image.scheme())
	}
	scope := challenge["scope"]
	if scope == "" {
		scope = "repository:" + image.name + ":pull"
	}
	query := address.Query()
	query.Set("scope", scope)
	if challenge["service"] != "" {
		query.Set("service", challenge["service"])
	}
	address.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return "", unknown("the address that gives tokens cannot be asked: %v", err)
	}
	if credentials.User != "" && credentials.Password != "" {
		request.SetBasicAuth(credentials.User, credentials.Password)
	}
	a, err := do(client, request)
	if err != nil {
		return "", unknown("the address that gives tokens did not answer: %v", err)
	}
	switch a.status {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", denied("the address that gives tokens answered %d", a.status)
	default:
		return "", unknown("the address that gives tokens answered %d", a.status)
	}
	var given struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	// What was answered may hold a token, so it is not quoted.
	if err := json.Unmarshal(a.body, &given); err != nil || given.Token == "" && given.AccessToken == "" {
		return "", unknown("the address that gives tokens answered with no token")
	}
	if given.Token != "" {
		return given.Token, nil
	}
	return given.AccessToken, nil
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

func get(ctx context.Context, client *http.Client, address, token string) (answer, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return answer{}, unknown("the registry cannot be asked: %v", err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	a, err := do(client, request)
	if err != nil {
		return answer{}, unknown("the registry did not answer: %v", err)
	}
	return a, nil
}

func do(client *http.Client, request *http.Request) (answer, error) {
	response, err := client.Do(request)
	if err != nil {
		return answer{}, err
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		return answer{}, fmt.Errorf("reading the answer: %w", err)
	}
	return answer{response.StatusCode, response.Header, body}, nil
}
