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

  it("answers null for a 404 answer whose body carries an id", async () => {
    stubFetch(page(ID), 404);
    expect(await readPublishedBuild()).toBeNull();
  });

  it("answers null, and does not reject, when the fetch rejects", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.reject(new TypeError("Failed to fetch"))),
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

  it.each([
    ["no such element", `<head><meta name="viewport" content="${ID}"></head>`],
    ["11 characters", `<meta name="nommie-build" content="0123456789a">`],
    ["an id with a suffix", `<meta name="nommie-build" content="${ID}x">`],
  ])("returns null for %s", (_name, text) => {
    expect(buildIdOf(text)).toBeNull();
  });
});
