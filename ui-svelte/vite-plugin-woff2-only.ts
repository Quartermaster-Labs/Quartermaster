import type { Plugin } from "vite";

/**
 * Drops the WOFF and TTF fallbacks from @font-face rules that offer WOFF2.
 *
 * KaTeX and Fontsource list two or three formats per font, and Vite emits every
 * one it sees, which then gets embedded in the Go binary. A browser takes the
 * first format it supports, and every browser able to run this app supports
 * WOFF2, so the others are never requested.
 *
 * List it AFTER tailwindcss(), which is what inlines the `@import`ed font CSS,
 * and keep `enforce: "pre"`, because Vite's own CSS plugin turns each url() into
 * an emitted file.
 */
export function woff2Only(): Plugin {
  return {
    name: "qm-woff2-only",
    enforce: "pre",
    transform(code, id) {
      if (!/\.css(\?|$)/.test(id) || !code.includes("woff2")) return;
      return {
        code: code.replace(
          /,\s*url\([^)]*\)\s*format\((["']?)(?:woff|truetype)\1\)/g,
          "",
        ),
        map: null,
      };
    },
  };
}
