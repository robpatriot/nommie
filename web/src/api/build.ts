import { browserClock, type Clock } from "../live/clock";
import { limited } from "./limited";

/**
 * The header every call carries the page's build id in, when it has one.
 * The server only logs it, so that the builds still in use can be counted.
 */
export const BUILD_HEADER = "X-Nommie-Build";

const META = /<meta\b[^>]*>/gi;
const NAMED = /\sname\s*=\s*(["'])nommie-build\1/i;
const CONTENT = /\scontent\s*=\s*(["'])(.*?)\1/i;
const ID = /^[0-9a-f]{12}$/;

/**
 * The build id a page carries in its `nommie-build` element: 12 lower-case
 * hex characters. Null when it carries none, or anything else: a page from
 * the development server has the element with its content empty.
 */
export function buildIdOf(html: string): string | null {
  for (const tag of html.matchAll(META)) {
    if (!NAMED.test(tag[0])) continue;
    const content = CONTENT.exec(tag[0])?.[2];
    return content !== undefined && ID.test(content) ? content : null;
  }
  return null;
}

/**
 * The build id of the page now published, read from the page itself, which
 * is served uncached: the id of exactly the page a reload would load. Null
 * when no id could be learned: no answer in time, an answer that is not a
 * success, or a page that carries no id. It never rejects.
 */
export async function readPublishedBuild(
  clock: Clock = browserClock,
): Promise<string | null> {
  try {
    return await limited(clock, async (signal) => {
      const response = await fetch("/", { cache: "no-store", signal });
      if (!response.ok) return null;
      return buildIdOf(await response.text());
    });
  } catch {
    return null;
  }
}
