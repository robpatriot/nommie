import js from "@eslint/js";
import reactHooks from "eslint-plugin-react-hooks";
import { defineConfig, globalIgnores } from "eslint/config";
import tseslint from "typescript-eslint";
import noLiteralText from "./eslint-rules/no-literal-text.js";

export default defineConfig(
  globalIgnores(["dist", "src/gen", "test-results"]),
  js.configs.recommended,
  tseslint.configs.strictTypeChecked,
  reactHooks.configs.flat.recommended,
  {
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
  },
  {
    // Rules kept in this repository.
    files: ["**/*.tsx"],
    plugins: { nommie: { rules: { "no-literal-text": noLiteralText } } },
    rules: { "nommie/no-literal-text": "error" },
  },
  {
    // Development-only tools reach the app only through main.tsx's dynamic
    // import, which a production build drops. This rule sees static imports
    // only; scripts/check-prod-build checks the build itself.
    files: ["src/**"],
    ignores: ["src/dev/**"],
    rules: {
      "no-restricted-imports": [
        "error",
        {
          patterns: [
            {
              regex: "^\\.{1,2}/(.*/)?dev/",
              message:
                "Development-only tools must not be imported by the app.",
            },
          ],
        },
      ],
    },
  },
  {
    // Development tools are not translated: their words stay out of the
    // messages, and so out of the production build.
    files: ["src/dev/**"],
    rules: { "nommie/no-literal-text": "off" },
  },
  {
    files: ["**/*.js"],
    extends: [tseslint.configs.disableTypeChecked],
  },
);
