// Installed into the dashboard's top frame before its own scripts run. It gives
// ui-svelte/src/lib/native.ts the same functions internal/nativewin binds on
// Windows.
(() => {
  const send = (...msg) => {
    window.webkit.messageHandlers.qm.postMessage(JSON.stringify(msg));
    return Promise.resolve();
  };

  // The page calls this on mouse-down, but the window manager takes the pointer
  // over once a drag begins and would swallow the second half of a double-click.
  // So wait until the mouse has actually moved.
  window.qmDrag = () => {
    let from = null;
    const stop = () => {
      removeEventListener("mousemove", move, true);
      removeEventListener("mouseup", stop, true);
    };
    const move = (e) => {
      if (!(e.buttons & 1)) return stop();
      from ??= e;
      if (Math.hypot(e.screenX - from.screenX, e.screenY - from.screenY) < 4) return;
      stop();
      send("drag");
    };
    addEventListener("mousemove", move, true);
    addEventListener("mouseup", stop, true);
    return Promise.resolve();
  };
  // For a tab's frame, which has seen the mouse move itself.
  window.qmDragNow = () => send("drag");
  window.qmMinimize = () => send("minimize");
  window.qmMaximize = () => send("maximize");
  window.qmClose = () => send("close");
  window.qmOpenExternal = (url) => send("open", String(url));
  window.qmCaptionColor = (r, g, b) => send("color", r, g, b);
  window.qmAppReady = () => send("ready");

  // The answer comes back as a call to qmPicked: messages only go one way.
  let picked = () => {};
  window.qmPickFolder = (title, start) =>
    new Promise((resolve) => {
      picked("");
      picked = resolve;
      send("pick", title, start);
    });
  window.qmPicked = (path) => picked(path);

  // The window's corner radius in pixels, 0 while it is maximized or tiled. The
  // cutting itself is in ui-svelte/src/index.css. Asked for on every load, sent
  // again whenever it changes.
  window.qmCorners = (radius) => {
    const root = document.documentElement;
    root.toggleAttribute("data-rounded", radius > 0);
    root.style.setProperty("--qm-corner", radius + "px");
  };
  send("corners");
})();
