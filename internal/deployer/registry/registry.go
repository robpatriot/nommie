// Package registry asks a registry's own API for the list of an image's tags,
// and whether it holds an image. Docker is not asked: its commands tell absent
// from unreachable only in the wording of their errors.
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

// Word is denied or unknown, the words of State.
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
// A token is asked for when the registry wants one (open).
func Tags(ctx context.Context, image Image, page int, credentials Credentials) ([]string, error) {
	base := image.scheme() + "://" + image.host
	client := newClient()
	defer client.CloseIdleConnections()
	token, a, err := open(ctx, client, image, http.MethodGet, fmt.Sprintf("%s/v2/%s/tags/list?n=%d", base, image.name, page), credentials)
	if err != nil {
		return nil, err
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
		if a, err = ask(ctx, client, http.MethodGet, next, token); err != nil {
			return nil, err
		}
	}
}

// newClient gives the client for one list or one question, whose caller closes
// its idle connections when done. They are its own, in a copy of the default
// transport: anything in the process may close those of the default one, and
// an answer with no body is lost when its connection is closed just as it
// arrives.
//
// It follows no redirect, for the reason open gives.
func newClient() *http.Client {
	return &http.Client{
		Transport:     http.DefaultTransport.(*http.Transport).Clone(),
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// open makes the first request to a registry, and gives the token that the
// next ones need, if any, and its answer.
//
// When the registry asks for a token (401 naming a Bearer realm), one is asked
// for and the request made again. With credentials the token is asked for with
// them, and otherwise anonymously, which a public image needs. The registry
// names the address, and the credentials go to it: so it is asked over https
// alone, or over http too for a registry that is itself asked over http. No
// redirect is followed, for the same reason.
func open(ctx context.Context, client *http.Client, image Image, method, address string, credentials Credentials) (token string, a answer, err error) {
	if a, err = ask(ctx, client, method, address, ""); err != nil {
		return "", answer{}, err
	}
	if challenge, ok := bearer(a.header); ok && a.status == http.StatusUnauthorized {
		if token, err = askToken(ctx, client, image, challenge, credentials); err != nil {
			return "", answer{}, err
		}
		if a, err = ask(ctx, client, method, address, token); err != nil {
			return "", answer{}, err
		}
	}
	return token, a, nil
}

// State says what a registry answered about an image.
type State string

// Only Absent says that nothing is there. A caller about to write a tag must
// not take Denied or Unknown for it.
const (
	Present State = "present"
	Absent  State = "absent"
	// Denied is a registry, or the address that gives its tokens, that
	// refused the caller.
	Denied State = "denied"
	// Unknown is anything else: no connection, a limit on requests, a fault
	// of the registry.
	Unknown State = "unknown"
)

// Held is what a registry answered about an image. Digest is the manifest's,
// of one that is Present.
type Held struct {
	State  State
	Digest string
}

func (h Held) String() string {
	if h.State == Present {
		return string(Present) + " " + h.Digest
	}
	return string(h.State)
}

// manifests are every type of manifest, so that the registry answers with
// what it holds and does not convert it.
const manifests = "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, " +
	"application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json"

// ParseReference reads <registry>/<name>:<tag>. A digest is not a tag.
func ParseReference(s string) (image Image, tag string, ok bool) {
	i := strings.LastIndex(s, ":")
	if i < 0 || strings.Contains(s, "@") {
		return Image{}, "", false
	}
	image, ok = ParseImage(s[:i])
	return image, s[i+1:], ok && tagForm.MatchString(s[i+1:])
}

// Ask asks whether the registry holds an image under a tag. A token is asked
// for when the registry wants one (open).
func Ask(ctx context.Context, image Image, tag string, credentials Credentials) Held {
	client := newClient()
	defer client.CloseIdleConnections()
	_, a, err := open(ctx, client, image, http.MethodHead,
		fmt.Sprintf("%s://%s/v2/%s/manifests/%s", image.scheme(), image.host, image.name, tag), credentials)
	if refused := (*Error)(nil); errors.As(err, &refused) && refused.Denied {
		return Held{State: Denied}
	}
	if err != nil {
		return Held{State: Unknown}
	}
	digest := a.header.Get("Docker-Content-Digest")
	switch {
	case a.status == http.StatusOK && digest != "":
		return Held{Present, digest}
	case a.status == http.StatusNotFound:
		return Held{State: Absent}
	case a.status == http.StatusUnauthorized, a.status == http.StatusForbidden:
		return Held{State: Denied}
	}
	return Held{State: Unknown}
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

func ask(ctx context.Context, client *http.Client, method, address, token string) (answer, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return answer{}, unknown("the registry cannot be asked: %v", err)
	}
	if method == http.MethodHead {
		request.Header.Set("Accept", manifests)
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
