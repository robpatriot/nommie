import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

// Testing Library unmounts between tests on its own only when the test
// functions are globals, and they are not here.
afterEach(cleanup);
