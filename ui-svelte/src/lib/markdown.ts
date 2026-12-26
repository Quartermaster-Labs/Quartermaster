import { unified } from "unified";
import remarkParse from "remark-parse";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import remarkRehype from "remark-rehype";
import rehypeKatex from "rehype-katex";
import rehypeStringify from "rehype-stringify";
import hljs from "highlight.js";
import { visit } from "unist-util-visit";
import DOMPurify from "dompurify";
import type { Element, Root } from "hast";

// Custom plugin to highlight code blocks with highlight.js
function rehypeHighlight() {
  return (tree: Root) => {
    visit(tree, "element", (node: Element) => {
      if (node.tagName === "code" && node.properties) {
        const className = node.properties.className;
        const classes = Array.isArray(className)
          ? className.filter((c): c is string => typeof c === "string")
          : [];
        const lang = classes
          .find((c) => c.startsWith("language-"))
          ?.replace("language-", "");

        const text = node.children
          .filter((child): child is { type: "text"; value: string } => child.type === "text")
          .map((child) => child.value)
          .join("");

        // Renderable fences (```mermaid, ```chart) keep their language class and
        // their raw source: `lib/diagrams.ts` turns them into an SVG/canvas after
        // the HTML lands in the DOM. Highlighting them would rewrite the text
        // into markup and there'd be no source left to render.
        if (lang === "mermaid" || lang === "chart") {
          node.properties.className = [`language-${lang}`, ...classes.filter((c) => !c.startsWith("language-"))];
          return;
        }

        if (text) {
          const language = lang && hljs.getLanguage(lang) ? lang : "plaintext";
          const highlighted = hljs.highlight(text, { language }).value;

          // Replace the text node with raw HTML
          node.properties.className = [
            "hljs",
            `language-${language}`,
            ...classes.filter((c) => !c.startsWith("language-")),
          ];
          // Use type assertion since we're modifying the tree structure
          (node.children as unknown) = [
            { type: "raw", value: highlighted },
          ];
        }
      }
    });
  };
}


// Inline citations. The chat models are told to append bracketed source numbers
// (`[1]`, `[2]`) after facts drawn from a web search; this turns those markers
// into clickable superscript chips linking to the source. Set per-render via a
// module global — rendering is synchronous and single-threaded, so no reentrancy.
// ponytail: module-global instead of threading through the shared processor.
export interface Citation {
  n: number;
  title: string;
  url: string;
  // Wiki citations set this (article id) instead of a real `url`; their chip
  // opens the in-app Help modal to the article rather than a browser tab.
  wikiId?: string;
}
let activeCitations: Citation[] = [];

function rehypeCitations() {
  return (tree: Root) => {
    if (activeCitations.length === 0) return;
    const byN = new Map(activeCitations.map((c) => [c.n, c]));
    visit(tree, "text", (node: { type: "text"; value: string }, index, parent) => {
      if (!parent || index == null) return;
      const p = parent as Element;
      // Don't rewrite inside code spans or existing links.
      if (p.type === "element" && (p.tagName === "code" || p.tagName === "a")) return;
      const value = node.value;
      if (!/\[\d+\]/.test(value)) return;

      const out: (Element | { type: "text"; value: string })[] = [];
      const re = /\[(\d+)\]/g;
      let last = 0;
      let m: RegExpExecArray | null;
      while ((m = re.exec(value))) {
        const c = byN.get(Number(m[1]));
        if (!c) continue; // not a known source — leave the literal text alone
        if (m.index > last) out.push({ type: "text", value: value.slice(last, m.index) });
        // Wiki citations have no URL — emit a chip the ChatMessage click handler
        // intercepts (data-wiki-id) to open the Help modal, not a target=_blank link.
        out.push(
          c.wikiId
            ? {
                type: "element",
                tagName: "a",
                properties: {
                  className: ["cite", "cite-wiki"],
                  href: "#",
                  "data-wiki-id": c.wikiId,
                  title: c.title,
                },
                children: [{ type: "text", value: String(c.n) }],
              }
            : {
                type: "element",
                tagName: "a",
                properties: {
                  className: ["cite"],
                  href: c.url,
                  title: c.title,
                  target: "_blank",
                  rel: "noopener noreferrer",
                },
                children: [{ type: "text", value: String(c.n) }],
              },
        );
        last = m.index + m[0].length;
      }
      if (out.length === 0) return;
      if (last < value.length) out.push({ type: "text", value: value.slice(last) });
      parent.children.splice(index, 1, ...(out as Element[]));
      return index + out.length; // skip over the nodes we just inserted
    });
  };
}

