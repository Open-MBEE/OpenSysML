// Loaded by the architecture page, which names the one Mermaid release mkdocs.yml pins on this
// script's element (scripts/mkdocs_self_model.py writes it).
//
// The theme initializes Mermaid with its own settings, which resets the limits. This gives every
// initialization the ceilings OpenSysML's HTML documents draw under (MermaidTextCeiling and
// MermaidEdgeCeiling in internal/ir/view/mermaid.go), and has each diagram drawn at its own
// size rather than shrunk to the page width (stylesheets/diagrams.css scrolls it).
//
// Instant navigation runs this script again on every visit to the page. The release is requested
// on the first run only, and the theme is handed one drawer that outlives the visits, so a return
// visit draws under the same settings.
//
// A release that fails its integrity check is never replaced by another: the page says so on
// every visit and the drawer draws nothing, so the theme fetches no Mermaid itself.
(() => {
  if (window.mermaidPinned) return window.mermaidPinned(document.currentScript);
  const ownSize = { useMaxWidth: false };
  const limits = { maxTextSize: 1000000, maxEdges: 10000 };
  let page = document.currentScript;
  let refusal;
  let arrived;
  const library = new Promise((resolve) => (arrived = resolve));
  const drawer = {
    initialize: (config) => {
      const settings = {
        ...config,
        ...limits,
        flowchart: { ...config?.flowchart, ...ownSize },
        state: { ...config?.state, ...ownSize },
        sequence: { ...config?.sequence, ...ownSize },
      };
      library.then((loaded) => loaded?.initialize(settings));
    },
    render: (...diagram) =>
      library.then((loaded) => (loaded ? loaded.render(...diagram) : Promise.reject(new Error(refusal)))),
  };
  Object.defineProperty(window, "mermaid", { configurable: true, get: () => drawer, set: arrived });
  const report = () => {
    const notice = document.createElement("div");
    notice.className = "admonition failure";
    notice.setAttribute("role", "alert");
    notice.append(Object.assign(document.createElement("p"), { textContent: refusal }));
    page.after(notice);
  };
  window.mermaidPinned = (visited) => {
    page = visited;
    if (refusal) report();
  };
  const release = document.createElement("script");
  release.src = page.dataset.release;
  release.integrity = page.dataset.integrity;
  release.crossOrigin = "anonymous";
  release.onerror = () => {
    refusal = `The diagrams on this page are not drawn: ${release.src} did not pass its integrity check.`;
    arrived();
    report();
  };
  document.head.append(release);
})();
