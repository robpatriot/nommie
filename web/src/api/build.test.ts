import { afterEach, describe, expect, it, vi } from "vitest";
import { BUILD_HEADER, buildIdOf, readPublishedBuild } from "./build";

const ID = "0123456789ab";

function page(id: string | null): string {
  const meta = id === null ? "" : `<meta name="nommie-build" content="${id}">`;
  return `<!doctype html><html><head>${meta}</head></html>`;
}

function stubFetch(body: string, status: number) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(body, { status })),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

describe("readPublishedBuild", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("fetches the root path without the cache", async () => {
    const fetchMock = stubFetch(page(ID), 200);
    await readPublishedBuild();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      unknown,
      RequestInit | undefined,
    ];
    expect(url).toBe("/");
    expect(init?.cache).toBe("no-store");
  });

  it("answers the id of a good page", async () => {
    stubFetch(page(ID), 200);
    expect(await readPublishedBuild()).toBe(ID);
  });

  it.each([404, 500, 503, 301])(
    "answers null for a %i answer whose body carries an id",
    async (status) => {
      stubFetch(page(ID), status);
      expect(await readPublishedBuild()).toBeNull();
    },
  );

  it("answers null for a good page with no id", async () => {
    stubFetch(page(null), 200);
    expect(await readPublishedBuild()).toBeNull();
  });

  it("answers null for a good page whose id is empty", async () => {
    stubFetch(page(""), 200);
    expect(await readPublishedBuild()).toBeNull();
  });

  it("answers null, and does not reject, when the fetch rejects", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.reject(new TypeError("Failed to fetch"))),
    );
    await expect(readPublishedBuild()).resolves.toBeNull();
  });

  it("answers null, and does not reject, when reading the body fails", async () => {
    const response = new Response(page(ID), { status: 200 });
    vi.spyOn(response, "text").mockRejectedValue(new TypeError("body failed"));
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(response)),
    );
    await expect(readPublishedBuild()).resolves.toBeNull();
  });
});

describe("the header's name", () => {
  it("is the one the specification gives", () => {
    expect(BUILD_HEADER).toBe("X-Nommie-Build");
  });
});

describe("buildIdOf", () => {
  it.each([
    ["name first, double quotes", `<meta name="nommie-build" content="${ID}">`],
    [
      "content first, double quotes",
      `<meta content="${ID}" name="nommie-build">`,
    ],
    ["name first, single quotes", `<meta name='nommie-build' content='${ID}'>`],
    [
      "content first, single quotes",
      `<meta content='${ID}' name='nommie-build' />`,
    ],
    ["self-closed", `<meta name="nommie-build" content="${ID}" />`],
  ])("reads the id: %s", (_name, tag) => {
    expect(
      buildIdOf(
        `<!doctype html><html><head><title>x</title>${tag}</head></html>`,
      ),
    ).toBe(ID);
  });

  it("reads the id of the right element among other meta elements", () => {
    const html = `<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="nommie-build" content="${ID}"></head>`;
    expect(buildIdOf(html)).toBe(ID);
  });

  it("reads an id of all digits and of all letters a to f", () => {
    for (const id of ["000000000000", "abcdefabcdef", "123456789012"]) {
      expect(buildIdOf(`<meta name="nommie-build" content="${id}">`)).toBe(id);
    }
  });

  it.each([
    ["no such element", `<head><meta name="viewport" content="${ID}"></head>`],
    ["an empty content", `<meta name="nommie-build" content="">`],
    ["no content", `<meta name="nommie-build">`],
    ["11 characters", `<meta name="nommie-build" content="0123456789a">`],
    ["13 characters", `<meta name="nommie-build" content="0123456789abc">`],
    [
      "an upper-case letter",
      `<meta name="nommie-build" content="0123456789aB">`,
    ],
    ["a letter after f", `<meta name="nommie-build" content="0123456789ag">`],
    ["a space", `<meta name="nommie-build" content="0123456789a ">`],
    ["a dash", `<meta name="nommie-build" content="0123456789a-">`],
    ["an id with a prefix", `<meta name="nommie-build" content="x${ID}">`],
    ["an id with a suffix", `<meta name="nommie-build" content="${ID}x">`],
    ["an empty string", ""],
    ["a JSON body", `{"error":"not found","build":"${ID}"}`],
    ["plain text", `nommie-build ${ID}`],
  ])("returns null for %s", (_name, text) => {
    expect(buildIdOf(text)).toBeNull();
  });
});
