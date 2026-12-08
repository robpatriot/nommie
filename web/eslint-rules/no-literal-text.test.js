import { RuleTester } from "eslint";
import tseslint from "typescript-eslint";
import { describe, it } from "vitest";
import rule from "./no-literal-text.js";

RuleTester.describe = describe;
RuleTester.it = it;
RuleTester.itOnly = it.only;

const tester = new RuleTester({
  languageOptions: {
    parser: tseslint.parser,
    parserOptions: { ecmaFeatures: { jsx: true } },
  },
});

tester.run("no-literal-text", rule, {
  valid: [
    "<p>{t('home.welcome')}</p>",
    "<p>{count}</p>",
    "<p> · </p>",
    "<p>{' — '}</p>",
    "<p>{`${a} / ${b}`}</p>",
    "<input aria-label={t('search.label')} />",
    "<a href='/api/auth/sign-in'>{t('signIn.button')}</a>",
    "<div className='hand' data-testid='hand' />",
    "<span title={name} />",
    "<img alt='' />",
    "<input aria-hidden />",
    // Text built in code is not seen.
    "<p>{ok ? 'Yes' : 'No'}</p>",
    // A string outside an element is not shown by being written there.
    "const id = 'trace';",
  ],
  invalid: [
    { code: "<p>Sign in</p>", errors: [{ messageId: "text" }] },
    { code: "<p>Größe</p>", errors: [{ messageId: "text" }] },
    { code: "<><b>a</b></>", errors: [{ messageId: "text" }] },
    { code: "<p>{'Sign in'}</p>", errors: [{ messageId: "text" }] },
    { code: "<p>{`Hello ${name}`}</p>", errors: [{ messageId: "text" }] },
    { code: "<>{'Sign in'}</>", errors: [{ messageId: "text" }] },
    {
      code: "<button aria-label='Close' />",
      errors: [{ messageId: "attribute", data: { name: "aria-label" } }],
    },
    {
      code: "<img alt={'A card'} />",
      errors: [{ messageId: "attribute", data: { name: "alt" } }],
    },
    {
      code: "<input placeholder={`Name`} />",
      errors: [{ messageId: "attribute", data: { name: "placeholder" } }],
    },
    {
      code: "<abbr title='Trace id' />",
      errors: [{ messageId: "attribute", data: { name: "title" } }],
    },
  ],
});
