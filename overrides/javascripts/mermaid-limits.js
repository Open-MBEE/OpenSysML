// The theme loads Mermaid on the first page that holds a diagram and initializes it with
// Mermaid's default limits, under which the larger diagrams of the architecture document
// the self-model renders are refused ("Maximum text size in diagram exceeded"). Every
// initialization is therefore given the ceilings OpenSysML's own HTML documents draw under
// (MermaidTextCeiling and MermaidEdgeCeiling in internal/ir/view/mermaid.go).
(() => {
  const limits = { maxTextSize: 1000000, maxEdges: 10000 };
  let loaded;
  Object.defineProperty(window, "mermaid", {
    configurable: true,
    get: () => loaded,
    set: (library) => {
      const initialize = library.initialize.bind(library);
      library.initialize = (config) => initialize({ ...config, ...limits });
      loaded = library;
    },
  });
})();
