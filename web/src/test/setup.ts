import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";
import { FakeResizeObserver, resetObservedSize } from "./resizeObserver";

// Testing Library unmounts between tests on its own only when the test
// functions are globals, and they are not here.
afterEach(cleanup);

globalThis.ResizeObserver = FakeResizeObserver;
afterEach(resetObservedSize);
