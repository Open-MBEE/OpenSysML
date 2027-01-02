// Loaded by the architecture page ahead of the one Mermaid release mkdocs.yml pins
// (scripts/mkdocs_self_model.py writes both script elements).
//
// The theme initializes Mermaid with its own settings, which resets the limits. This gives every
// initialization the ceilings OpenSysML's HTML documents draw under (MermaidTextCeiling and
// MermaidEdgeCeiling in internal/doc/docrender/mermaid.go), and has each diagram drawn at its own
// size rather than shrunk to the page width (stylesheets/diagrams.css scrolls it).
//
// A release that fails its integrity check is never replaced by another: mermaidRefused says so
// on the page and leaves the theme a Mermaid that draws nothing, so the theme fetches none itself.
(() => {
  const ownSize = { useMaxWidth: false };
  const limits = { maxTextSize: 1000000, maxEdges: 10000 };
  let loaded;
  Object.defineProperty(window, "mermaid", {
    configurable: true,
    get: () => loaded,
    set: (library) => {
      const initialize = library.initialize.bind(library);
      library.initialize = (config) =>
        initialize({
          ...config,
          ...limits,
          flowchart: { ...config?.flowchart, ...ownSize },
          state: { ...config?.state, ...ownSize },
          sequence: { ...config?.sequence, ...ownSize },
        });
      loaded = library;
    },
  });
  window.mermaidRefused = (script) => {
    const refusal = `The diagrams on this page are not drawn: ${script.src} did not pass its integrity check.`;
    loaded = { initialize: () => {}, render: () => Promise.reject(new Error(refusal)) };
    const notice = document.createElement("div");
    notice.className = "admonition failure";
    notice.setAttribute("role", "alert");
    notice.append(Object.assign(document.createElement("p"), { textContent: refusal }));
    script.after(notice);
    // Instant navigation waits for the script's load event before it shows the page.
    script.onload?.();
  };
})();
