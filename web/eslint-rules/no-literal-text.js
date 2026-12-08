/**
 * Refuses text written directly in a component, and text given directly to
 * an attribute a person reads or hears: every word on screen comes from the
 * message files, so that every locale has it. A string with no letters, such
 * as a separator, is allowed. Text put together in code and then shown is
 * not seen here, and is left to review.
 */

/** Attributes whose value a person reads, or hears from a screen reader. */
const TEXT_ATTRIBUTES = new Set([
  "alt",
  "title",
  "placeholder",
  "label",
  "aria-label",
  "aria-description",
  "aria-placeholder",
  "aria-roledescription",
  "aria-valuetext",
  "aria-braillelabel",
  "aria-brailleroledescription",
]);

const LETTER = /\p{L}/u;

/** @param {string} text */
const hasLetters = (text) => LETTER.test(text);

/**
 * Whether an expression is text written in the code: a string, or a
 * template whose fixed parts hold letters.
 * @param {import("estree").Node} node
 */
function isLiteralText(node) {
  if (node.type === "Literal") {
    return typeof node.value === "string" && hasLetters(node.value);
  }
  if (node.type === "TemplateLiteral") {
    return node.quasis.some((quasi) => hasLetters(quasi.value.cooked ?? ""));
  }
  return false;
}

/** @type {import("eslint").Rule.RuleModule} */
export default {
  meta: {
    type: "problem",
    docs: {
      description:
        "Require text shown to a person to come from the message files",
    },
    schema: [],
    messages: {
      text: "Text shown to a person must come from the message files.",
      attribute:
        "The `{{name}}` attribute is read by a person: take its text from the message files.",
    },
  },
  create(context) {
    return {
      /** @param {any} node */
      JSXText(node) {
        if (hasLetters(node.value)) {
          context.report({ node, messageId: "text" });
        }
      },
      /** @param {any} node */
      JSXExpressionContainer(node) {
        const parent = node.parent?.type;
        if (
          (parent === "JSXElement" || parent === "JSXFragment") &&
          isLiteralText(node.expression)
        ) {
          context.report({ node, messageId: "text" });
        }
      },
      /** @param {any} node */
      JSXAttribute(node) {
        const name =
          node.name.type === "JSXIdentifier" ? node.name.name : undefined;
        if (!name || !TEXT_ATTRIBUTES.has(name) || !node.value) {
          return;
        }
        const value =
          node.value.type === "JSXExpressionContainer"
            ? node.value.expression
            : node.value;
        if (isLiteralText(value)) {
          context.report({ node, messageId: "attribute", data: { name } });
        }
      },
    };
  },
};
