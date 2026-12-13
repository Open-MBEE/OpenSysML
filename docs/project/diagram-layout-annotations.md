# Diagram layout annotations — design

Status: **implemented, read and write** — the `DiagramLayout` library, the semantic
side table that resolves a position per view, the geometry the rendering tree carries,
what the Mermaid, text and Graphviz DOT writers make of it, the LSP fields, the
validation pass, and the write-back: `internal/check/edit` sets, updates and clears the
annotations source-preservingly, `opensysml/applyModelEdit` exposes that as `setLayout`,
`setRoute`, `setCanvas`, `setStyle`, `setNote` and `setPicture`, and the VS Code diagram panel writes a `Layout` when a node
is dragged and a `Route` when an edge is. Open: the OMG proposal. This note records the
design agreed for carrying diagram geometry in textual notation and how that geometry
reaches every rendering OpenSysML produces.

## The problem

SysML v2 text carries no diagram positions. The specification treats the graphical
notation as a projection of the model, and the Systems Modeling API defines no place for
an element's position either, so where a diagram draws its boxes is the concern of the
tool that drew it, kept in whatever form that tool keeps. Three consequences follow for
a project whose model lives in text:

1. **Every rendering is auto-laid-out.** OpenSysML renders a view as Mermaid or as text,
   and both leave the placement to the consumer: Mermaid runs its own layout each time
   the artifact is drawn. A person who moved the boxes of a wiring diagram until it read
   well loses that work at the next render.
2. **A diagram edited in a graphical tool does not round-trip through text.** A SysON or
   Cameo diagram has positions; saved as `.sysml` and re-read, it has none. The positions
   live in a sidecar the notation cannot reference, so they are orphaned at the first
   exchange.
3. **Positions cannot be reviewed.** Text is the form engineers version, diff and review;
   a layout kept outside it is not part of the reviewed change, so a reorganized diagram
   is invisible in a pull request.

## The design in one paragraph

Geometry is carried **in-band, as standard user-defined metadata** — notation every
conforming SysML v2 tool parses and preserves — and **per view**: a view's body states
where that view draws each element, an element itself may state a position every view
falls back to, and an element with neither is laid out automatically as today. The
semantic engine resolves the effective position for a (view, element) pair from the
metadata side table, the renderer carries it on the rendering tree as plain values, and
each writer keeps it visible in its own notation rather than dropping it — so a rendering
that cannot honor a position at least does not lose it. Nothing about an unannotated
model changes: its renderings are byte-identical to what they were.

## The metadata library

Six metadata definitions, shipped as a non-normative OpenSysML library extension in the
same tier as `IdentityMetadata` (`internal/workspace/libs/stdlib/OpenSysML
Libraries/DiagramLayout.sysml`, counted by the stdlib conformance gate with the other
extensions; maintained upstream at Open-MBEE/OpenSysML-Extensions-Library and vendored
here pinned by `scripts/extension-libraries-pin.sh`):

```sysml
library package DiagramLayout {
    metadata def Layout {
        attribute x : ScalarValues::Real;
        attribute y : ScalarValues::Real;
        attribute width : ScalarValues::Real[0..1];
        attribute height : ScalarValues::Real[0..1];
        attribute collapsed : ScalarValues::Boolean[0..1];
        attribute showAttributes : ScalarValues::Boolean[0..1];
        attribute showParts : ScalarValues::Boolean[0..1];
        attribute showReferences : ScalarValues::Boolean[0..1];
        attribute showPorts : ScalarValues::Boolean[0..1];
        attribute showConstraints : ScalarValues::Boolean[0..1];
        attribute showItems : ScalarValues::Boolean[0..1];
        attribute showActions : ScalarValues::Boolean[0..1];
        attribute showKeyword : ScalarValues::Boolean[0..1];
    }

    metadata def Route {
        attribute points : ScalarValues::Real[0..*] ordered nonunique;
        ref general : Base::Anything[0..1];
    }

    metadata def Canvas {
        attribute unit : ScalarValues::String[0..1];
        attribute width : ScalarValues::Real[0..1];
        attribute height : ScalarValues::Real[0..1];
    }

    metadata def Style {
        attribute fill : ScalarValues::String[0..1];
        attribute line : ScalarValues::String[0..1];
        attribute text : ScalarValues::String[0..1];
        attribute lineWidth : ScalarValues::Real[0..1];
        attribute font : ScalarValues::String[0..1];
        attribute fontSize : ScalarValues::Real[0..1];
        attribute bold : ScalarValues::Boolean[0..1];
        attribute italic : ScalarValues::Boolean[0..1];
    }

    metadata def Note {
        attribute text : ScalarValues::String;
        attribute x : ScalarValues::Real;
        attribute y : ScalarValues::Real;
        attribute width : ScalarValues::Real[0..1];
        attribute height : ScalarValues::Real[0..1];
    }

    metadata def Picture {
        attribute location : ScalarValues::String;
        attribute x : ScalarValues::Real;
        attribute y : ScalarValues::Real;
        attribute width : ScalarValues::Real;
        attribute height : ScalarValues::Real;
        attribute alt : ScalarValues::String[0..1];
        attribute above : ScalarValues::Boolean[0..1];
    }
}
```