// Every ordinary link the model writes opens in a new tab. The chat IS the app:
// following a shop link in place tears down the playground (and, mid-turn, the
// SSE the answer is streaming over). Citation chips already set this themselves;
// in-app wiki chips (href="#", data-wiki-id) must NOT get it.
function rehypeExternalLinks() {
  return (tree: Root) => {
    visit(tree, "element", (node: Element) => {
      if (node.tagName !== "a" || !node.properties) return;
      const href = node.properties.href;
      if (typeof href !== "string" || !/^https?:\/\//i.test(href)) return;
      node.properties.target = "_blank";
      node.properties.rel = "noopener noreferrer";
    });
  };
}

export function escapeHtml(text: string): string {
  const htmlEntities: Record<string, string> = {
    "&": "&amp;",
    "<": "&lt;",
    ">": "&gt;",
    '"': "&quot;",
    "'": "&#39;",
  };
  return text.replace(/[&<>"']/g, (char) => htmlEntities[char]);
}

// What a model writes is not what we wrote: it has read web pages and other
// people's files on the way, and with connected machines the whole chat may come
// from another computer. Raw HTML in it is kept (tables, <details>, <sub>), and
// everything that runs, submits or covers the page is taken out here, on the
// output, because only there is it known what reaches the DOM.
const CLEAN = {
  FORBID_TAGS: ["style", "form", "button", "textarea", "select", "dialog"],
  // KaTeX's hidden MathML carries the formula's source in these.
  ADD_TAGS: ["semantics", "annotation"],
  ADD_ATTR: ["target"],
};

// An instance of our own: Mermaid puts its hooks on the shared one.
let purifier: ReturnType<typeof DOMPurify> | undefined;

function clean(html: string): string {
  if (!purifier) {
    // Without a DOM it would hand the text back as it came.
    if (typeof window === "undefined") throw new Error("no DOM to sanitize with");
    purifier = DOMPurify(window);
    purifier.addHook("uponSanitizeAttribute", (_node, data) => {
      // KaTeX sizes things with inline styles; none of those leave the text or load anything.
      if (data.attrName === "style" && /position|url|image|z-index|\\/i.test(data.attrValue)) data.keepAttr = false;
    });
  }
  return purifier.sanitize(html, CLEAN);
}

// Create the unified processor
const processor = unified()
  .use(remarkParse)
  .use(remarkGfm)
  .use(remarkMath)
  .use(remarkRehype, { allowDangerousHtml: true })
  .use(rehypeKatex)
  .use(rehypeHighlight)
  .use(rehypeCitations)
  .use(rehypeExternalLinks)
  .use(rehypeStringify, { allowDangerousHtml: true });

export function splitCompleteBlocks(text: string): { complete: string; pending: string } {
  if (!text) {
    return { complete: "", pending: "" };
  }

  const lines = text.split("\n");
  let lastCompleteBoundary = -1; // index of last line that ends a complete block
  let inFence = false;
  let fenceChar = "";
  let inMathBlock = false;

  for (let i = 0; i < lines.length; i++) {
    const trimmed = lines[i].trimEnd();

    if (inFence) {
      // Check for closing fence: same character, at least 3, no other content
      if (new RegExp(`^\\s*${fenceChar.replace(/~/g, "\\~")}{3,}\\s*$`).test(trimmed)) {
        inFence = false;
        fenceChar = "";
        lastCompleteBoundary = i;
      }
      continue;
    }

    if (inMathBlock) {
      if (trimmed === "$$" || trimmed === "\\]") {
        inMathBlock = false;
        lastCompleteBoundary = i;
      }
      continue;
    }

    // Check for opening fence
    const fenceMatch = trimmed.match(/^(\s*)(```|~~~)/);
    if (fenceMatch) {
      // Check if it's an opening fence (may have language info after)
      // A line with just ``` or ~~~ could be opening or closing, but since we're not in a fence it's opening
      fenceChar = fenceMatch[2][0]; // '`' or '~'
      inFence = true;
      continue;
    }

    // Check for opening math block
    if (trimmed === "$$" || trimmed === "\\[") {
      inMathBlock = true;
      continue;
    }

    // Outside fences/math: blank line marks a complete boundary
    if (trimmed === "") {
      lastCompleteBoundary = i;
    }
  }

  if (lastCompleteBoundary < 0) {
    return { complete: "", pending: text };
  }

  const completeLines = lines.slice(0, lastCompleteBoundary + 1);
  const pendingLines = lines.slice(lastCompleteBoundary + 1);

  return {
    complete: completeLines.join("\n"),
    pending: pendingLines.join("\n"),
  };
}

export function closePendingBlock(pending: string): string {
  return scanPending(pending).closed;
}

/**
 * Closes an unterminated fence/math block in the still-streaming tail, and says
 * whether it had to.
 *
 * `openFence` is what lets a consumer tell a code block that is FINISHED from
 * one the model is halfway through writing: the closing fence is synthetic, so
 * the source inside is a fragment. `renderStreamingMarkdown` uses it to mark
 * that block in the HTML, and `diagrams.ts` refuses to render a marked block.
 */
export function scanPending(pending: string): { closed: string; openFence: boolean } {
  if (!pending) return { closed: "", openFence: false };

  const lines = pending.split("\n");
  let inFence = false;
  let fenceStr = "";
  let inMathBlock = false;
  let mathClose = "";

  for (const line of lines) {
    const trimmed = line.trimEnd();

    if (inFence) {
      if (new RegExp(`^\\s*${fenceStr[0] === "~" ? "~~~" : "\\`\\`\\`"}\\s*$`).test(trimmed)) {
        inFence = false;
        fenceStr = "";
      }
      continue;
    }

    if (inMathBlock) {
      if (trimmed === "$$" || trimmed === "\\]") {
        inMathBlock = false;
        mathClose = "";
      }
      continue;
    }

    const fenceMatch = trimmed.match(/^(\s*)(```|~~~)/);
    if (fenceMatch) {
      fenceStr = fenceMatch[2];
      inFence = true;
      continue;
    }

    if (trimmed === "$$") {
      inMathBlock = true;
      mathClose = "$$";
      continue;
    }

    if (trimmed === "\\[") {
      inMathBlock = true;
      mathClose = "\\]";
      continue;
    }
  }

  if (inFence) return { closed: pending + "\n" + fenceStr, openFence: true };
  if (inMathBlock) return { closed: pending + "\n" + mathClose, openFence: false };
  return { closed: pending, openFence: false };
}

// Tags the last <pre> in a rendered fragment as still being written. Done on the
// HTML string rather than in the DOM because the caller ({@html}) never gets a
// handle on the element, and an unterminated fence is always the LAST block of
// the pending tail: a fence that closed has moved into the `complete` half.
export function markOpenFence(html: string): string {
  const i = html.lastIndexOf("<pre");
  if (i < 0) return html;
  return html.slice(0, i + 4) + ' data-open-fence="true"' + html.slice(i + 4);
}

export interface RenderedBlock {
  id: number;
  html: string;
}

export interface StreamingCache {
  blocks: RenderedBlock[];
  nextId: number;
  completeKey: string;
}

export function createStreamingCache(): StreamingCache {
  return { blocks: [], nextId: 0, completeKey: "" };
}

export function renderStreamingMarkdown(
  text: string,
  cache: StreamingCache,
  citations: Citation[] = [],
): { blocks: RenderedBlock[]; pendingHtml: string } {
  const { complete, pending } = splitCompleteBlocks(text);

  if (complete) {
    if (cache.completeKey !== complete) {
      if (complete.startsWith(cache.completeKey) && cache.completeKey.length > 0) {
        // Complete section grew - render only the new part as a new block
        const newPart = complete.slice(cache.completeKey.length);
        cache.blocks = [...cache.blocks, { id: cache.nextId++, html: renderMarkdown(newPart, citations) }];
      } else {
        // Complete section changed unexpectedly - re-render as single block
        cache.blocks = [{ id: cache.nextId++, html: renderMarkdown(complete, citations) }];
      }
      cache.completeKey = complete;
    }
  } else if (cache.blocks.length > 0) {
    cache.blocks = [];
    cache.completeKey = "";
  }

  let pendingHtml = "";
  if (pending) {
    const { closed, openFence } = scanPending(pending);
    pendingHtml = renderMarkdown(closed, citations);
    if (openFence) pendingHtml = markOpenFence(pendingHtml);
  }

  return { blocks: cache.blocks, pendingHtml };
}

/**
 * The last render of a message whose stream just ended.
 *
 * Not the same as `renderMarkdown(whole text)`: that returns ONE block, which
 * replaces every element the stream had already put in the DOM -- throwing away
 * the mermaid/chart/SVG cards `diagrams.ts` drew as each fence closed, only to
 * redraw them a frame later. Treating the full text as complete and appending
 * just the tail keeps the settled DOM (and its pictures) exactly where it is.
 *
 * Falls back to a single fresh block when the text is not a continuation of what
 * was streamed -- a server snapshot rewrote it, or this message never streamed
 * in this tab at all.
 */
export function finalizeStreamingMarkdown(
  text: string,
  cache: StreamingCache,
  citations: Citation[] = [],
): RenderedBlock[] {
  if (!cache.completeKey || !text.startsWith(cache.completeKey)) {
    return [{ id: -1, html: renderMarkdown(text, citations) }];
  }
  const tail = text.slice(cache.completeKey.length);
  if (tail) {
    cache.blocks = [...cache.blocks, { id: cache.nextId++, html: renderMarkdown(tail, citations) }];
  }
  cache.completeKey = text;
  return cache.blocks;
}

// Convert \[...\] to $$...$$ and \(...\) to $...$
export function normalizeLatexDelimiters(text: string): string {
  // Display math: \[...\] → $$...$$  (may span multiple lines)
  text = text.replace(/\\\[([\s\S]*?)\\\]/g, (_match, inner) => `$$${inner}$$`);
  // Inline math: \(...\) → $...$
  text = text.replace(/\\\(([\s\S]*?)\\\)/g, (_match, inner) => `$${inner}$`);
  // Escape currency-style "$" (a "$" directly before a digit, not part of a "$$"
  // display delimiter) so remark-math doesn't pair "$18,000 ... $2,250" into a
  // bogus inline-math span that swallows the text (and any **bold**) between them.
  text = text.replace(/(?<![\\$])\$(?=\d)/g, "\\$");
  return text;
}

export function renderMarkdown(content: string, citations: Citation[] = []): string {
  if (!content) {
    return "";
  }

  activeCitations = citations;
  try {
    const result = processor.processSync(normalizeLatexDelimiters(content));
    return clean(String(result));
  } catch {
    // Fallback to escaped plain text if markdown parsing fails
    return `<p>${escapeHtml(content)}</p>`;
  } finally {
    activeCitations = [];
  }
}
