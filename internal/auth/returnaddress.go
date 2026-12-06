package auth

import (
	"net/url"
	"strings"
)

// maxReturnAddress bounds a return address, which travels in a cookie.
const maxReturnAddress = 2000

// ReturnAddress returns where to send the browser after sign-in, given the
// address a request asked for (D-10). Only a path on this site is accepted:
// it is returned in a normal form, with its query and fragment. Anything
// else gives "/", so that a crafted link cannot send a person who has just
// signed in to another site. A path under /api/ is not a page and gives "/"
// too, as does a path with a "." or ".." segment.
func ReturnAddress(requested string) string {
	const home = "/"
	if requested == "" || len(requested) > maxReturnAddress {
		return home
	}
	// Browsers read a backslash as a slash and drop tabs and line breaks, so
	// "/\host" and "/<tab>/host" would both leave the site.
	for _, r := range requested {
		if r == '\\' || r < 0x20 || r == 0x7f {
			return home
		}
	}
	u, err := url.Parse(requested)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" {
		return home
	}
	address := u.String()
	if !strings.HasPrefix(address, "/") || strings.HasPrefix(address, "//") {
		return home
	}
	// A browser resolves "." and ".." segments, written plainly or encoded,
	// so a path that holds one is not the path the browser would ask for.
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." {
			return home
		}
	}
	if u.Path == "/api" || strings.HasPrefix(u.Path, "/api/") {
		return home
	}
	return address
}
