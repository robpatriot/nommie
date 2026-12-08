import js from "@eslint/js";
import reactHooks from "eslint-plugin-react-hooks";
import { defineConfig, globalIgnores } from "eslint/config";
import tseslint from "typescript-eslint";
import noLiteralText from "./eslint-rules/no-literal-text.js";

export default defineConfig(
  globalIgnores(["dist", "src/gen"]),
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
    files: ["**/*.js"],
    extends: [tseslint.configs.disableTypeChecked],
  },
);