`Layout`, `Route` and `Canvas` say where things are; `Style`, `Note` and `Picture` say how things
look and what is drawn beside them, the other things a tool's own drawing of a diagram carries that
the model does not. A `Style` applies to whatever a rendering draws as a node or an edge — the colours
as `"#RRGGBB"`, the thickness of its outline or line (`lineWidth`, a positive number of points), the
font by family name, its size in points — each attribute optional, so a
symbol coloured by hand states its fill and nothing else, and the drawing style supplies the
rest. A `Note` is a comment box: its text, the top-left corner of its box and an optional size,
in the units of `Layout`; `metadata Note about X { … }` in a view anchors it to `X` with a dashed
line, a `@Note { … }` on the view itself is free on the drawing surface. A note stated in a
view's body — `about` a member or free on the view — is drawn in that view alone, its corner in
that view's canvas; a note stated outside every view applies in every view. A `Picture` is an
image pasted onto the drawing surface: the file it is read from, relative to the file the view is
written in (an absolute path as given; not a URL, which no drawing tool reads as a file, so a
`Picture` whose `location` is one is refused by `diagram-layout-value`), the box it fills, an
optional alternative text, and `above` when it lies over the element symbols it overlaps rather
than under them, which is the default — a background picture with the boxes drawn on top. There is no order finer than
that: a picture lies under every element symbol or over every one, never between two. A
`Picture` belongs to a view alone, `@Picture { … }` in its body; a view carries as many as it
shows, in declaration order: within each layer a later picture lies over an earlier one it
overlaps, and every picture over the element symbols lies over every one under them.
The graph-shaped renderings (interconnection, tree, state, action, case and mixed views) draw it; a table or
sequence rendering has no drawing surface for it, so it keeps its rows and states in its notices
each picture's file and box under `not drawn`.
A `Picture` names a file under the directory of the model that states it: a `location` relative
to that directory, or an absolute path into it. A file outside it — by an absolute path, a `..` or
a symbolic link — is not read: every diagram form leaves the picture out and states it in a
notice, which `-render-document -doc-form pdf` writes to stderr, a PDF holding no diagram
source. A model read from no file (standard input) has no such directory, and its pictures are
read as located. The MCP server's `render_model_view`, `render_model_document`, `import_model_diagram`
and query tools read a picture under the workspace root alone: a model given as text and named
outside it has its pictures left out with the notice `the file is one this rendering may not
read`, and none is looked for. Every diagram form refuses an SVG picture with active content rather
than cleaning it: a `script`, `foreignObject`, `iframe`, `embed`, `object`, `handler` or `listener`
element; an event-handler attribute; an `href` or `xlink:href` other than a same-document `#`
fragment or `data:image/` URL; `xml:base`; an `xml-stylesheet` instruction; an entity declaration;
an animation element (`set`, `animate`, `animateTransform`, `animateMotion` or `animateColor`)
that animates `href` or an event-handler attribute; or CSS with an escape, `@import`, `image-set()`
or a `url()` other than `url(#…)`. The picture is omitted and a notice names the first such
construct. Nested `data:image/svg+xml` hrefs are decoded and checked through four nested SVG
levels; undecodable, malformed, active or more deeply nested SVGs are refused. A `data:` picture's
declared media type must match its recognized image bytes, case-insensitively. A picture whose
location has a URL scheme other than `data:` is never drawn or fetched in any form. `://` and
`data:` locations already fail
`diagram-layout-value`; another scheme such as `javascript:` or `file:` is noticed as `remote
pictures are not drawn`. A local file is embedded in a single-file document only when its bytes
are a recognised image (PNG, JPEG, GIF, BMP, WebP, or one well-formed SVG document — a single
`svg` root in the SVG namespace). Document `Image` blocks, links and stylesheets are content the
author places on purpose and are not subject to these picture rules.

Applied:

```sysml
package VehicleLayout {
    private import DiagramLayout::*;
    private import Views::*;

    part def Engine {
        // The position every view that does not place the engine falls back to.
        @Layout { x = 0; y = 0; }
    }
    part def Wheel;
    part def Vehicle {
        part engine : Engine;
        part wheel : Wheel[4];
        connection drive connect engine to wheel;
    }

    view vehicleView {
        expose Vehicle::**;
        render asInterconnectionDiagram;

        @Canvas { unit = "px"; width = 1200; height = 800; }
        metadata Layout about Vehicle::engine { x = 120; y = 80; width = 200; height = 90; }
        metadata Layout about Vehicle::wheel { x = 480; y = 80; collapsed = true; }
        metadata Route about Vehicle::drive { points = (320, 125, 400, 125, 480, 125); }
        metadata Style about Vehicle::engine { fill = "#F2DCDB"; line = "#9C0006"; bold = true; }
        metadata Note about Vehicle::engine {
            text = "Sized for the 2.0 L variant."; x = 120; y = 200; width = 160; height = 40;
        }
        @Picture { location = "images/chassis.png"; x = 0; y = 0; width = 1200; height = 800; alt = "the chassis, from above"; }
    }
}
```

Decisions, each with its reason:

- **Pixels, y down, origin at the top left.** The coordinate system every diagram
  format OpenSysML targets or imports shares (SVG, the browser, Mermaid's renderer,
  SysON's Sprotty, Graphviz `plain` output after its own flip). `Canvas.unit` names the
  unit for a consumer that wants another (`"pt"`, `"mm"`); the value `"px"` is the
  default and what OpenSysML writes.
- **`Layout` positions a box; `Route` steers a line.** A `Layout` applies to anything a
  rendering draws as a node; a `Route` applies to the *declaring element* of an edge — a
  connection, an interface, a flow, a transition, a succession — never to its ends. The
  waypoints are one flattened sequence (`x0, y0, x1, y1, …`) because a metadata feature
  holds scalars: a sequence of pairs would need a second attribute definition for the
  pair, which no other tool would read as a point.
- **An n-ary dot takes no `Route`.** A connection, connection definition or dependency of
  more than two ends is drawn as a dot with a segment to each end, which no waypoint
  steers. A `Route` written about one by hand is reported in the rendering's notices and
  ignored; `setRoute` naming a view that draws the element so is refused rather than
  written, and still clears a `Route` already there.
- **A specialization edge is routed from its specific element, naming the general.** A
  `:>`, `:` or `:>>` clause declares no element of its own that an `about` could name, so
  the Route of the line a tree draws for it is stated about the specific element and
  types its `general` with the element the line is drawn to:
  `metadata Route about Sub { points = (…); ref :>> general : Sup; }`. One Route per
  general steers each line of a subtype with several, and a Route naming a general
  never steers an edge the specific element declares itself (a `connection def Sub :>
  Base` keeps its own Route for its line). A standalone KerML `specialization` member
  could be named instead, but SysML v2 textual notation does not admit one, and the
  pilot rejects it in a `.sysml` file.
- **`Route.points` is `nonunique`.** The specification's default for a feature is
  uniqueness (KerML 7.3.4.4), and OpenSysML's type checker enforces it on a sequence
  written at a unique feature. A vertical segment repeats its x coordinate and a route
  that doubles back repeats a whole point, so a unique `points` would reject the routes
  that most need stating. `ordered nonunique` is what the Kernel library's own sequence
  features declare, and it makes the checker accept repeats without a special case.
- **An extent is a pair, and `0` is an extent.** `Layout.width`/`height` and
  `Canvas.width`/`height` are sized when both are bound, unsized when neither is, and an
  error when only one is; a bound `0` is the size zero, not an omission, so the writers
  and the LSP show it as such.
- **In-band metadata, not a sidecar and not comments.** A sidecar file does not travel
  through another tool; a comment convention has no structure, is reflowed or dropped
  freely, and nothing validates it. Standard metadata survives any conforming tool, is
  parsed into the model, and is checked by the type system like any other value.
- **The view states its own layout.** A position is a property of a diagram, not of the
  element: the engine sits top-left in the wiring diagram and bottom-right in the
  mounting one. `metadata Layout about … { … }` in the view's body states the position
  *this view* uses. An inline `@Layout { … }` in the element's own body is the fallback
  for every view that does not place it — useful for a definition that appears in many
  small diagrams the same way.
- **Metadata forms as the grammar has them.** A prefix `@Layout` before a declaration
  (`@Layout part def Engine;`) annotates the declaration but takes no body, so it cannot
  carry values; the inline fallback is therefore written *inside* the body
  (`part def Engine { @Layout { x = 0; y = 0; } }`), the same way `IdentityMetadata`
  annotations are. A standalone `@Layout { … }` in a package body annotates the package
  itself — a position for the package's node in a containment tree, not for the
  declaration that follows it.
- **Values are constants.** A position is data a tool wrote and a person reads; it is
  not derived from the model at render time. A binding that is not a model-level
  constant of the right kind (a feature reference, `null`, a tuple where a scalar is
  expected, a non-Boolean `collapsed`) is an error naming the attribute, never a silent
  drop.

### Arrangement and Rank: how a view is laid out where nothing is positioned

Two further definitions say how a view is drawn by the forms that lay nodes out
themselves, where the six above state geometry
([issue 2233](https://github.com/Open-MBEE/OpenSysML/issues/2233)):

```sysml
    enum def Direction { enum TB; enum LR; enum RL; enum BT; }

    metadata def Arrangement {
        attribute direction : Direction[0..1];
    }

    metadata def Rank;
```

```sysml
metadata def Tier { attribute position : ScalarValues::Integer; }

part platform {
    part records    { @Tier { position = 4; } }
    part foundation { @Tier { position = 1; } }
    part domain     { @Tier { position = 2; } }
}

view layers {
    expose platform::**;
    render Views::asInterconnectionDiagram;
    @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::TB; }
    @DiagramLayout::Rank about Tier::position;
}
```

- **`Arrangement`** is stated in the body of the view it arranges. Its `direction` is
  the direction the view's graph forms flow in, with the meaning `-render-direction`
  gives the four names; a direction asked for when the view is drawn (the flag, a
  request's `direction`) takes its place, and a view stating none keeps its kind's
  default. The first `Arrangement` of a view applies.
- **`Rank`** is stated in the body of a view and names, with `about`, an attribute of a
  metadata definition. In the view's interconnection (or mixed) rendering, the sibling
  elements, among the roots and under every node, are drawn in ascending order of the
  number each one's annotation of that definition binds to the attribute, the
  definition's own value where the annotation binds none. Siblings bound alike keep
  their declaration order; siblings binding nothing follow the ranked ones in
  declaration order. A view may state several: an element is ranked by the first whose
  attribute it binds, and every element the first ranks precedes those a later one
  ranks. A value that is no constant number ranks nothing and is reported as a notice
  naming the element; a rendering of another kind orders nothing and says so.
- **Order is kept by links no form draws.** Declaration order alone does not bind a
  layered layout, so each writer joins every node of one rank to every node of the
  next, and every node of the last rank to each unranked sibling: Mermaid `a ~~~ b`,
  DOT `a -> b [style=invis]` (clipped to a cluster with `lhead`/`ltail`), D2
  `a -> b: { style.opacity: 0 }`, PlantUML `a -[hidden]-> b`. They are no edges of the
  rendering: the text form, the structured data and the edge counts are unchanged, and
  a DOT drawing whose nodes are positioned writes none, since a `Layout` already says
  where each node is; an orthogonal DOT drawing of an unpositioned view lays its nodes
  out with them before it pins each one.
- **An edge against the ranks ranks nothing.** An edge of the rendering that runs from
  a later rank to an earlier one would pull the two back, so DOT writes it
  `constraint=false` and PlantUML `norank`, each drawn from its own source to its
  target. Mermaid has neither: a line with no head is written from its other end, which
  draws alike, and an arrow, which a flowchart cannot turn, is reported as not
  represented. D2 keeps the ranks as the edge is.
- The language server's `opensysml/render` result carries the `direction` the view
  states and the `rank` number of each ranked node. The gRPC `RenderViewResponse`
  carries neither.

## Semantics

### Resolution

For a (view, element) pair the **effective layout** is, in order:

1. the `Layout` annotation `about` the element **declared inside the view's body** — its
   declaring scope is the view or a namespace nested in the view;
2. the inline `Layout` annotation in the element's own body (or a standalone
   `metadata Layout about element` stated outside any view);
3. none: the element is laid out by the consumer.

A `Route` resolves the same way for an edge's declaring element. A `Canvas` belongs to a
view alone, stated in its body.

A `Layout`'s `show…` switches are per symbol, as its box is: `showParts = false` hides the
parts compartment of the annotated element's box in that view (and, inline, in every view
that states nothing), while the same element drawn in another view, or by another `Layout`,
keeps its compartments. Unset, a switch leaves the compartment to the rendering, whose
`showCompartments = false` hides every compartment whatever the switches say. The seven
switches follow the compartments a modelling tool lets a modeler collapse symbol by symbol:
`showAttributes` the attributes, `showParts` the composite part rows, `showReferences` the
`ref` rows of every compartment, `showPorts`, `showConstraints`, `showItems` and `showActions`
the compartments of those kinds. A hidden compartment's members are neither listed in the
box nor counted among the rows its stated size clips; the folding notice counts them apart
(`9 node(s) without a position: 7 drawn as compartment rows of the node above them, 2 in
compartments its Layout hides left undrawn`). The SysML v1 migrator writes them from a
Cameo symbol's `SUPPRESS_*` properties (see [migrating from SysML v1](../guide/11-migrating-from-sysml-v1.md#publishing-a-migrated-document-with-cameo-style-diagrams)).
`showKeyword = false` hides the keyword line of the box instead, the kind in guillemets
(`«part def»`), so the element's name heads it; it is scoped and combined as the compartment
switches are, and like them needs no position (`metadata Layout about engine { showKeyword = false; }`).
Every graph form and the VS Code panel draw the box without the line, the text form marks the
node `keyword hidden`, and the structured results carry the flag (`keywordHidden` on an
`opensysml/render` node, `keyword_hidden` on a gRPC `RenderGeometry`). Where a view's body states two `about` annotations of one
kind for one element, the first in declaration order applies and the second is a warning.

With no view — a `#tree`, `#interconnection:X`, `#case` or `#mixed` pseudo-view, and the
LSP's render of a document — only the element-level fallback applies, since there is no
view body to look in.

The resolution is a lazy, memoized side-table query in `internal/semantic/semantics/layout.go`
(`Model.LayoutOf`, `Model.RouteOf`, `Model.CanvasOf`, over `Model.LayoutSitesOf`) built
on the metadata side table the element filters and identity annotations already use
(`Model.ElementMetadataOf`, `AnnotationSite.Scope`, `AnnotationSite.About`). A view's body
is found by walking the annotation's declaring scope up to the nearest view; an `about`
annotation stated anywhere else is element-level.

### The rendering tree

`view.Node` carries `Geometry *Geometry` (`X`, `Y`, `Width`, `Height`, `HasSize`,
`Collapsed`, `Hidden`), `view.Edge` carries `Route []Point`, and `view.Rendering` carries
`Canvas *Canvas` (`Unit`, `Width`, `Height`, `HasSize`). They are values: the tree stays free of AST
nodes and symbols, and `Rendering.Clone` copies them. Every graph-shaped rendering
populates them — the containment tree, the interconnection diagram, the state machine
and the action flow — through `Renderer.Render` (the view given, so `about` annotations
in its body apply) and `Renderer.RenderExposed` (no view, element fallback only). The
sequence diagram and the table carry none: a lifeline has no box to position and a row
has no geometry.

`collapsed = true` folds the element's body: the containment tree and the interconnection
diagram draw the element with no children in every form (`view/walk.go` `collapsed`, read by
`treeNode` and `featureNode`), its ports stay pinned on its border and a connector still ends
at them, and the tag is kept — `comment="collapsed"` in DOT, ` collapsed` in text,
`Geometry.Collapsed` in the data. The `show…` switches hide single compartments; the text
form omits the hidden rows as DOT does (`writeNodeText` skips `hiddenRow`). A `Layout` binding
only `collapsed` or `show…` switches binds no `x` and `y` and places nothing
(`Layout.Unplaced`): it folds or hides and leaves the place to the tool, so it does not turn the
drawing into a positioned one. A `Layout` binding a size, one coordinate, or nothing without both `x` and `y` is
still the `diagram-layout-value` error `Layout binds no x and y to place the element at`. What a view draws
is also bounded by its filter conditions and its `depth` attribute
([limiting what a view draws](view-rendering-forms.md#limiting-what-a-view-draws)).

The state and action renderings draw the lowered `StateGraph` and `ActionGraph`, so their
nodes are lowered declarations; each graph maps a lowered node back to the declaration
it came from (`StateGraph.DeclOf`), and the renderer resolves that declaration to its
symbol through the scopes — never by re-parsing source text. That holds for an unnamed
transition too: `transition first off then on { @Route { … } }` has no name to state a
`Route` `about`, so the annotation lives in its body, and an unnamed transition is an
anonymous member of its state (a `TransitionUsage` is a feature of the state that
declares it, SysML v2 §7.19.2) that the rendering and the validation pass both find
by its declaration. A usage typed by a definition of another document inherits that
definition's states and transitions, so the state machine is lowered through the
name-resolution tier (`lower.NewLibraryStateTypes`), as the runtime lowers it, and the
inherited declarations keep their inline annotations and take the view's. An action
usage's graph is its own successions over the nodes they name, inherited ones included;
the lowering finds those through the scope tree, so a definition in another document is
out of its reach, which the rendering reports as a notice rather than drawing a partial
flow.

An inherited node is one declaration drawn once per body that inherits it — the library's
`start` and `done` in every action, a definition's states in each usage typed by it — so
its `Layout` resolves per body (`semantics.MemberLayoutOf`): the sites naming the node as
that body's member apply first (`about Acquire::start`, or `about start` stated where
`Acquire` is the nearest namespace having a `start`), then the declaring body's — an inline
`@Layout` on the node, `about Base::s`, or an unqualified `about s` no other namespace
resolves — which every inheriting body falls back to. A site naming the node as another
body's never positions this one. The validation pass judges each site by the body it names
(`MemberLayoutOwner`): sites for two bodies are no duplicates of each other, and a site is
placed when the rendering draws the node as that body's — as any body's, for the declaring
body's sites.

A case diagram draws a role — the subject, an actor, a stakeholder — once per case that has
it, so a role resolves the same way, down the specialization chain: with `Trip :> Base` and
`Leaf :> Trip`, `about Trip::driver` places the actor of `Trip` and of `Leaf`, the nearest
general's site first, and never that of `Base` or of a sibling of `Trip`, whichever site is
stated first. The edge joining the role to its case is drawn per case too, so its `Route`
resolves by the same rule (`semantics.MemberRouteOf`), and the pass judges it per case; a
`Style` naming the role as a case's colors that case's node and edge alike, is judged per case as well, and is written by an import of either's changed colors. A
state or an action diagram draws an inherited transition or succession once, so a `Route`
names those by their declaration only. A drag, a steered edge and a draw.io import each
write the site naming the member as the owner whose node or edge was moved.

A site only the declaring owner states is every inheriting owner's fallback, so the copies
it places share one point — four cases under one `about Base::driver` draw their four
`driver` nodes stacked, as they always have — and a drag there takes the node drawn last
and writes that case's own site. Clearing an inherited member's `Layout` removes its owner's
own site, which uncovers its general's, and never a general's, which the other owners share.
Removing the last waypoint of an inherited member's edge makes that edge automatic, whether
the waypoints were the owner's own or a general's: where a general supplies waypoints the
owner's `Route` states none (`about Trip::driver { }`), its own emptied or one added, and
where none does its own `Route` goes. A `Route` with no waypoint means automatic routing for
this case and its specializations: `Leaf :> Trip` follows it only as it would any `Route` of
`Trip`, a `Route` of its own steers it again, and `Base` and a sibling keep theirs. Following
the general's waypoints again is a separate act, deleting the empty `Route` in the text: no
edit of the panel does it. A draw.io import resetting the colors a general's `Style` gives an
inherited member does the same with an empty `Style` (`about Trip::driver { }`), and reads a
role's node and its edge as the one `Style` they share: changes to both are written together.

A statement naming several targets (`about Trip::driver, Commute::driver`) is one site of
each. An edit through one inheriting owner, or of a case's role through the case declaring
it — a drag, a steered edge, a removed last waypoint, in a view or in none — splits that
owner's name out, as an edit of one usage of a shared statement does: the statement keeps
the other targets and what it states, and the owner edited is given a statement of its own
on the next line. The targets are counted by what the names resolve to: one target named
twice is one, and the statement is rewritten in place. A Note or Picture edited by its
own declaration is rewritten whole.

An edit in no view — a pseudo-view of the panel, an inline draw.io import — follows the
same rule with no view body to write in. Made through the declaring owner it is the inline
annotation on the declaration (`actor driver { @Layout { … } }`), every inheriting owner's
fallback; made through an owner inheriting the member it is stated in that owner's own
body, by the member's name (`use case def Trip :> Base { metadata DiagramLayout::Layout
about driver { … } }`), and holds for that owner and those specializing it in every view
that states nothing nearer. A usage inheriting the member from its definition
(`part a : S`) takes the statement in its body the same way where the drawing shows the
member once; where it shows the member under several usages the edit is refused, naming them.
A draw.io import that changes a case's role and leaves the nodes of the cases specializing
it as they were writes that case's statement, which those follow; nodes one statement
draws that are no specialization's must still be edited alike. An edit through one owner never rewrites another's statement,
and rewrites its own where it is stated, in another document too. An inline draw.io
import of an element the imported view's body states an annotation about rewrites that
statement: the view draws the element by it, so one beside the element would change nothing there.

A member inherited through several usages is drawn once per chain of usages, and a site names
the chain it is about: `about Plant::tank2::valve::seat` positions the seat of `tank2`'s
valve and no other, at any depth, while `about Tank::valve::seat` and the `Layout` in the
seat's own body are about the seat of every tank. An `about` records each namespace it names
the member through once (`LayoutSite.Through`), and the renderer, the draw.io import and the
layout edit match that against the nodes the walk draws the member in
(`semantics.MemberLayoutThrough`). A site naming more of the chain applies before one naming
less. Dragging one such node in draw.io writes, for a view-body import, a `Layout` about that
node's whole chain in the view; an inline import, which may only rewrite the site already
there, refuses the drag where that one site is about the other usages' nodes as well.
A usage with no site of its own stays unplaced: one `Layout` about `tank2`'s seat does not place
`tank1`'s. The same chain decides what a repeated-expansion fold keeps expanded (only the usage a
site names), what a part an inherited container declares itself is placed by, and which site a
`setLayout` naming one usage may rewrite or clear: only one naming that usage, never one about
every usage's.

A site may also name the member through a namespace that is neither a usage nor its declaring
body. Through a package that re-exports it (`about B::valve`, with `public import Tank::*` in
`B`) the site is about the member as declared, like `about Tank::valve`. Through a definition
specializing the declaring one (`about A::valve`, with `part def A :> Tank`) it is about the
member in the usages `A` types, and applies there before a site about the member as declared.
An inline edit of the member as declared rewrites the site about it as declared in whichever
document states it, rather than adding a second one in the member's body.

A view that exposes usages of one member by path (`expose Plant::tank1::valve; expose
Plant::tank2::valve;`) draws them as one node, and every site about the member, by either path
or its declared name, is about that node. An edit naming the view by any of those names rewrites
or clears each of them: two statements are both set, in what the edit states and what both
state, keeping what only one of them states (a `bold`, whichever is written first) and what a
set never writes (a `showParts` switch). An imported drawing states the node whole, so an
outline the drawing no longer has is removed from the statement drawing the node; a switch
only one of them writes `false` (`bold = false;`), which no drawing shows, stays as written. A
move or drag of the node keeps a `collapsed = false;` wherever its Layouts write it. A
statement naming another element as well keeps that element's part, what
it alone states of the valve going with the valve's names into a statement of their own. An
inline edit leaves a statement outside the view that another view draws a node of each usage by
(`expose Plant::**;`): that statement places that view's nodes. So
clearing the valve from `Layout about Plant::tank1::valve, Plant::tank2::valve, motor` leaves
`Layout about motor`, and the valve is then left undrawn: the renderer draws no node without a
position in a view that positions another, here as for any hand-written model, and reports it
(`not represented: 1 node(s) without a position, left undrawn`).

An edit naming no view is made on the statement outside a view that the views of the workspace
read. By the declared name, a set rewrites the statement naming it and a clear removes that
statement, or, where none names it, every statement about a usage of it by path; this is the
declaration's default, and a usage's own statement still wins where one is stated. The clear
takes the usages' statements in every document of the workspace, and is refused where one of
them cannot be rewritten. Any clear is refused where it would remove an annotation declared
with a name (`metadata spot : Layout about …`) that another declaration refers to, naming the
referrer. By a usage
path, the edit is taken only where some view reads the statement for what it draws, so that it
shows:

| The views reading the statement | An edit by `Plant::tank2::valve`, no view |
|---|---|
| draw one node of the valve (`expose Plant::tank2::valve;`, or both paths) | every name the statement gives the valve is edited together: the node is the element's, and each such view moves. Another element it names (`motor`) keeps its part |
| draw a node for each usage (`expose Plant::**;`) | the usage is split out of the statement, and only its node moves. A clear is refused where the statement is about the valve as declared too, which would still draw the node |
| some draw one node, some a node for each usage | refused, naming the statement and the two views: neither a rewrite nor a split is right for both. Edit in a view |
| none (a view reading it for `motor` alone does not read it for the valve); a view draws the node by another statement | refused, naming that statement (`no view draws P::Plant::tank2::valve by this Layout: the one about Plant::tank1::valve draws it`) |

The first row in the editor's panel, for `metadata Layout about Plant::tank1::valve,
Plant::tank2::valve { x = 300; y = 200; }` beside `view v { expose Plant::tank2::valve; }` and
`view w { expose Plant::tank1::valve; }`, edited by `Plant::tank2::valve` to `x = 340` with no
view: both views draw their one valve 40 to the right.

![Views v and w before and after the edit: the valve moves from x 300 to x 340 in both](images/layout-edit-merged-node.png)

In a view drawing a node for each usage, clearing one usage's `Layout` beside another placed
usage leaves that node without a position, as above. What then shows depends on the form, and
no form drops the node silently:

| Form | The node without a position |
|---|---|
| the editor's panel | drawn, laid out by the panel beside the placed ones; no notice |
| Mermaid | left undrawn, with `%% not represented: … node(s) without a position, left undrawn` |
| draw.io export | left undrawn, with the leading comment `<!-- notice: … node(s) without a position, left undrawn -->` |

The notice is the renderer's count of the nodes left undrawn, which the clear raises by one;
it does not name the node. Undoing the edit restores the statement, the node's place and the
count.

### Validation (a constraint-tier pass)

`internal/check/passes/diagram/layout.go`, `DiagramLayoutPass`, source `constraint`:

| Code | Severity | When |
|---|---|---|
| `diagram-layout-unplaced` | warning | A `Layout` on an element the rendering draws no node for, a `Route` on one it draws no edge for, or a `Style` or `Note` on one it draws as neither (a note anchors to a node or to an edge). In a view's body the judge is what that view's rendering actually draws (`Route about Loop::pump` in an interconnection view: a part is a node, not an edge; `Layout about Spare::valve` in a view exposing `Loop` only: nothing is drawn for it); for an element-level annotation, every kind this build produces (`Route` on a `part def`, `Layout` on a dependency). A package is a node of the containment tree, so a `Layout` on one is placed. |
| `diagram-layout-value` | error | a `Layout` whose `width` or `height` is `0`, a coordinate or size past 10000000 either side of the origin (the routers have no room to draw round either), `Route.points` of odd length (waypoints are x, y pairs), a `Canvas` binding one of `width` and `height` without the other (an extent is a pair, and `0` is an extent), a `Picture` without its `location`, `x` and `y`, or `width` and `height`, with an empty `location`, a `location` that is a URL (`scheme://…` or `data:…`) or a `width` or `height` that is not positive, an `Arrangement` stated anywhere but the body of the view it arranges, a `Rank` stated outside a view's body or about anything but an attribute of a metadata definition, or a binding that is not a constant of the attribute's kind (`null`, a pair where one number is due). A value of another type than the attribute's (`collapsed = 1`, a String among the points) is the type checker's `cannot bind` error, as for any bound value, and one the model cannot evaluate is `metadata-value-not-evaluable`. |
| `diagram-layout-canvas` | error | A `Canvas` annotating anything that is not a view, or one about a view stated outside that view's body (`metadata Canvas about V { … }` beside `V`, or in another view): it sizes nothing. A `Picture` annotating anything that is not a view: it is drawn on no surface. |
| `diagram-layout-duplicate` | warning | Two `about` annotations of one kind for one element in one view's body, a `Rank` about one attribute stated twice in a view included, or two `Arrangement`s of one view; the first stated applies. A `Note` or a `Picture` is never a duplicate: every one is drawn. |

Which elements a rendering draws is asked of the renderer itself: for a view-local
annotation the pass renders the view once and reads what was drawn (`Renderer.DrawnIn`),
for an element-level one it asks what any kind can draw (`Renderer.DrawsAnywhere`), so
the pass and the renderings cannot disagree. A binding that
reads a feature rather than a literal is already an error of the type tier
(`metadata-value-not-evaluable`), so the pass does not repeat it.

## What each writer does

| Form | Positions | Style, Note and Picture | Notes |
|---|---|---|---|
| `mermaid` | Not representable | Supported node and edge Style fields use Mermaid CSS; palettes use `classDef`/`class`; flowchart notes and safe pictures are drawn, as are state and sequence notes with supported anchors. Active-content SVGs, including recursively checked nested data SVGs, and locations with a non-`data:` URL scheme are omitted with reasoned `%% not represented:` notices. State and sequence diagrams still draw no pictures; refused pictures name their reason, while drawable ones receive the generic no-picture notice. | Geometry survives as `%% canvas:`, `%% layout:` and `%% route:` comments. Flowchart node labels use safe Markdown; Mermaid's own layout decides positions. Document backends inline readable local picture files before Mermaid CLI draws them. |
| `text` | Not representable | Counted in the notice; nothing coloured is written; each `Picture` listed under `pictures:` with its file, box and alt text, with refusal reasons also reported in notices | `at (120, 80)` after a positioned node, `size 200×90` and `collapsed` when stated — a collapsed node lists no children, and the rows a `show…` switch hides are omitted; `via (320, 125) (400, 125)` after a routed edge; a `canvas size … in px` line under the title. |
| `dot` | Honored | Honored whole: `fillcolor`, `color`, `fontcolor`, `fontname`, `fontsize` written after the drawing style's defaults so they win, `<b>`/`<i>` round the label; a `Note` as a `shape=note` node pinned at its box, anchored by a dashed headless edge (see [view rendering forms](view-rendering-forms.md#style)); a safe `Picture` as a `shape=none` node with `image=` its file, `imagescale=both`, `fixedsize=true` and its box's `width`/`height`, pinned at the box's centre, written before the element nodes (Graphviz draws in order, so it lies under them) or after them when `above`, its `alt` as the `tooltip`; refused pictures are omitted with a reasoned `// not represented:` notice | Graphviz's own vocabulary, converted from y-down pixels to y-up points (`inputscale=72`, `dpi=72`; y measured from the canvas's bottom edge, negated with no canvas height): a node pinned at the centre of its box with `pos="x,y!"`, `pin=true`, `width`/`height` in inches — `fixedsize=true` for a stated size, fitted to the label for an unstated one — and `comment="collapsed"`; a cluster's `bb` stated (the stated box, or the one round its positioned members) and its anchor pinned at the centre; a route as a `pos` spline through the waypoints, a route of one waypoint noticed, as is a route `neato` redraws; the canvas echoed as `// canvas:` and held by an invisible point pinned at each corner, so the drawing's bounding box is the canvas. The `// layout:` header names `neato -n2` when every node is placed and any edge routed, `neato -n` when every node is placed and none routed, `neato` when some nodes are, `dot` when none — see [view rendering forms](view-rendering-forms.md#geometry). |
| `plantuml` | Not representable | A node's colours as `#fill;line:line;text:text`; drawable pictures are counted in the `' not represented:` notice, and refused pictures receive a separate reasoned notice | The node set and edge set the `dot` form draws, as above |
| `d2` | Not representable | A node's colours as `style: { fill; stroke; font-color }`, a stated font size as `font-size`, bold and italic as `bold`/`italic`; a font family, notes and drawable pictures are counted in the `# not represented:` notice, and refused pictures receive a separate reasoned notice | The node set and edge set the `dot` form draws, as above; geometry survives as `# canvas:`, `# layout:` and `# route:` comments |
| `markdown` (table) | n/a | n/a | — |
| LSP `opensysml/render` | Structured | Optional `style` (`fill`, `line`, `text`, `lineWidth`, `font`, `fontSize`, `bold`, `italic`) on a node or an edge; notes reach the client only through the DOT it asks for; refused pictures contribute reasoned entries to `notices` | Optional `x`, `y`, `width`, `height`, `collapsed` on a node, `route` on an edge, `canvas` on the result — see [the LSP reference](../reference/lsp.md). |

Numbers print in their shortest exact form (`strconv.FormatFloat(v, 'f', -1, 64)`), so
`120` stays `120` and `12.5` stays `12.5`. A model without layout annotations produces
exactly the bytes it produced before; the existing rendering goldens pin that.

## Interop

- **draw.io.** The `drawio` rendering form round-trips: a file it wrote and a user edited in
  draw.io is read back by `sysml -import-diagram`, `opensysml/importDiagram`, the MCP
  `import_diagram` tool or the VS Code *Import from draw.io…* command, which diff it
  against a fresh export of the same view and write what moved as `setLayout`, `setRoute`,
  `setStyle`, `setCanvas`, `setNote` and `setPicture` operations — the same edits the panel
  writes, view-local by default — a retyped note or a re-pointed picture as a `setNote` or
  `setPicture` with the new text or location, and a cell retyped with only its name changed as
  a `rename` of the element the cell's qualified path resolves to, so a member drawn under an
  inheritor renames its declaration ([the round trip](view-rendering-forms.md#round-trip)).
- **Editors.** The LSP fields are what a graphical client (the VS Code diagram panel, a
  SysON-style editor) reads to place nodes where the model says. Writing positions back
  is `opensysml/applyModelEdit` with `setLayout`, `setRoute`, `setCanvas`, `setStyle`,
  `setNote` and `setPicture` ([the LSP reference](../reference/lsp.md)): `metadata Layout about … { x = …; y = …;
  }` into the view body when the operation names a view, inline into the element's own
  body when it does not (`{ collapsed = true; }` alone for a layout given no `x` and `y`), updated in place when one is already stated and removed with
  its line when cleared. Each annotation goes into the workspace document that declares
  what holds it, whichever document the request came from: a view-local `Layout` or
  `Route` and a `Canvas` into the view's document, an inline `Layout` or `Route` into
  the element's, so a view that exposes another file's parts is placed without touching
  that file, and a document drawn directly places what it draws from another file in
  that file. The answer is one `WorkspaceEdit` with a versioned `TextDocumentEdit` per
  document changed, validated together, and one with no edits per document read and left
  as it was, so the client applies nothing once any has moved; a bundled library file,
  or a document the index holds without its source, is never written — the operation
  refuses, naming the file. The VS Code panel draws its own SVG from the geometry, lays
  out what the model does not place, and writes one edit per drag, so the editor's undo
  puts a node back, in every file at once. A model nobody has dragged in keeps exactly
  its bytes.
- **RDF / Flexo.** Metadata already maps; `Layout`, `Route`, `Canvas`, `Style`, `Note` and
  `Picture` ride along as ordinary metadata usages with no change to the mapping.
- **Migration from Cameo.** The SysML v1 migrator writes all six from the diagram symbol
  streams a `.mdzip` carries — each symbol's box, each path's bends, the diagram frame as the
  `Canvas`, a symbol's own `FILL_COLOR`/`PEN_COLOR`/`TEXT_COLOR`/`FONT` as its `Style`, each
  comment or text box as a `Note` anchored where its anchor reaches, and each image pasted onto
  the diagram as a `Picture`, its bytes written to a file under `images/` beside the notation —
  with an MTIP export given by
  `-layout` taking precedence for every element its record places or routes and the stream
  supplying the rest
  ([the mapping](../reference/sysml-v1-migration.md#layout-from-an-mtip-export)).
- **Other tools.** Any conforming implementation parses and preserves the annotations,
  since user-defined metadata is standard notation. Only a tool that knows the library
  gives them meaning, which is the same situation as `IdentityMetadata`.

## Open items

- **Standardization.** A proposal to the SysML v2 taskforce is drafted in
  [omg-issues.md](omg-issues.md) and not filed.
- **Picture bytes.** A `Picture` refers to a file beside the notation rather than holding the
  bytes: a model file stays text, and the image travels with the notation as an ordinary file.
  A tool that moves the notation alone loses the picture, as it loses a linked `DocumentQueries::Image`.
- **Label positions.** A `Route` places a line, not its label; the DOT form sets an edge label
  beside the route's longest segment. Cameo's stream carries no label position either, so
  nothing is lost in migration, but a hand-placed label has no home yet.
- **Containers.** A `Layout` on a composite node positions its box; where its children
  are drawn relative to it is the consumer's decision. Nested coordinates (relative to
  the parent) were considered and rejected for now: absolute coordinates are what every
  targeted format takes, and relative ones would make moving a parent a rewrite of every
  child.

## Authoring the model from draw.io

The round trip above is layout-only: a shape or line drawn in draw.io and a deleted cell are
reported, and the model keeps its structure. `sysml -import-diagram <file> -import-structure`
(`structure` on `opensysml/importDiagram`, on the MCP `import_diagram` and `import_model_diagram`
tools, on the gRPC `ImportDiagram` call and each client library's method over it, and on the REPL
and Jupyter `%import-diagram`) opts in to
authoring, through the same model editor every other edit goes through. The file need not be an
export: a one-page file drawn in draw.io from scratch records no view, so the import is told the
view it draws (`-view`, `view`), declares what the page draws and deletes nothing. In VS Code,
*Import from draw.io…* offers this import as *Model and layout*, shown as a diff to apply or discard whole before anything is written:

| Drawn in draw.io | Model edit |
|---|---|
| A shape labelled `«kind» name` or `kind name`, a named shape of the [shape library](../guide/08-editors.md#starting-a-model-from-a-drawio-drawing) (`sysml -drawio-library`), whose stamp is its kind, or a copy of an exported shape retyped to a new name | The element is declared in the element the shape is drawn inside; on the canvas, in the namespace of the elements the view draws at its top |
| A line between two elements, its label empty, `name`, `«kind»` or `«kind» name` | A `connection` — a `transition` between states, a `succession` between actions, or the kind its label or its library stamp states — declared in the innermost namespace holding both ends |
| An element none of whose cells the file kept | The declaration is deleted, with its members |
| A named connection, transition, succession, flow or binding whose line was deleted | The declaration is deleted |

A deletion never cascades: an element something else still refers to is kept and the referrer
named in a notice. So are a kind the owner does not admit, a name already taken, a shape whose
label declares nothing, a line with a loose end, a line to a definition or package (or to a usage only one of them reaches), an exported line re-attached to other ends, a line of a declaration that draws other lines the file kept, an anonymous line (the editor deletes by name),
a line the declaration of one of its ends states (a composition, a typing, a specialization) and
a member drawn where it is inherited rather than declared. The structural edits are applied before
the annotations and renames of the same import, and `-dry-run` prints them with the unified diff.

The file is compared with the model as it is now, so a cell missing because the element was added
to the model after the export reads as a deletion: import a file exported from the current model.
An element the export left out is not one: every cell records the options that decided what the
export drew (`render`), as does the page itself for a file whose every cell was deleted, and a file that records none — one an earlier version wrote — or other
options than the import renders with, as one written with `-render-depth`, has its missing cells
reported and nothing deleted, while its shapes and lines are still imported. A
shape or line refused takes with it what is drawn inside it or attached to it. A declaration is
written in the body of its owner, in whichever file declares it: a shape drawn in an element another
file of the workspace declares is added to that file, which the dry run's diff shows beside the
view's, and one whose owner is declared where the import cannot write (a library) is reported.
A shape added this way is given a `Layout` where the file drew it, so the view draws it there with
the lines that join it, and the import places the view's other nodes with it as it does when a
cell is moved. A shape the view does not draw (a definition added beside the elements a view
exposes by name) is added and reported as not placed. A line is drawn again as the view draws its kind: a general view shows a transition
as a node of its own, never as a line between two states, and one with no name it does not draw.
A named line the view draws as a node is given a `Layout` at the middle of the line the file drew,
so the node stands where the line ran. A shape drawn inside a draw.io group, which declares nothing,
is declared and placed in the element the group is drawn in, at its own position on the page; the group
itself is not kept, and the next export draws its shapes ungrouped. A page left with no cell is the page of
the view the export recorded on it, whatever its tab was renamed to; the layout-only import still reads
such a page by its name.
A copy pasted and renamed is declared beside its original wherever draw.io parents it; a line
draw.io leaves with a loose end where its shape was deleted goes with that shape. A structural edit
that leaves the model invalid — a `flow` between two parts, which names no feature — is refused
like any other and the rest is imported. Re-parenting a shape and editing a type or multiplicity
in a label are not imported.
