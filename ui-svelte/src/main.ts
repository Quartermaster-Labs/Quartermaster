// First: it decides which machine the page's requests go to.
import "./lib/machineView";
import "./index.css";
// KaTeX's stylesheet lives here rather than in index.css because index.css is
// shared with the first-run wizard's bundle (vite.setup.config.ts), and an
// @import there dragged ~60 math font files into a window that renders no math.
import "katex/dist/katex.min.css";
import "highlight.js/styles/github-dark.css";
import App from "./App.svelte";
import { mount } from "svelte";
import { isNative, installExternalLinkHandler, signalAppReady } from "./lib/native";
import { isEmbedded } from "./lib/embed";
import { initUIScale } from "./stores/uiScale";
import { restoreTabs } from "./stores/appTabs";

// Marks a document whose first row is the app window's top row: the window itself,
// or a tab's frame in it. index.css keys the room for the window buttons off these.
// Set before mount, so the first paint is already laid out right.
if (isNative) document.documentElement.setAttribute("data-native", "");
if (isEmbedded) document.documentElement.setAttribute("data-embedded", "");

// Applied before mount for the same reason as the attribute above: a scale set
// after the first paint makes the entire app visibly jump. Also binds
// Ctrl+Plus/Minus/0, which the app window has no browser chrome to provide.
initUIScale();

// Installed at the document, outside the component tree, so it covers the
// dashboard, the playground and every modal without each of them opting in.
// Never torn down: it lives as long as the page does.
installExternalLinkHandler();

if (isNative) restoreTabs();

const app = mount(App, {
  target: document.getElementById("app")!,
});

// After mount, so it means what the native window reads it as: the bundle
// parsed, ran, and produced a component tree. Anything that throws above this
// line leaves the window blank and the signal unsent, which is exactly the case
// the window's watchdog exists to recover from.
signalAppReady();

export default app;
