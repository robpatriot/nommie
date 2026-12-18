import { createHash } from "node:crypto";

// Read by the production build and by scripts/check-prod-build, which Node
// runs as it is: the file keeps to TypeScript that Node can strip, and
// imports nothing of the app's.

const META = /<meta\b[^>]*>/gi;
const NAMED = /\sname\s*=\s*(["'])nommie-build\1/i;
const EMPTY_CONTENT = /\scontent\s*=\s*(["'])\1/i;

/**
 * The page with its build id written into its `nommie-build` element. The
 * id is the first 12 hex characters of the SHA-256 of the page as given,
 * with that element's content empty. The page names each of its files by a
 * hash of their contents, so the id changes exactly when some file of the
 * page does. Throws when the page has no such element with empty content,
 * so that no page is published without an id.
 */
export function stampBuildId(html: string): string {
  const id = createHash("sha256")
    .update(html, "utf8")
    .digest("hex")
    .slice(0, 12);
  for (const tag of html.matchAll(META)) {
    if (!NAMED.test(tag[0])) continue;
    const content = EMPTY_CONTENT.exec(tag[0]);
    if (!content) break;
    // Between the two quotes of the empty value.
    const at = tag.index + content.index + content[0].length - 1;
    return html.slice(0, at) + id + html.slice(at);
  }
  throw new Error(
    'The page has no <meta name="nommie-build" content=""> to write its build id into',
  );
}
