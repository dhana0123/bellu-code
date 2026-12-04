// @ts-check
import { defineConfig } from "astro/config"
import starlight from "@astrojs/starlight"
import solidJs from "@astrojs/solid-js"
import vercel from "@astrojs/vercel"
import theme from "toolbeam-docs-theme"
import config from "./config.mjs"
import { rehypeHeadingIds, unified } from "@astrojs/markdown-remark"
import rehypeAutolinkHeadings from "rehype-autolink-headings"
import { copyFileSync, existsSync } from "fs"
import { execFileSync } from "child_process"
import { setFlagsFromString } from "v8"

// Node 24+ can deadlock in process.exit() when a background V8 compile job waits for a GC the exiting main thread
// never runs, so `astro build` prints "Complete!" and never exits (https://github.com/nodejs/node/issues/64274).
setFlagsFromString("--no-maglev")
setFlagsFromString("--no-concurrent-sparkplug")

// The Vercel adapter writes the static site to .vercel/output/static.
const OUT = "./.vercel/output/static"

// https://astro.build/config
export default defineConfig({
  site: config.url,
  output: "server",
  // Docs are served from the root of docs.belluai.com. Pages prerender at build time (Starlight routes are
  // prerendered by default); toolbeam-docs-theme passes its options to components through globalThis, which only
  // works when pages prerender in the same Node process as the config. The Vercel adapter prerenders in Node.
  adapter: vercel(),
  devToolbar: {
    enabled: false,
  },
  server: {
    host: "0.0.0.0",
  },
  markdown: {
    processor: unified({
      rehypePlugins: [rehypeHeadingIds, [rehypeAutolinkHeadings, { behavior: "wrap" }]],
    }),
  },
  build: {},
  integrations: [
    configSchema(),
    solidJs(),
    starlight({
      title: "Bellu Code",
      defaultLocale: "root",
      locales: {
        root: {
          label: "English",
          lang: "en",
          dir: "ltr",
        },
        ar: {
          label: "العربية",
          lang: "ar",
          dir: "rtl",
        },
        bs: {
          label: "Bosanski",
          lang: "bs-BA",
          dir: "ltr",
        },
        da: {
          label: "Dansk",
          lang: "da-DK",
          dir: "ltr",
        },
        de: {
          label: "Deutsch",
          lang: "de-DE",
          dir: "ltr",
        },
        es: {
          label: "Espa\u00f1ol",
          lang: "es-ES",
          dir: "ltr",
        },
        fr: {
          label: "Fran\u00e7ais",
          lang: "fr-FR",
          dir: "ltr",
        },
        it: {
          label: "Italiano",
          lang: "it-IT",
          dir: "ltr",
        },
        ja: {
          label: "日本語",
          lang: "ja-JP",
          dir: "ltr",
        },
        ko: {
          label: "한국어",
          lang: "ko-KR",
          dir: "ltr",
        },
        nb: {
          label: "Norsk Bokm\u00e5l",
          lang: "nb-NO",
          dir: "ltr",
        },
        pl: {
          label: "Polski",
          lang: "pl-PL",
          dir: "ltr",
        },
        "pt-br": {
          label: "Portugu\u00eas (Brasil)",
          lang: "pt-BR",
          dir: "ltr",
        },
        ru: {
          label: "Русский",
          lang: "ru-RU",
          dir: "ltr",
        },
        th: {
          label: "ไทย",
          lang: "th-TH",
          dir: "ltr",
        },
        tr: {
          label: "T\u00fcrk\u00e7e",
          lang: "tr-TR",
          dir: "ltr",
        },
        "zh-cn": {
          label: "简体中文",
          lang: "zh-CN",
          dir: "ltr",
        },
        "zh-tw": {
          label: "繁體中文",
          lang: "zh-TW",
          dir: "ltr",
        },
      },
      favicon: "/favicon-bellu.svg",
      head: [
        {
          tag: "link",
          attrs: {
            rel: "icon",
            type: "image/svg+xml",
            href: "/favicon-bellu.svg",
          },
        },
      ],
      lastUpdated: true,
      expressiveCode: {
        themes: ["github-light", "github-dark"],
        styleOverrides: {
          borderRadius: "0px",
          borderWidth: "1px",
          borderColor: "var(--line)",
          codeFontFamily: "var(--sl-font-mono)",
          frames: { frameBoxShadowCssValue: "none" },
        },
      },
      social: [
        { icon: "github", label: "GitHub", href: config.github },
      ],
      editLink: {
        baseUrl: `${config.github}/edit/dev/packages/web/`,
      },
      markdown: {
        headingLinks: false,
      },
      customCss: ["./src/styles/custom.css"],
      logo: {
        light: "./src/assets/logo-light.svg",
        dark: "./src/assets/logo-dark.svg",
        replacesTitle: true,
      },
      sidebar: [
        {
          label: "Get started",
          items: [{ label: "Intro", slug: "" }, "install", "troubleshooting"],
        },
        {
          label: "Use",
          items: ["tui", "cli", "desktop-web", "agents", "tools", "commands"],
        },
        {
          label: "Configure",
          items: ["config", "providers", "permissions", "mcp-servers", "lsp", "skills", "rules"],
        },
        {
          label: "Security",
          items: [
            "security/overview",
            "security/bellud",
            "security/sources",
            "security/findings",
            "security/knowledge-graph",
            "security/seek",
          ],
        },

        {
          label: "bellu-scan",
          items: [
            "bellu-scan/overview",
            "bellu-scan/install",
            "bellu-scan/pre-commit",
            "bellu-scan/ci",
            "bellu-scan/cli",
            "bellu-scan/configuration",
            "bellu-scan/output-formats",
            "bellu-scan/images",
            "bellu-scan/exit-codes",
            "bellu-scan/vulnerability-data",
            "bellu-scan/privacy-network",
            "bellu-scan/bellud-integration",
            "bellu-scan/rule-authoring",
            {
              label: "Engines",
              items: [
                "bellu-scan/engines/secrets",
                "bellu-scan/engines/sbom",
                "bellu-scan/engines/vuln",
                "bellu-scan/engines/iac",
                "bellu-scan/engines/code",
                "bellu-scan/engines/crypto",
                "bellu-scan/engines/ai",
                "bellu-scan/engines/license",
              ],
            },
            { label: "Rule catalogue", items: [{ autogenerate: { directory: "bellu-scan/rules" } }] },
            "bellu-scan/clean-room",
            "bellu-scan/roadmap",
            // One frozen copy of the section for each release (Req 41.21); see script/bellu-scan-docs-versions.mjs.
            ...(existsSync(new URL("./src/content/docs/bellu-scan-versions", import.meta.url))
              ? [{ label: "Versions", collapsed: true, items: [{ autogenerate: { directory: "bellu-scan-versions" } }] }]
              : []),
          ],
        },
        {
          label: "Develop",
          items: ["server", "sdk", "plugins"],
        },
      ],
      components: {
        PageFrame: "./src/components/PageFrame.astro",
        Head: "./src/components/Head.astro",
        Header: "./src/components/Header.astro",
        Footer: "./src/components/Footer.astro",
        FallbackContentNotice: "./src/components/FallbackContentNotice.astro",
        LanguageSelect: "./src/components/LanguageSelect.astro",
        SiteTitle: "./src/components/SiteTitle.astro",
      },
      plugins: [
        theme({
          headerLinks: config.headerLinks,
        }),
      ],
    }),
  ],
})

function configSchema() {
  return {
    name: "configSchema",
    hooks: {
      "astro:build:done": async () => {
        execFileSync("bun", ["../schema/script/config-schema.ts", OUT + "/config.json"], { stdio: "inherit" })
        // The V1 TUI schema is frozen in services/site since packages/bellucode lives on the v1 branch.
        copyFileSync("../../services/site/public/tui.json", OUT + "/tui.json")
      },
    },
  }
}
