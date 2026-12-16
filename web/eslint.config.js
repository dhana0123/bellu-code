import tseslint from "typescript-eslint";

// Every network access goes through @bellucode/client, so the rest of the
// web code may not touch fetch, EventSource, WebSocket or write /api URLs.
const restrictedGlobals = ["fetch", "EventSource", "WebSocket"].map((name) => ({
  name,
  message: "Use @bellucode/client instead of calling the network directly.",
}));

const apiMessage = "Use @bellucode/client instead of writing /api URLs.";
const restrictedSyntax = [
  { selector: "Literal[value=/^\\/api(\\/|$|\\?)/]", message: apiMessage },
  { selector: "TemplateElement[value.raw=/^\\/api(\\/|$|\\?)/]", message: apiMessage },
];

export default tseslint.config(
  { ignores: ["**/dist/**", "**/node_modules/**", "**/gen/**"] },
  ...tseslint.configs.recommended,
  {
    files: ["**/*.{ts,tsx,js}"],
    rules: {
      "no-restricted-globals": ["error", ...restrictedGlobals],
      "no-restricted-syntax": ["error", ...restrictedSyntax],
    },
  },
  {
    // The dev proxy in the Vite config forwards /api to `bellu serve`.
    files: ["**/vite.config.ts"],
    rules: { "no-restricted-syntax": "off" },
  },
  {
    // The client package owns all network access.
    files: ["packages/client/**"],
    rules: {
      "no-restricted-globals": "off",
      "no-restricted-syntax": "off",
    },
  },
);
