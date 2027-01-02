# SysML v1 to v2 migration

## Status: experimental

The migration is **experimental**. It covers the structural, requirement, constraint, instance,
allocation and behavioral content listed under [Mapping](#mapping), reports every element
it approximates or leaves behind, and refuses input it cannot read; what a v1 element is
written as may change between releases
without a compatibility path. Every run says so: `sysml -migrate` prints `note:` to stderr,
`MigrateResponse` carries `stability` (`STABILITY_STATUS_EXPERIMENTAL`), `experimental` and
`experimental_notice` (the Python client raises an `ExperimentalFeatureWarning`), and the wording lives once, in `export.MigrationNotice`.

A SysML v1 model is **migrated, not converted**. A conversion is lossless — notation written
back is the same model — and a migration is not: every v1 element lands in the report as
**mapped** (a faithful v2 form), **approximated** (the nearest v2 form, with the difference
noted), **unmapped** (no v2 form; left out and reported) or **skipped** (profile, library and
notation-only content, and elements nothing refers to). So the verb is its own: `sysml
Model.xmi -migrate sysml` reads a SysML v1 model as UML XMI — the open OMG interchange format
every v1 tool exports — and writes it as SysML v2 textual notation. `-migrate ttl` writes the
same model as RDF, through [the RDF mapping](rdf-mapping.md). Every run also produces the
**migration report** that accounts for every v1 element: what it became, or why it did not.

```bash
sysml Model.xmi   -migrate sysml -o Model.sysml -migration-report Model.report.txt
sysml Model.uml   -migrate ttl   -o Model.ttl   -migration-report Model.report.json
sysml Model.mdzip -migrate sysml -o Model.sysml
sysml export.xml  -migrate sysml -from xmi
```

The input format is inferred from the `.xmi`, `.uml` and `.mdzip` extensions; any other name
needs `-from xmi` (`uml` and `mdzip` are accepted as synonyms). XMI is read only — `-migrate xmi` is refused,
since v2 has no v1 form — and it is never loaded into the REPL, an `-eval` or a check directly:
migrate first, then work with the notation. `-convert` refuses a v1 model, whether `-from` or the
extension names it, with the help that says so:

```text
sysml: Model.mdzip is a SysML v1 model, which is migrated, not converted: every element is mapped, approximated or left unmapped and reported element by element; write `sysml Model.mdzip -migrate sysml -o Model.sysml -migration-report Model.report.txt`
```

and `-migrate` refuses v2 input the same way, pointing at `-convert`. The companion flags —
`-migration-report`, `-migration-results`, `-layout`, `-image-base-url`, `-portable`, `-project-id` and `-strict` — accompany
`-migrate`.

The same migration is available over gRPC (`Migrate`, with `from_format: "xmi"`, `"uml"` or
`"mdzip"`, or a `file_path` ending in `.xmi`/`.uml`/`.mdzip`) and so from every client library,
the report, the results index, an MTIP layout and the image files with it; `Convert` refuses a v1
model with the same help. See [wire-contract.md](wire-contract.md#migration-migrate).

## Input

- **[OMG XMI 2.5.1](https://www.omg.org/spec/XMI/2.5.1) with
  [UML 2.5.x](https://www.omg.org/spec/UML/2.5.1)**, with the
  [OMG SysML 1.x profile](https://www.omg.org/spec/SysML/1.6)'s stereotypes applied
  (`sysml:Block`, `sysml:Requirement`, … as `base_Class`/`base_Property` applications). This is
  the interchange export every SysML v1 tool offers, and a tool's export is read as far as it
  is this standard. The UML and SysML namespace versions are not pinned; any
  `http://www.omg.org/spec/UML/…` / `…/SysML/…` namespace is recognized. Both XMI
  serializations are read alike: a property or reference written as an XML attribute
  (`name="Vehicle"`, `type="_6"`, `memberEnd="_7 _8"`, `base_Class="_5"`) and one written as a
  child element (`<name>Vehicle</name>`, `<type xmi:idref="_6"/>`, one `<memberEnd xmi:idref=…/>`
  per end, `<base_Class xmi:idref="_5"/>`; XMI 2.5.1 § 9.4.4), as the OMG's own UML XMI files
  and some exporters write them, migrate to the same notation and report. A child with an
  `xmi:type` or `xmi:id` is an owned element (`<lowerValue xmi:type="uml:LiteralInteger" …/>`),
  never a property value; XML's own `xml:space`/`xml:lang` on a child do not change that it
  serializes a property (`<body xml:space="preserve">x + 1</body>`); a `base_*` child written as
  `href="#_5"` names the element its fragment is, `href="shared.xmi#_5"` the one that entry of
  the same archive defines (a document not read extends nothing); where a document states a property both ways
  the attribute wins.
- **Eclipse UML2 serializations of the SysML profile**, as Cameo's "Eclipse UML2 (v5.x)
  XMI" export writes them: a package of the profile with no URI of its own gets the hostless
  nsURI Eclipse UML2 derives from its qualified name — `http:///SysML/Blocks.ecore`,
  `http:///SysML/Requirements.ecore`, `http:///SysML/PortsFlows.ecore`, and so on down to
  `http:///SysML/Libraries/PrimitiveValueTypes.ecore`. Any `http:///SysML/….ecore` namespace
  (empty host, the `SysML` root path, the `.ecore` suffix, no query or fragment) classifies
  stereotype applications through the same mappings as the OMG and Papyrus profiles; a
  standard `Block` applied to a UML class becomes a `part def`. A profile under another root
  (`http:///Acme/Stereotypes.ecore`), another host, or a URI with a query or fragment is not
  thereby standard SysML.
- **Zip archives holding the XMI**, a MagicDraw / Cameo `.mdzip` project among them: the
  archive's `uml_model.model` entries are read, or, in an archive without them, every `.xmi`,
  `.xml` and `.uml` entry that is an XMI document. Used projects (archives the model refers
  to) are not read; elements they hold appear as external proxies and are reported as
  unmapped where they are relationship ends.
- **Eclipse UML2 `.uml` files** as [Papyrus](https://eclipse.dev/papyrus/) and its SysML 1.6
  component write them: a bare `uml:Model` root in the `http://www.eclipse.org/uml2/…/UML`
  namespace, with the SysML profile in `http://www.eclipse.org/papyrus/sysml/1.6/SysML/…`.
  Elements referenced by `href` into another resource are not read; they appear as external
  proxies and are reported as unmapped where they are relationship ends.
- A `uml:Diagram` a tool's `xmi:Extension` holds, with the diagram representation MagicDraw
  and Cameo write (`diagramRepresentation` → `DiagramRepresentationObject` with its `type`,
  `umlType` and the `usedElements` it shows), is read as a tool-neutral diagram record: its
  name, kind, `ownerOfDiagram` and shown elements, and is written as a `view` (see
  [Diagrams](#diagrams)). The representation object is found by how it is held or tagged, or
  failing that by the `umlType` it states; a child with a plain `type` (a comment, a legend, a
  property) is not it, and what it lists is not shown; a diagram without a representation shows
  nothing, whatever else the tool lists inside it. In an `.mdzip`, every diagram is read from
  the archive entry its `binaryObject` names (the stream MagicDraw serializes the diagram's
  symbols to): each symbol's `elementID` is a shown element, and a symbol naming none — a
  pasted image, a text box, a note — is counted as free content, so a blank diagram is told
  from one drawing elements the list omits, and a list that names elements is completed with
  the symbols the stream adds; a pasted image's bytes are written to a file the view draws
  (see [Pictures pasted onto a diagram](#pictures-pasted-onto-a-diagram)). The list also names what a symbol displays without one of its
  own — a property in a compartment, a trigger on a transition — so a listed element is kept
  when a symbol stands for it or for an element it is owned under, and dropped when none
  does, since nothing drawn shows it. Layout and the rest of the extension —
  tool-internal state, a Papyrus `.notation` file — are skipped; the report says so once per
  skipped profile or library package. A package is library content
  when it is a standard or tool profile (a user profile is written, see
  [Profiles and stereotypes](#profiles-and-stereotypes), however the tool marks it — one marked
  «auxiliaryResource» still holds the stereotypes whose applications carry the user's data), is
  marked «ModelLibrary» or «auxiliaryResource», or is a document root
  beside the user's Model or package bearing a standard library name; a user package named
  `SysML` or `Libraries` inside the model, or standing alone as the document's only root, is
  migrated like any other.
- The one extension content read is a `uml:ElementValue` a tool keeps there because UML has
  no such metaclass (MagicDraw's reference to a property from inside an Expression tree): it
  is an operand of the element owning the extension, in document order, however the tool
  wraps it; one inside a serialized diagram is the diagram's content, not an operand.
- Only stereotypes from the OMG SysML and UML standard profiles, in the OMG namespaces or
  Papyrus' `…/papyrus/sysml/…` ones or Eclipse UML2's hostless `http:///SysML/….ecore`
  ones, classify elements — applied directly, or through a user
  stereotype that specializes one (see [Profiles and stereotypes](#profiles-and-stereotypes)).
  Any other profile's «Block» or «Requirement» with no standard general — a user's own, a
  tool's customization layer over SysML, or another profile Papyrus hosts — carries no SysML
  meaning: it is written as metadata when the document defines it, and preserved as a
  `MigrationMetadata::AppliedStereotype` marker otherwise ([below](#stereotype-markers)).
- A requirement's `id` and `text` tags are read in the profile's spelling and in the
  capitalized `Id`/`Text` some exporters write.
- Multiplicity follows UML's defaults: an omitted bound is 1, and a bound element without a
  `value` is 0.
- A type referenced by `href` is a `ScalarValues` type only when the href points into the UML
  or SysML primitive libraries — by a plain fragment (`PrimitiveTypes.xmi#Real`), a dotted one
  (`SysML.xmi#SysML_dataType.Real`), or an opaque id whose qualified name the tool records
  beside it (MagicDraw's `referentPath`) under a standard library root, out of a module named
  for that library (`UML_Standard_Profile.mdzip`). A tool library's own
  machine-level datatypes (`float`, `double`, `int`, `long`, `short`, `byte`, `boolean`) are
  written as `Real`/`Integer`/`Boolean` and reported as approximations; a used project's own
  `Real` stays external, even when the project's top package borrows a library's name.
- A constraint block's properties are its parameters, `in attribute`s when typed by a value
  type and `in ref part` / `in ref item` when typed by a block or signal, whether the tool
  stores them as UML Properties or (as MagicDraw does, under a «ConstraintParameter» marker) as
  UML Ports; a `private` or `protected` parameter is written public, since the owning block's
  binding connectors reach it from outside, and the report notes the dropped visibility.

## Mapping

OMG's own [SysML v1 to v2 transformation model](https://www.omg.org/spec/SysML/20250201/SysMLv1Tov2.xmi)
enumerates the official mappings as classes; [the transformation census](../project/sysml-v1-transformation-census.md)
ties each of its mapping classes to the code that carries it out (or records why it does not).

| SysML v1 | SysML v2 | Verdict |
|---|---|---|
| Model, Package | `package` — a root Model is `package <ModelName> { … }` holding everything the Model owns, as the OMG transformation maps it; a Model with no name is named after the file, which its report note says | mapped |
| «Block» Class | `part def` | mapped |
| Plain UML Class | `occurrence def` | mapped |
| Actor | `part` usage — one element per actor, a role a connection can join, which v2 writes as a usage rather than a definition; each use case associated with it declares an `actor` parameter subsetting that one usage, and the association is a `connection` from the usage to the parameter | mapped |
| «InterfaceBlock» | `port def` | mapped |
| «ValueType» DataType, PrimitiveType | `attribute def` (`Real`/`Integer`/`Boolean`/`String` for the SysML primitives) | mapped |
| Signal | `item def`; properties typed by it are `item` / `ref item` | mapped |
| Enumeration and its literals | `enum def` | mapped |
| «ConstraintBlock» | `constraint def` with its parameters; one generalizing another first restates the general's parameters as `in attribute :>> name;`, since an own parameter would redefine the general's at its position (KerML 8.4.4.6) | mapped |
| Constraint owned by a block (an owned rule) with a Boolean specification | `constraint def 'Positive mass' { ... }` nested in the block, whose result expression is the specification, and `assert constraint 'positive mass' : 'Positive mass';` asserting it; the def's name is the rule's capitalized (a fresh one when a member bears it), an unnamed rule's usage stays unnamed; when the specification reads the block's features the def takes them through `in ref context : Vehicle[1];`, which the usage binds with `in ref :>> context = this;`, and the expression reads `context.mass > 0`. A rule of a constraint def, an operation or a behavior reads their parameters, which no context parameter reaches, so it stays `assert constraint <name> { <expr> }` inline | mapped |
| «Requirement», «AbstractRequirement» | `requirement <id>` usage with `doc` holding the text (a usage, as a tool's users draw one, so a satisfy, verify or refine joins it directly and a nested requirement is a subrequirement); any tool-specific requirement kind applied beside it as a comment | mapped |
| «TestCase» | `verification def` | approximated: its behavior is not migrated |
| InstanceSpecification of a block, of a constraint block, of an item, of a plain class | `part`, `constraint`, `item`, `occurrence` usage typed by its classifiers, with its slots as nested features — one element per instance, as the OMG transformation writes it | mapped |
| InstanceSpecification of an interface block | `port` usage typed by it; an instance classified by an interface block beside a block is a `port` of the interface block alone, the block noted, since a port is typed by no part def | mapped / approximated |
| Slot of a value property | `attribute :>> x = value;` | mapped |
| Slot of a part, item, port or constraint property holding one instance | `part :>> x = 'the instance';` — `ref` when the property is | mapped |
| Slot of a part, item, port or constraint property holding several instances | `part :>> x = ('the first', 'the second');` | mapped |
| InstanceSpecification of a value type | `attribute` typed by it, holding its slot values | mapped |
| InstanceSpecification of an actor, of a use case or of a requirement | `part`, `use case` or `requirement` usage subsetting the classifier's usage (`part alice :> Driver;`): the classifier is a usage once migrated, so the instance is one of it rather than typed by it | mapped |
| InstanceSpecification naming no classifier, under a `SimulationConfig`'s `resultLocation`, whose slots are of features of one lineage of blocks ending in the configuration's target classifier or a general of it (a simulation tool's result snapshot) | a `part` usage typed by the most special of those blocks, with its slots; the note says which owner classified it and for which configuration | mapped |
| InstanceSpecification naming no classifier, anywhere else, or under a `resultLocation` with slots of features of blocks that are no one lineage or none the target is of | comment | **unmapped** — nothing classifies it; under a `resultLocation` the note says which owners its slots have and why they type no snapshot |
| Slot contradicting its feature (more values than the multiplicity allows, a repeated value of a feature written unique — declared so in v1, or written without its `nonunique` by the rule above — a feature of a classifier the instance is not written to be typed by, an instance that is not of the property's type, a part where an attribute is due, a value outside the document) | comment | **unmapped** |
| Property without a type | the usage MagicDraw's marker names — «ValueProperty» `attribute x;`, «PartProperty» `part x;`, «SharedProperty» or «ReferenceProperty» `ref x;`, «ConstraintProperty» `constraint x;` — the marker itself not written; one whose default is an instance, `ref x default = 'the instance';` | mapped |
| Property without a type or marker | `part x;` when its aggregation is composite, `attribute x;` otherwise | approximated |
| Property whose default is an InstanceSpecification of a block | `default = 'the instance'`, the instance being a usage; a usage whose type the instance is not an instance of keeps its types and the default is a comment | mapped |
| Literal default on a value type with no scalar base (a structured value type, an enumeration) | comment | approximated |
| Real literal on an `Integer`/`Natural` feature, numeric string on a scalar feature | converted to the feature's scalar | mapped |
| Constraint whose specification is a literal, instance or opaque body yielding no Boolean (an integer, a real, a string spelling no `true`/`false`, an enumeration literal) | comment naming the value and the Boolean the constraint yields | **unmapped** — no v2 checker accepts a constraint body of another type; a string `"true"`/`"false"` is written as the Boolean it spells |
| Constraint whose specification is a `uml:Expression` tree with no symbol at any node and, as leaves, only `InstanceValue`s naming no instance (a tool's presentation constraint on a document, a Cameo Collaborator marker) | nothing: the tree spells nothing | skipped — notation only; a tree with a symbol, or a leaf naming an instance, is translated or refused like any other expression |
| Association with a name, «AssociationBlock» | `connection def`; an association to an Actor also has its one usage, `connection <name> : <Def> connect <actor> to <use case>;` between the actor's `part` usage and the `use case` usage, hosted by the nearest package holding both — the connection joins the use case usage because the def's end subsets it (a connection end at the use case's actor parameter would inherit from both `Part` and `UseCase`); the use case still declares the `actor` parameter | mapped |
| Anonymous association (other than one that only backs a value property, below) | a `connection def` named after its end types (`WheelToCar`, marked `MigrationMetadata::SynthesizedName`), plus its one usage, `connection 'wheel to car' : WheelToCar connect wheel to car;` between `part` usages of the two end types, hosted by the nearest package holding both and written only for this connection; an end a class owns crosses the property it is written as, `end wheels : Wheel crosses car.wheels;`, where that is sound — a `private` or `protected` property so crossed is written visible, as one a connector reaches is; an end the association owns carries its multiplicity as the cross multiplicity, `end [0..*] ref car : Car;` | approximated — the name is made up; the entry also says which end crosses nothing and why (the opposite end is untyped, the end's type is not written or is an actor written as a usage, the association is not binary, the property is not written in the opposite end's type), or why no connection joins the end types |
| Anonymous association that only backs a value property or constraint parameter: one member end is the property, written as an `attribute` of its owner, the other an end the association owns, typed by that owner, and the association has no name and no stereotype (how MagicDraw backs a «ConstraintParameter» port or a value property with its type) | nothing: the property is its whole content, and a value is not a referent an association could link; a block definition diagram line from the block to the value type is drawn by the tree rendering as the feature's edge, which carries no `DiagramLayout::Route`, so the line's route is reported `not written` | skipped — notation only, with the reason "the association only backs `Block::prop`, which is written as a feature"; the same shape backing a `part` property is a composition and stays a `connection def` as above |
| Value property | `attribute`, with multiplicity and default | mapped |
| Composite part property | `part` | mapped |
| Property with `isOrdered` / `isUnique="false"` | `ordered` / `nonunique` after the multiplicity — except `nonunique` on a usage that must be unique: one that implicitly subsets a unique library feature (a composite `part` or `item` in a part or item, `Items::Item::subparts`/`subitems`; a composite `action` in an action, `Actions::Action::subactions`, or in a part, `Parts::Part::ownedActions`; likewise `substates`, `subcalculations`, `subcases`, `ownedPorts`, `suboccurrences`…), or that redefines or subsets a feature written unique. The target is the one `ImplicitSubsettings` gives the written usage, its uniqueness read from the bundled library, so an `attribute` (`Base::dataValues`) and a `ref part` (no implicit subsetting) keep `nonunique`. The modifier is dropped and the entry notes which unique feature forbade it | mapped; approximated when `nonunique` is dropped ("nonunique is not written: …") |
| Reference property (no aggregation) | `ref part` | mapped |
| Undirected part or item property of an «InterfaceBlock» | `ref part` / `ref item`; a port owns no composite parts | approximated |
| Shared aggregation | `ref part` | approximated |
| «ConstraintProperty» | `constraint` usage | mapped |
| Redefinition | `:>>` | mapped |
| Generalization | `:>` | mapped |
| Port, «ProxyPort», «FullPort» typed by an InterfaceBlock / Block | `port`, `~` when conjugated | mapped |
| «FlowPort» typed by a value type | `port` holding one `in`/`out`/`inout` attribute | approximated |
| «FlowProperty» | directed `attribute`/`item` in the port def | mapped |
| `private` feature reached from outside by a connector, a slot, a redefinition, a subset, an expression or the end of a connection def that crosses it | visibility dropped so the reference resolves; the report names the reacher — a connector or slot that is itself left as a comment reaches nothing | approximated |
| `private`, `package` or `protected` packaged element (a block, value type, enumeration…) | visibility dropped: a v2 private member is out of reach of every other package, which v1 tools do not enforce, so an import brings it in | approximated |
| Property or port sharing the name of an inherited feature without redefining it | `:>>` the inherited feature when both are the same kind of usage; otherwise the collision is reported and left | approximated |
| Connector, nested ends | `connect a.b to c.d`; a resolved single-segment `NestedConnectorEnd.propertyPath` takes precedence over `partWithPort` | mapped; approximated when both references resolve to different parts, with the connector-end ID, both part IDs and emitted path in the report |
| Connector realizing item flows, carrying nothing of its own (no name, type, comment or stereotype), every item flow writable | its flows alone, `flow f of Item from a.p.x to b.q.x;` per item flow, no `connection`: a flow is itself the connection between the two ports, and a renderer draws one line where the tool drew one connector; the diagram's route and the view's `expose` go on the flows, and the report says the connector was written as its flows | mapped |
| «BindingConnector» | `bind`, or `binding name bind` when named | mapped |
| InformationFlow / «ItemFlow» over a connector | `flow f of Item from a.x to b.y`, named after the item flow (a name a sibling member holds is numbered, `'f 2'`; an anonymous item flow stays anonymous unless a diagram shows a connector written as its flows, which names it after the connector's ends and marks it `SynthesizedName`), from the end standing for the flow's source to the one standing for its target: the end whose role it is, whose path names it or a part typed by it (a flow a tool draws between parts or blocks), or the connector's own port when it is the connector's owner | mapped |
| «Satisfy» | `satisfy requirement … :> <requirement> by …` in the satisfying usage's owner | mapped |
| «Verify» from a test case | `verify` in the verification def | mapped |
| «DeriveReqt» | `connection … :> RequirementDerivation::Derivation` | mapped |
| «Allocate» | between different bodies, an `allocation def 'A to B'` whose ends redefine `source` and `target`, typed by the definitions that own the endpoints; a feature endpoint is chained in `allocate source.x to target.y`, and a definition endpoint is just `source` or `target`. When both endpoints are features of one definition body, or both are package features (the usage an instance specification migrates to is one), it stays `allocate a to b` in that body. A feature owned by a package cannot type an allocation end and keeps a noted dependency | mapped, except for an endpoint owned by a package that needs the noted dependency fallback |
| «Allocate» whose feature endpoint has no enclosing written definition, such as a package-owned feature paired with an endpoint from another body | `dependency a to b`, with a note naming the endpoint the allocation ends cannot type | approximated |
| «Allocate», or another dependency, whose end is an activity node written only as a placeholder (a call that is not migrated) | the relationship is written to the placeholder; the pair ending there counts as failed when its end is not migrated, so the note gives the final tally of pairs written and names the end | approximated when another pair is written, **unmapped** when none is |
| «Refine» | `connection '<Client> refines <Supplier>' connect <client> to <supplier>;` between usages of its ends (an actor's `part`, a `use case`, a `requirement`, or a `part`, `action`, `occurrence` or `item` usage written for the definition in its package), other metadata in its body — a line a diagram draws, named by its kind since the standard `Refinement` metadata annotates only a dependency and a comment would be a note. A «Refine» whose end is no such element stays a `dependency` carrying `@ModelingMetadata::Refinement` | approximated |
| «Trace», «Copy», other stereotyped dependencies | plain `dependency` named by its kind, `dependency 'A traces B' from A to B`, carrying `@MigrationMetadata::AppliedStereotype { stereotype = "Trace"; }` (default output only; under `-strict` the name alone carries the kind); a named relationship keeps its name ([below](#stereotype-markers)) | approximated |
| A user stereotype specializing a standard one («Org Requirement» :> «Requirement», or one specializing «Block», «ValueType», «Satisfy», «Verify», «Refine», «Trace», «DeriveReqt», «Allocate», …) | the standard stereotype's v2 form above, its tags read as the standard ones (`Id`, `Text`, …), plus a `@Profile::'Org Requirement' { … }` usage holding the user-added tags | as the standard form |
| Comment, Documentation | `doc` (first) / `comment`, HTML tags stripped and the cross-references in it read as plain text ([below](#cross-references-in-documentation)) | mapped (approximated when a reference is dangling or stale) |
| User profile | `package` holding its stereotypes and the enumerations and value types they use | mapped |
| User stereotype | `metadata def`, `:>` the defs of the user stereotypes it specializes; tag definitions `attribute name : String|Integer|Real|Boolean|<enum def>` or `ref name` for element-typed ones, with the v1 multiplicity; `base_*` extension ends and the `Extension`s written as nothing | mapped (a general outside the document, or closing a cycle: approximated) |
| User stereotype application, on an element, property or relationship the document defines the stereotype of | `@Profile::Name { tag = value; }` in the element's body (`@Profile::Name;` without tags); strings, numbers and booleans as literals, enumeration literals by name, element references by the written element's name — a definition cast to its metaclass, `owner = Acme meta SysML::PartDefinition;`, since a type is not a value a feature can hold, and an activity written as its block's action usage likewise, `runs = Ctl::run meta SysML::ActionUsage;` — HTML-bodied text as plain text; a tag the stereotype does not define, or a value not of the tag's type, a comment | mapped (a value kept as a comment: approximated) |
| Stereotype applied from a profile the document does not define (a used project not in the archive, an unknown namespace) | recorded by an `@MigrationMetadata::AppliedStereotype { stereotype = "Name"; profile = "<namespace>"; tags = ("tag = value", …); }` marker on the element (a `// applied stereotype «Name»: tag = value` line comment under `-strict`); the report names the namespace | mapped, noted |
| «AdjunctProperty» whose `principal` is a connector, a call action, an object node, a variable, a parameter, a submachine state or an interaction use the migration writes as a usage, owned by the property's owner or a classifier it specializes, and typed as the property is or more specifically | nothing of its own: the property and its principal are the one usage written for the principal, which keeps the principal's name, kind, type and multiplicity, and every reference to the property — an association end, a connector end, an allocation, a diagram's exposure and layout — names that usage; see [Adjunct properties](#adjunct-properties) | mapped |
| «AdjunctProperty» the collapse does not cover — no `principal` in the document, a principal of another kind, one owned elsewhere, one typed otherwise, or one written as no v2 usage | the usage the property would be without the stereotype, beside whatever its principal is written as, with the application kept as an `AppliedStereotype` marker naming the principal; the note says which condition failed | approximated |
| SysML stereotype the migration gives no v2 form («ParticipantProperty», «moe», «objectiveFunction», a «ConstraintParameter» outside a tool's customization profile, …) | recorded by the `@MigrationMetadata::AppliedStereotype` marker as above, `profile` naming the SysML namespace; the note says it is a SysML stereotype without a v2 form rather than one from an undefined profile | mapped, noted |
| MagicDraw's property-kind markers — «ValueProperty», «PartProperty», «SharedProperty», «ReferenceProperty», «ConstraintProperty» on a UML Property, and «ConstraintParameter» on a constraint block's parameter — recognised by the provenance of their profile (`magicdraw.com` or `nomagic.com`, under `/spec/Customization/`), carrying no tag, on a property whose usage keyword (`attribute`, `part`, `ref part`, `constraint`, `in …`) already says the kind | nothing: the declaration stays one line. A same-named stereotype from any other profile, a marker carrying a tag, or one on a property written as another kind (a «ValueProperty» on a block-typed part) is kept as above | mapped |
| SysML stereotype tags without a v2 form (`Block.isEncapsulated`, `ValueType.unit`, …) | recorded among the `tags` of the element's `@MigrationMetadata::AppliedStereotype` marker (a `// applied stereotype «Name»: tag = value` line comment under `-strict`) | approximated |
| Two members of one namespace with the same name (UML allows it, v2 does not) | the later one renamed `Name 2`, a state, pseudostate or history a machine's region puts beside its attributes included, as is a written connection point of a state whichever region a tool listed it in, while one written as no member takes no name; a connection end named like a member of its connection def renamed `name2` | approximated |
| Anonymous property with no v2 type | a `ref` named after its type, or `unnamed` | approximated |
| Multiplicity bounds that are not natural numbers (a tool's `492x21` array dimensions) | omitted | approximated |
| `NaN`/infinite real literals | comment | approximated |
| References to ids the document does not define | the resolvable ends are written; the missing ids are named in the report | approximated |
| OpaqueExpression defaults and constraints | copied verbatim when it parses as a v2 expression and every name it uses is a written element visible where it is written (a parameter, an inherited feature, an enclosing member); a JavaScript or English body is translated through the [opaque-language subset](#the-opaque-language-subset) when every name resolves the same way (`V = R * i` → `V == R * i`, `java.util.Collections.max(s)` → `RealFunctions::max(s)`); a body outside the subset stays a `comment` and the report names the offending token | mapped / approximated |
| UML Expression, StringExpression (a constraint's specification, a default, a slot value) | the operator tree lowered to a v2 expression: arithmetic (`+ - * / %`, unary minus), comparison, `and`/`or`/`not` — each spelled as its sign or its name in any case (`Plus`, `Equal`, `Not`) — a literal, an enumeration literal or instance the scope can name, a feature reference (a bare symbol, or an ElementValue naming a feature the scope reads under that name), and a call whose symbol is in the [opaque-language subset](#the-opaque-language-subset)'s function table (`max` → `RealFunctions::max`, `Power` → `**`); a JavaScript or Java opaque operand is read through the same subset in its own language | mapped |
| UML Expression with an operator outside that set (`xor`, string concatenation, a call not in the table, an operand in a language the subset does not read, an ElementValue naming nothing or an element the scope does not read under its name) | comment naming the tree and the construct refused | **unmapped** |
| UML Interface | `port def` | mapped |
| InterfaceRealization from a plain class | the `occurrence def` specializes the interface's `port def` | mapped |
| InterfaceRealization from a block | a `port` of the `part def` typed by the interface's `port def` — reused when the block already owns one so typed, otherwise added under the interface's name; a `part def` cannot specialize a `port def` | approximated |
| InterfaceRealization from an «InterfaceBlock» | `port def :> <Interface>` | mapped |
| InterfaceRealization whose interface is not written (outside the document, library content) or whose client becomes neither a part def nor a port def | comment naming why | **unmapped** |
| UseCase (whatever incidental stereotype a tool applies to it) | `use case` usage — one element, as in v2 use case models, which a connection can join; its UML `subject` is a `subject` usage, written first as v2 requires (`subject;` when the use case has actors but no subject; v2 admits one per case: a second is a `ref part` with a note); each association to an Actor is an `actor` parameter after the subject, `actor <end name or actor name> [<multiplicity>] :> <Actor>;` subsetting the actor's one `part` usage, with the end's multiplicity (made unique in the use case and marked `MigrationMetadata::SynthesizedName` when the end is unnamed), and a `connection '<Actor> to <Case>' connect <actor> to <case>.<parameter>;` in the nearest package holding both, which a use case diagram draws; an actor end the use case owns is that `actor` parameter itself, named after the actor when it is anonymous, which the connection joins by its name (a port the use case owns stays a port, and the use case gets a parameter besides); a `classifierBehavior` is performed as in a block | mapped |
| Include | `include <Included>;` in the including case and `connection '<Including> includes <Included>' connect <including> to <included>;` between the two cases, which a diagram draws | mapped |
| Extend, ExtensionPoint | `connection '<Extending> extends <Extended>' connect <extending> to <extended>;` between the two cases, the extension points and condition as the connection's `doc`; v2 has no `extend` | approximated / **unmapped** (extension point) |
| Include, Extend whose other case is not in the document | comment | **unmapped** |
| Property typed by a UseCase | `ref use case x :> <Case>;` | approximated |
| «View» Class | package-level `view <Name>` usage (v2 admits `expose` in a usage alone): `satisfy <Viewpoint>` for its `viewpoint` tag and its «Conform» generalizations and dependencies; `expose` members for its «Expose» dependencies; its «View» property typed by another view a nested `view x :> <Other>;`, `ref` when not composite | mapped |
| «View» Package | `view <Name>` usage holding the package's members | approximated |
| «View» whose `viewpoint` tag or «Conform» names a viewpoint that is not written, or a view a nested view's feature of an inaccessible definition | the view without that `satisfy`/subsetting, the reason in the report | approximated |
| «Expose» Dependency | `expose <Supplier>;` in the client view — `expose <Package>::**;` for a package, since v1 exposes its contents | mapped |
| «Expose» whose supplier is a diagram, by id or by an `href` whose fragment is the diagram's id | `expose <View>;` naming the view the diagram is written as (see [Diagrams](#diagrams)), qualified from the client view's body | mapped |
| «Expose» whose supplier is outside the document or not written (a diagram no written element can hold included), or whose client is not a view | comment | **unmapped** |
| «Conform» Generalization, Dependency | `satisfy <Viewpoint>;` in the view | mapped |
| «Conform» whose client is not a view or whose supplier is not a viewpoint | comment | **unmapped** |
| «Viewpoint» Class | package-level `viewpoint <Name>` usage: `purpose`, `language`, `method` and `presentation` tags in a `doc`; each `stakeholder` tag a `stakeholder x : <Stakeholder>` usage; each `concern` tag and each `concernList` comment a `frame concern { doc /* … */ }`, or `frame <concern>;` where the comment is written as a concern usage elsewhere; such a frame takes the referenced concern's name as its own (KerML 8.3.3.3 `Feature::effectiveName`), so where two framed concerns share a name, or one is named like a stakeholder of the viewpoint, the frame is written in the grammar's named form `frame concern <name> ::> <concern>;` under a name fresh in the viewpoint, listed in its `SynthesizedName` marker, keeping the viewpoint's memberships distinguishable (KerML 8.3.2.4.5); a stakeholder or concern id that is not in the document is named in the report | mapped / approximated |
| «Stakeholder» Class | `part def`; the OMG standard library bundled here defines no `Stakeholder` base definition, so nothing is specialized; the `concern` tag stays in an `AppliedStereotype` marker | approximated |
| Activity | `action def` (see [Behaviors](#behaviors)); a block's `classifierBehavior` is also performed by a `perform action` usage of the `part def` | mapped |
| Activity a block owns whose body reads or writes a feature of the block — an attribute, port or part, a «Probability» property, a port a signal arrives at, an operation of a part it calls, or another such activity — where every call of it reaches a usage of the block | an `action` usage of the `part def` carrying the body, named as a usage (`Run` → `run`), so the body runs on the object and reaches its features, which a definition nested in the block cannot; the classifier behavior `perform action run { … }`; a call from another behavior of the block `perform action x ::> run;` (`::> part.run` from a swimlane's part), a reception's method `perform action run ::> 'apply Level' { in value = receive.setLevel.value; }`; the report names the usage (see [Behaviors](#behaviors)) | mapped |
| Parameter, ActivityParameterNode | `in`/`out`/`inout` parameter of the `action def`; a `return` parameter is `out`; the parameter node's flows bind the parameter | mapped (return: approximated) |
| InitialNode, ActivityFinalNode, FlowFinalNode | `first start then …`; `action x terminate;`; the token ends where a flow final does | mapped |
| ForkNode, JoinNode, DecisionNode, MergeNode | `fork`, `join`, `decide`, `merge`; a node several edges leave or reach without a control node gets one written for it | mapped (implicit fork/join: approximated) |
| CallBehaviorAction | `action x : Def;` with `bind`/`flow` for its pins; a call of no behavior whose only content is a duration is a leaf step, the wait written for it; a call of a state machine or of a behavior with no v2 declaration | mapped (a leaf step: mapped, "a step with a duration and no further behavior") / **unmapped** |
| CallBehaviorAction naming no behavior, with pins | a declared stub, `action x { in a : T; out r : U[0..1]; }` — its pins its parameters, typed and bounded as the pins are, in the same successions, forks and joins as a bare step; the flows into and out of them are written; each output pin is declared admitting no value, since nothing computes it; the note says the action computes nothing. A call whose `behavior` reference resolves to nothing in the document is not a stub: it stays a placeholder | approximated (unresolved behavior: **unmapped**) |
| InputPin / OutputPin of a call, past the called behavior's parameters of its direction | the call keeps the parameters its callee declares, so no parameter is added for the pin, which is dropped with the flows through it; the note names the called behavior and its parameters of that direction. Only a stub naming no behavior declares parameters for its pins, having no parameter list of its own | **unmapped** (the pin and its flows; the call itself stays mapped) |
| CallBehaviorAction of an fUML or Alf library primitive (`fUML_Library.xmi#…`, `Alf-Library.xmi#…`, any date; or MagicDraw's `fUML-Library.mdzip#…` with the bundled copy or `referentPath` under the library's own root package) | the action with its pins, each result pin valued by the v2 library expression over the arguments, `out result : ScalarValues::String = StringFunctions::'+'(x, y);`; see [the table](#calls-to-the-fuml-and-alf-libraries) | mapped / approximated (the note says where v2 differs) / **unmapped** (no v2 equivalent: the note says which) |
| CallOperationAction | `perform action x ::> target.op;` when the target pin's value is an object whose type owns the operation, or when `onPort` names a port a connector of the caller's block joins to a part that owns it (a port of the target itself names it); when a flow feeds the target pin with another object — an activity parameter, a fork, another action's output — `action x { in target : Owner; perform action op ::> target.op; }`, the pin a parameter typed by the block and the flow into it written, so the call runs on the object the pin holds (`action x : Owner::Op { in ref :>> context = target; in target : Owner[1]; }` for an operation kept as an `action def`); a target created by a `CreateObjectAction`, which is not migrated, leaves that pin empty and the note says so; when no object receives the call — no flow into the target pin, a target whose type has no such operation, an `onPort` no connector resolves — a block's operation leaves an empty step declaring the call's pins, and an operation kept as an `action def` leaves `action x : Owner::Op;`, which runs in the caller's context; the report says which and why | mapped / approximated (unresolved target: the reason names it) |
| ControlFlow | `first a then b;`, `if <guard>` when the guard parses and resolves as a v2 expression or translates from JavaScript or English (`i >= Retries`, `GS_Found`, `not Found and i < 3`, `TRUE`) through the [subset](#the-opaque-language-subset); otherwise the guard text as a comment and the edge unguarded, the report naming the token refused | mapped / approximated |
| «Probability» on the edges out of a decision, a number | `first d then x { @Stochastic::Probability { p = <value>; } }`; constants not summing to 1 are scaled by their sum; a value outside `[0, 1]` leaves the decision unweighted | mapped / approximated |
| «Probability» naming a property (by name or `xmi:id`) visible from the activity — its own, or one of the block whose classifier behavior it is, inherited included — typed by a numeric value type and holding one value | `p = <property>;`, a reference the run reads from the object performing the action when the decision is reached, checking then that it lies in `[0, 1]` and the branches sum to 1 | mapped |
| «Probability» naming a property that is not visible, private to another block, not numeric, or of a multiplicity other than one; naming an element that is no property; or no property or number at all | the decision is written unweighted; the note says what the tag names and why it is no weight | approximated |
| Edge out of a weighted decision carrying no «Probability» | weighted with its share of what the marked edges leave of 1 — a constant, or `1.0 - <property>` read when the decision is reached | approximated |
| «Probability» from a profile other than the OMG SysML profile (recognised by its namespace, as every standard stereotype is) | no weight is read from it: the edge is treated as one carrying no «Probability»; the note names the profile the stereotype comes from | approximated |
| «SimulationConfig» (MagicDraw's SimulationProfile) | `action def` holding `@Simulation::Configuration { runs = …; draws = …; timeVariable = …; startTime = …; stepSize = …; timeUnit = …; parallelForks = …; }`, `part target : <the migrated executionTarget>;` and `perform action run ::> target.<its classifier behavior>;` (see [Run configurations](#run-configurations)); its remaining tags a comment | mapped |
| «SimulationConfig» whose `executionTarget` is absent, several, outside the document, not migrated, or written as something no part can be typed by; whose target has no classifier behavior, or one that is a state machine | the `action def` with its metadata and, where the target is written, its `target` part, performing nothing; the note says why | approximated |
| «SimulationConfig» `durationSimulationMode` that is none of `min`, `max`, `average`, `random` | kept among the tags of the `AppliedStereotype` marker | approximated |
| Result snapshots of a «SimulationConfig» (the instances under its `resultLocation` packages classified — by name or by their slots — by its target's classifiers, recording no other values of the features the target's slots set) | the usages above, and one row per snapshot in the JSON `-migration-results` writes, its numeric slots by defining feature; a slot holding no one finite number a float64 spells exactly, and a feature two slots hold numbers for, are counted in the configuration's notes | mapped |
| Generalization of MagicDraw's `MonteCarloAnalysis` (the analysis pattern of the SysML customization module, recognised by the module's provenance — a user's own block of that name is an ordinary block) | the block's `part def` without that general, and beside it `analysis def '<Block> Monte Carlo' :> Simulation::MonteCarlo` with the part def as `subject`, `perform action run ::> <subject>.<its classifier behavior>` and `attribute :>> observed = <subject>.<the value bound to Mean>` (see [Monte Carlo analyses](#monte-carlo-analyses)) | approximated: the block is split into a part def and an analysis def |
| «BindingConnector» of a value property to `MonteCarloAnalysis::Mean`, `::Deviation`, `::N` or `::OutOfSpec` (the connector's owner inheriting the pattern) | the analysis def's `observed` (from the `Mean` binding) and one `return`/`out` per statistic — `return Mean : Real = mean;`, `out Deviation : Real[0..1] :>> deviation;`, `out N : Natural :>> runs;`, `out OutOfSpec : Natural :>> outOfSpec;` — `Real` for `Mean` and `Deviation`, the bound value's scalar for `N` and `OutOfSpec`; a note says when that is not the value's own type; a parametric diagram showing the connector exposes that member and routes the `Mean` binding along `observed` (see [Monte Carlo analyses](#monte-carlo-analyses)) | mapped / approximated |
| «BindingConnector» to another statistic of `MonteCarloAnalysis`, to a value of no numeric type, one of several binding the same statistic, one whose owner does not inherit the pattern, or to a statistic other than `Mean` where nothing is bound to `Mean` | comment naming the statistic and the reason | **unmapped** |
| Slots of `MonteCarloAnalysis::N`, `::Mean`, `::Deviation`, `::OutOfSpec` in a result snapshot | `analysis 'Monte Carlo' : '<Block> Monte Carlo' { subject :>> <subject> = '<the snapshot>'; out :>> runs = …; out :>> mean = …; … }` in the snapshot's usage, and the snapshot's `"statistics"` in the sidecar | mapped |
| ObjectFlow | `succession flow of T from a.out to b.in;` (T the source pin's type, no `of` when it is untyped), which orders `b` after `a` and delivers the value `a.out` holds when `a` completes; `flow a.out to b.in;` where another edge already orders them or the flow carries its value only, and into a «stream» parameter, which UML streams;, or `bind` to a parameter; each producer-pin pair is written once however many edges carry it; a flow from or to an action that is not migrated, or from an output pin a translated opaque body never assigns, is a comment | mapped / approximated |
| ObjectFlow with a guard | `first a if g then f; succession flow f of T from a.out to b.in;`, the guarded succession leading to the flow itself (named `'a.out to b.in'` when the v1 flow has no name), so the value moves and `b` is ordered only when `g` holds; into an action entered through a timing stamp or a structured node, `first a if g then` that entry beside a `flow` carrying the value; a guard of literal `true` is no guard, so the flow is an unguarded `succession flow` | mapped |
| ObjectFlow into or out of a fork, join or merge | the node declares `in ref inputObjectN` for the Nth object flow into it and `out ref outputObjectN` for the Nth out of it — `out ref outputObject1 = inputObject1;` at a fork, `= (inputObject1, inputObject2)` at a join (`nonunique`) or merge — and the flow names the feature, `succession flow of T from a.y to f.inputObject1;`; the runtime holds the value at the node until a token passes it, a fork copying it to every output, a join gathering one of each input, a merge passing on the one that arrived with the token; a node whose flows lead to or from an end no flow may name (a pin of an unmigrated action, a node of a structured activity node the flow enters from outside) keeps them routed from their sources to the pins the node leads to | mapped / approximated |
| Edge `weight` | not written: every measured weight is UML's default 1, which a succession already means, and the `SysMLv1Library::ActivityEdgeData` metadata the transformation names is not bundled | — |
| SendSignalAction | `action x send new Sig(args) to <target>;`, `via <port>` when `onPort` is set; the target is read from the target pin's flow: `this`, `context.part` inside a definition or bare `part` inside a usage, where a structural read feeds the pin, else the pin itself (`in target;` bound to what feeds it, an activity parameter or another node's output), which the runtime evaluates to the object it holds | mapped / approximated |
| SendSignalAction whose argument pin may hold no value — fed by a parameter or pin declared admitting none, or by the output of a call that may produce none — where the signal's attribute is declared `[1]` | the send as written, the argument passed; the note on the send says the pin admits no value the signal's attribute, declared holding one, cannot, and that a run reaching the send with none stops at it with a multiplicity error — where v1 ran on, since UML enforces no slot's multiplicity on a signal instance — so that the stop names the v1 value the migration could not write (the parameter's or pin's own note says which) | approximated |
| SendObjectAction | `action x { in request[1]; in target[1]; send request to <target>; }`, `via <port>` when `onPort` is set; the target is read from the target pin's flow as a SendSignalAction's is, and the object the request pin holds is sent; with no request pin, nothing is sent and the action stays a placeholder | mapped / approximated (unresolved target or port: the reason names it) / **unmapped** (no request pin) |
| StartObjectBehaviorAction, StartClassifierBehaviorAction | a placeholder action keeping its pins and its place in the flow: a v2 object's exhibited states and performed actions start when the object does, and no v2 action starts them later | **unmapped** |
| AcceptEventAction | `action x accept p : Sig;` (signal trigger), `accept after <d> [SI::s]` (relative TimeEvent), `accept when <cond>` (ChangeEvent) | mapped |
| AcceptEventAction on an absolute TimeEvent (`when` is an instant, not a duration) | `accept at <instant>`, the instant a `Time::TimeInstantValue` attribute of the `action def` when `when` is a number with a time unit or an expression that resolves; otherwise a comment | approximated (the instant is read on the simulation clock, which starts at 0) / **unmapped** |
| OpaqueAction, ValueSpecificationAction, ReadStructuralFeatureAction, AddStructuralFeatureValueAction | `assign`/`out result = …` when the body parses as a v2 expression whose names resolve, or is a JavaScript body of the [subset](#the-opaque-language-subset): `i = 1; GS_Found = true;` is a sequence of `assign` statements, `i += 1` an assignment of `i + 1`, `var t = 0` a local `attribute`; names resolve against the action's own pins first, then the swimlane's represented object, then the activity, then the owning block; a `ReadStructuralFeatureAction`'s `result` keeps its pin's multiplicity (`out result[0..*] = object.entries;`), so a feature holding none or several is read as it is declared; otherwise the body as a comment inside `action x { }` naming the language and the token refused | mapped / approximated |
| DurationConstraint on an action | a wait before the action: `accept after lo [SI::s]` when the interval is a point, `accept after RandomFunctions::uniform(lo, hi) [SI::s]` otherwise; `1s`, `0.5 s`, `80ms`, `2 min`, `1 h` and `t = 1 minute 30 seconds` literals are scaled to seconds, and a bare number (`200`, a LiteralInteger, `t = 1500`) is in the simulation toolkit's default unit, the millisecond, with a note; a symbolic bound (`ditSetup s`, `setup * 2 min`) is an expression whose names resolve like an action body's, `accept after context.tcs.ditSetup [SI::s]`, one with no unit scaled from milliseconds, `context.settle * 0.001` | approximated (a tool's min/max/average/random mode is the run's `-draws` policy, which its configuration records) |
| DurationConstraint whose interval is open on one side (a min with no max, a max of `*`, a max with no min) | comment naming the bound it lacks | **unmapped** — every wait past the bound satisfies the interval, so no one delay stands for it; a MagicDraw document's min beside a max that is a duration with no expression is that tool's encoding of a one-valued `{60s}` and is written as its fixed wait, approximated |
| DurationConstraint whose bounds name nothing the activity can read | comment | **unmapped** — the note names the unresolved name |
| DurationObservation whose events are two nodes of one activity | an `attribute <name> : Real [0..1]` of the `action def`, stamped with `localClock.currentTime` when the first node starts and assigned the elapsed clock when the second ends (`assign T := localClock.currentTime - 'T start';`, guarded on the stamp having happened); one node observed is its own duration; an initial node's start is the activity's `start`, a flow final's or a control node no edge leaves the token's arrival before `done`; the attribute is one a run can `-observe`, and a run that does not reach both nodes leaves it without a value | mapped |
| DurationObservation reading the clock at the end of a node that is no action — an initial, final, flow final or control node has no end of its own | comment | **unmapped** — the note names the node |
| DurationObservation whose events are not nodes of the activity, or none, or name an element the document does not define; a DurationObservation or TimeObservation owned outside an activity; TimeObservation | comment | **unmapped** — the note names the events, or the owner |
| ActivityPartition | comment naming the partition, what it `represents` and its nodes; a name a body or guard in the partition uses is resolved against the represented property first and written through it, `context.tcs.i` inside a definition or `tcs.i` inside a usage, for a partition representing the part `tcs` (a nested partition through its enclosing ones, `context.tank.valve.open`; a partition representing the context block itself, `context.x`) | mapped when the partition resolved a name / approximated when nothing in it needed one, when `represents` is unset, names nothing the document defines, a property of no v2 type, or a classifier the activity does not run in |
| StructuredActivityNode, SequenceNode | `action x { }` holding the nested flow | mapped |
| ExpansionRegion, LoopNode, ConditionalNode | `action x { }` holding the body's flow once; the expansion, the loop test and the clause tests are not written | approximated |
| StateMachine | `state def` (see [Behaviors](#behaviors)); a block's `classifierBehavior` is also exhibited by an `exhibit state` usage of the `part def` | mapped |
| State, composite State, Region | `state`; the regions of an orthogonal state are sub-states of a `parallel` state | mapped |
| State with `submachine` | `state s : SubMachineDef;` — the referenced state machine's own `state def`, not inlined | mapped |
| Pseudostate initial, FinalState | `entry; then s;`, `done` | mapped |
| Pseudostate choice, junction | `#StateMachines::junction state x;` / `#StateMachines::choice state x;` — the StateMachines library's metadata spellings, which need the `private import StateMachines::*;` the migration writes into the enclosing package — a transient node the guarded transitions leave at once | mapped |
| Pseudostate fork, join | `fork x;` / `join x;` — the transitions out of a fork enter the states of several regions of a `parallel` state, those into a join leave them | mapped |
| Pseudostate shallowHistory, deepHistory | `#StateMachines::shallowHistory state x;` / `#StateMachines::deepHistory state x;` in the composite state; a transition targeting it re-enters the substate (the innermost substates) active when the state was last left, the history's own outgoing transition being its default | mapped |
| Pseudostate entryPoint, exitPoint on a state machine | a `state` of the submachine's `state def`; a transition into an entry point continues by the entry point's own transition, a transition out of an exit point leaves the submachine state | mapped |
| Pseudostate entryPoint on a composite State (`State.connectionPoint`) | a `#StateMachines::junction state x;` of the state, a transition into it written `then Work.x` by path; the runtime runs the state's entry behavior, then the junction's outgoing transition, then the target's entries, in one run-to-completion step. One whose outgoing transitions each start a different orthogonal region is `fork x;`; one no transition leaves is the state's default entry, and the transition is written to the state | mapped |
| Pseudostate exitPoint on a composite State | a `#StateMachines::junction state x;` of the state, a transition out of it written `first Work.x` by path; the runtime runs the transition into it (its source's exits, its effect), the state's exit behavior, then the outgoing transition. One reached from several orthogonal regions is `join x;`, left through when every region's transition has fired. A connection point a tool lists among a region's vertices belongs to the state all the same; a region listing nothing else is skipped, not written as a region of a `parallel` state | mapped |
| Entry point leading straight to an exit point of the same state, back to the state itself, out of the state, into a history pseudostate or to no target, or whose outgoing transition has a trigger, or several of whose outgoing transitions start the same region; an exit point reached from outside its state, one no transition leaves or whose outgoing transition has a trigger, leads back to the state or into it, into a history pseudostate or to no target, or one several regions reach that is also reached twice from one region, from the state's own local transition, or from a pseudostate; a connection point route into a history pseudostate | refused with the shape named | unmapped |
| Pseudostate exitPoint on a region, terminate | a transition into it is written to `done` | approximated |
| ConnectionPointReference on a submachine state | the transition is written to `s.<entryPoint>` / from `s.<exitPoint>`, the submachine's state named by its path | mapped |
| Transition between regions or nesting levels (source or target not a sibling) | the transition is written at the innermost common ancestor of its ends and names the far end by its dotted path, `Work.Run`; a local transition into a substate of its source is written external, so the composite state exits and re-enters | mapped (local into own substate: approximated) |
| `entry`, `doActivity`, `exit` behaviors | `entry action { … }` / `do action { … }` / `exit action { … }` inline when the behavior is owned by the state, `entry x;` / `do x : Def;` by reference otherwise | mapped |
| Transition | `transition first s accept Sig if <guard> do <effect> then t;`; several triggers are several transitions; a completion transition is `transition first s then t;`; the guard is the transition's `guard` child or the owned rule its `guard` reference names, and a `LiteralBoolean` guard whose value the file omits is `false`, the UML default | mapped (several triggers: approximated) |
| `entry`, `doActivity`, `exit` behavior or transition `effect` that is an Activity with no nodes | an empty action: `entry action x;` in a state, `do action x { }` on a transition, whose target follows on the next line | mapped (the note says the action is empty) |
| `entry`, `doActivity`, `exit` behavior or transition `effect` that is an Activity whose every action node is refused | the action, holding the flow and a comment for each refused node; the behavior runs nothing | approximated (each node: **unmapped**) |
| `entry`, `doActivity`, `exit` behavior or transition `effect` that is an OpaqueBehavior in a language the mapping cannot write | the action, holding the body as a comment | approximated |
| `entry` or `exit` behavior or transition `effect` that waits for the clock — an Activity with a duration constraint on itself or on one of its nodes that is written as a wait, an accept of a time event whose time is written, or a call it writes invoking an activity, or an operation whose method is an activity, that has one | the action as written; the note names the wait, since a v2 entry or exit action or transition effect is performed whole at the instant it is triggered and a run stops at the wait with a typed error (the `doActivity` may wait, and is not noted; a constraint or time event left as a placeholder is no wait, and is not noted either, nor is one in a behavior named by a call written as a placeholder or never firing, which invokes nothing) | approximated |
| Transition `effect` referring to a behavior owned elsewhere | `do action : Def` on the transition, the target following on the next line; the behavior's own `action def` is written once where it is owned | mapped |
| `entry`, `doActivity`, `exit` behavior or transition `effect` referring to a behavior that is not written, or is written as something no state runs (a StateMachine, for one) | comment in the state's body or before the transition (a `/* */` comment is admitted only where a member may appear, not between the transition's clauses); the state or transition is written without it | approximated (the state or transition: "its … is not run"; a behavior not written: **unmapped**) |
| Transition `effect` with `in` parameters | the accepted signal is named, `accept sig : Sig`, and each parameter typed by the signal (or a general of it), or the sole untyped one, is bound to it: `in p : Sig = sig;`; a parameter of another type takes no value | mapped (an unbound parameter: approximated) |
| State `deferrableTrigger` on a SignalEvent | the annotation `@MigrationMetadata::DeferredEvent { ref :>> signal : Sig; }` naming the deferred signal, and the standard encoding described under [Deferred signals](#deferred-signals): an `item` buffer the state's do action fills from an accept loop, its accept marked `#MigrationMetadata::DeferredKeeper`, while the state is active, substates included, which its exit action sends back to the object once the state is left; the same in both modes | approximated |
| State `deferrableTrigger` on a SignalEvent a transition out of the state itself accepts without a guard | the annotation alone by the routes the transition accepts by (all of them when its trigger names no port): in v1 the transition takes precedence over the deferral, so the signal is never kept there; a route the transition does not accept by, such as the object itself when the trigger names one port, keeps its accept loop. A transition on a general of the deferred signal accepts it too, as a v2 `accept` typed by the general does | approximated (the note names the transition) |
| State `deferrableTrigger` on a SignalEvent a transition out of the state accepts under a guard, or a transition out of a substate accepts, or a transition accepts a specialization of | the standard encoding: the signal is kept while the guard is false or the substate inactive, or when the occurrence is not of the specialization, the transition taking it otherwise | approximated (the note names the transition) |
| State `deferrableTrigger` on a SignalEvent the same state also defers a general of, or defers again by another trigger | the annotation alone by the routes the other deferral's accept loop accepts by: that loop keeps every occurrence of the signal already, and a loop of its own would keep each occurrence twice, the exit action then sending it twice | approximated (the note names the deferral that keeps it) |
| State `deferrableTrigger` on a SignalEvent, the state having an unguarded completion transition | the annotation and a comment: the accept loop that would keep the signal never completes, so the completion transition would never fire | **unmapped** |
| State `deferrableTrigger` on a SignalEvent, the state having an internal transition | the standard encoding; the self transition the internal one becomes exits and re-enters the state, so the exit action sends the kept occurrences to self and the restarted accept loop keeps them again | approximated (the note names the transition) |
| State `deferrableTrigger` on a SignalEvent, the state having only guarded completion transitions | the standard encoding; the accept loop never completes, so the completion transition never fires and the state leaves by triggered transitions alone | approximated |
| State `deferrableTrigger` on a SignalEvent a transition out of the state accepts without a guard, the transition leading into a `choice` or `junction` pseudostate, or into a vertex the migration refuses | only a transition the migration writes takes the signal: the migration writes the pseudostate and the transition in both modes, so the transition wins as above; a transition to a refused vertex takes none, so the deferral keeps the route | approximated (the note names the transition where it wins) |
| Internal transition (`kind = internal`) | a self transition of the state; faithful when the state has no entry, exit or do behavior and no substates (re-entry is not observable), otherwise the exit and entry run where v1 stayed in the state; one without a trigger is a comment, as a self transition would fire again on every re-entry | mapped / approximated / **unmapped** |
| `deferrableTrigger` on any other event | comment | **unmapped** — no v2 form |
| State `stateInvariant` | comment in the state's body quoting the constraint; the state is written with a body so the comment has a place | **unmapped** — no v2 form |
| Initial transition with a trigger or guard | the region's `entry; then s;`; each trigger and the guard are dropped and reported apart from the transition | approximated (the trigger, the guard: unmapped) |
| SignalEvent, ChangeEvent, relative TimeEvent | written where a trigger refers to them, as `accept Sig`, `accept when <cond>`, `accept after <d> [SI::s]` | mapped / approximated |
| SignalEvent whose signal no written send action of the document sends (neither it nor a signal specializing it, which the accept takes too; a send left as a placeholder performs nothing and is no sender), and a button of the tool's UI prototype posts (a «SimulationProfile» `SignalInstance` on a «Button» class naming the signal, or a signal specializing it, as its `element`) | the accept as written, on the transition or accept action; the trigger's note says that only the prototype posts the signal, which the migration does not write, so the accept waits for a message nothing in the model posts and a run stops there as a deadlock. A signal nothing at all posts is an ordinary accept, of a message from outside the model in the tool and here alike | approximated |
| Absolute TimeEvent a trigger refers to | `accept at <instant>` on the transition or accept action, the instant an attribute of the `state def`/`action def` typed `Time::TimeInstantValue` when `when` is a number with a time unit or an expression that resolves, read on the simulation clock, which starts at 0 | approximated (the clock's origin is the run's, not the calendar's) |
| Event (of any kind) no trigger refers to | — | skipped, counted as a model element nothing refers to |
| SignalEvent whose signal is not written, TimeEvent whose `when` is not a number with a time unit | comment; the transition that refers to it drops the trigger | **unmapped** — the reason names the signal or the time |
| Interaction | an `occurrence def` nested in the owning block (the SysML v2 sequence form the OMG mapping names): a usage per lifeline typed by the represented property's type — `ref part m : Motor { event occurrence spinReceived; then event occurrence spunSent; }` — holding the lifeline's event occurrences ordered by `then`, and a `message` per v1 message in occurrence order between the events it leaves and reaches, `message spin from c.spinSent to m.spinReceived;`; the block's `occurrence spinup : Spinup { ref part :>> m = drive.motor; }` binds each lifeline to the feature it stands for. A signal message carries the signal as its payload, `message go of goPayload : Go = new Go(n = 3) from … to …;`; a `synchCall`/`asynchCall` of an operation is performed at the receiving event, `event occurrence spinReceived { perform action spinCall ::> Motor::spin { in rpm[1] = 30.0; } }`, its arguments bound to the operation's `in` and `inout` parameters by name or position; a `reply` is a message carrying the call's result as its payload, `message spun of result : Real = m.spinReceived.spinCall.result from m.spunSent to c.spunReceived;`. The interaction's `in` parameters are attributes of the def, keeping their default values, which its occurrence usages bind; a «TestCase» interaction's are the `in` parameters of its `verification def` | mapped (a call message and a reply are approximated: a sequence states transfers, not assignments, so the attribute a reply's argument names is not assigned; an argument reading the owning block's features is left unbound, since the nested def has no access to them) |
| Lifeline | the usage above, typed by the represented property's type, `part`/`item`/`occurrence` by the type's kind (`port` for a port); one standing for a feature of the owning block (through its parts and their types, `drive.motor`) is bound to it in the block's occurrence usage of the def; one standing for the interaction's own property — a use case's black-box scenario — is that property's usage; an untyped property is a `part` | mapped |
| Lifeline with a `selector`, standing for a property no part of the owning block reaches or one reached along two paths, or for no ConnectableElement; Interaction owned by a Collaboration or by no block | comment: the whole interaction is refused | **unmapped** — the reason names the lifeline |
| CombinedFragment of any operator, InteractionOperand | the operands' messages in occurrence order between comments naming the operator and each operand's guard, `/* alt [mode == 1] */ … /* else */ … /* end alt */`; a guard reading the owning block's features is kept as its own text | approximated — v2 sequence notation has no combined-fragment form the renderer draws; `par` operands are written one after the other |
| Message `createMessage`, `deleteMessage` | an ordinary message to the created or deleted object's event | approximated — v2 sequence notation has no creation or destruction message; the destruction occurrence a `deleteMessage` reaches is approximated as that event |
| Message without a signal or operation | a message with no payload; the receiving event performs nothing | approximated |
| Message binding no argument to a parameter or signal attribute that must hold a value (no default, lower bound above zero), or one whose argument is not written | the message with the parameter or attribute unbound | approximated — the reason names the parameter or attribute |
| Message leaving or entering a formal gate | a message with no ends, `message kickSpin;` (the grammar states a source and target together), its receiving or sending event still written | approximated — v2 sequence notation has no gate |
| DurationConstraint, TimeConstraint, Duration, GeneralOrdering | comment; the events the constraint spans are ordered by the lifelines' successions | **unmapped** — no form in v2 sequence notation times them |
| ExecutionSpecification | — ; the events between its start and finish are ordered without it | skipped |
| InteractionUse | an occurrence usage typed by the referenced interaction's def at its place among the messages, `occurrence warm : 'Spin Up' { attribute :>> rpm = 30.0; }`, each argument bound by name or position to the attribute the referenced interaction's `in` parameter is written as, ordered by successions from the covered lifelines' events before it and to their next ones, `succession first warm then m.at30;`; a message entering an actual gate reaches the usage, `message cmd from c.cmdSent to kick;` | mapped (approximated when a gate message's own arguments differ from the inner message's) |
| InteractionUse referring to no interaction, to one that is not migrated, or to the interaction itself directly or through others; a message entering its gate that is not sent just before it | comment: the whole interaction is refused | **unmapped** — the reason names the reference |
| StateInvariant | an event occurrence of the covered lifeline's usage asserting the condition, `event occurrence at30 { assert constraint { speed == 30.0 } }`, its names read on the lifeline's object | mapped |
| StateInvariant whose condition does not parse or resolve, or is not Boolean, reads an attribute of the covered lifeline's object that has no v2 declaration, or reads the owning block's features | comment; the events around it are written | **unmapped** — the reason quotes the condition |
| Interaction with no message | the occurrence def with its lifeline usages and no message | mapped |
| OpaqueBehavior, FunctionBehavior | `calc def` with its parameters when its one body is a v2 expression whose names resolve or a JavaScript expression of the [subset](#the-opaque-language-subset) (`Math.max(a, b)` → `RealFunctions::max(a, b)`) of the type of its one return or output parameter — a behavior with several has no one result and is written as an `action def`; an `action def` whose body is the translated `assign` sequence when the script is statements; otherwise `action def` keeping the body as a comment and the report naming the token refused | mapped / approximated |
| Member a behavior owns that its body has no place for: a constraint, attribute, nested classifier, operation or nested behavior of an OpaqueBehavior, FunctionBehavior or Interaction, a port of an Activity or StateMachine | comment; a diagram showing it does not expose it | **unmapped** — the reason names the behavior kind and its body |
| Operation | the owner's composite usage `action <op> { … }`, carrying the operation's parameters and its `method` behavior as body (an Activity as the flow, an OpaqueBehavior as expression or comment), the method's parameters standing for the operation's at the same position, direction and type under the operation's names; a method parameter matching none is declared and reported, since a call binds only the operation's; no method: `abstract action <op>`; a «DirectedFeature» operation keeps its direction (`in`, `out`, `inout`) on the usage; no `action def <Op>` is synthesized, and the usage is not a `perform action`: every call chains to it, `perform action <call> ::> <target>.<op>` (see [Operations are the block's actions](#operations-are-the-blocks-actions)) | mapped |
| Operation `precondition`, `postcondition`, `bodyCondition` | `assert constraint { <expr> }` in the action usage when the expression parses and resolves; otherwise a comment | mapped / approximated |
| Reception with a `signal` and an Activity `method` | `action def <Sig> { action receive accept sig : Sig; action run : <Method> { in p = sig.p; } first run then receive; }` on the `part def`, plus `perform action sig : <Sig>;`, so every object of the block runs it from creation and accepts the signal again after each: the signal's attributes bind the method's `in` parameters of the same name whose type they conform to and whose multiplicity holds theirs, defaulted and optional parameters stay unbound; a parameter that must hold a value no attribute supplies, or whose type or multiplicity the same-named attribute does not fit, leaves the method unrun, with the reason. Where the signal arrives at ports of the block over the document's connectors or declarations, a `fork` after `start` adds one such loop per port, `accept … : Sig via <port>;` | mapped (a required parameter unsupplied, or an attribute not fitting its parameter: approximated, the signal is only accepted) |
| Reception whose signal arrives at a port, or whose method is written as a usage of the block | `perform action sig { … }`, the loop on the usage itself, since `via <port>` and the method's usage are features of the block a nested `action def` does not reach | mapped |
| Reception without a method, or whose method is not an Activity | the same performed `action def`, accepting the signal and accepting again; the method is named in the report | approximated |
| Reception whose signal is not written | comment | **unmapped** — the reason names the signal |
| «ValueType» whose `unit` is a «Unit» the `SI` or `USCustomaryUnits` library declares, found by the unit's `symbol`, or by its name when it has no symbol, in any case and in its US spelling (a `meter` of no symbol is `SI::m`; a symbol and a name must both be that one unit's: the name is the library's in full, in any case, qualifier included, or repeats the symbol, and the US spelling of a name is that name (`meter` for `metre`, `liter` for `litre`, so `kilometer per hour` of symbol `km/h` is `SI::'km/h'`) — `pound (avoirdupois)` for `lb`, so a `pound`, a `troy pound`, an `imperial gallon` of symbol `gal` or a `month` of symbol `m` is refused rather than read as the unit the symbol finds; so is a unit carrying a slot that defines it, a conversion `factor` say, which no library unit is compared with. Known limits, each refused with a note naming the unit: a name or symbol the library spells otherwise — `square metre` and `cubic metre` (the library's `metre squared`, `metre cubed`), `newton metre` of symbol `N·m`, `tonne` of symbol `t`, `degree` of symbol `deg`), with no fields and no base other than `Real` | `attribute def Mass :> ISQ::MassValue;`, the `ISQ` quantity value that unit measures; a number literal held by a feature of the type is stated in the unit, `1200.0 [SI::kg]`. An expression that is not one literal is copied as written, and noted when a number in it has no unit. A property with no type of its own holds the type of what it redefines or subsets, read through at most 1,000 untyped properties in between; when those are of different types, in whatever order they are named, or lie further away, its number is written without a unit and noted. The `quantityKind` (the value type's, else the unit's), when its name is an `ISQ` quantity (`mass`, `thermodynamic temperature`), chooses among the quantity values a unit measures (`SI::K`) and must be one of them. A specialization keeps its general's quantity value and states its literals in its own unit when that unit measures it | mapped |
| «ValueType» whose `unit` is no library unit, is ambiguous, measures several quantities with no `ISQ` quantity kind to choose, disagrees with its quantity kind or its general, or whose base is not `Real` | `attribute def … :> ScalarValues::Real` (or its own base) with the tags in the `AppliedStereotype` marker; a number literal a quantity-typed feature would hold with no unit is not written | approximated — the note names the unit and the reason |
| «ValueType» of a quantity library the document only references (`ISO-80000`), named by its quantity kind and unit, `mass[kilogram]` | the `ISQ` quantity value that unit measures of that kind, `ISQ::MassValue`, as the general of a value type specializing it and as the type of a property typed by it; a number literal of it is in the unit, `7.0 [SI::kg]` | mapped |
| «ValueType» of such a library whose name states no kind and unit, a unit no library declares, or a unit that does not measure the kind | `ScalarValues::Real` | approximated — its unit is not kept, and the note says why |
| Expression that is not one literal, bound to a feature whose type is a quantity value, or comparing or adding quantities: a default, a slot value, a constraint, an assignment, in v2 syntax or translated from the [subset](#the-opaque-language-subset) | v1 reads each value as a plain number in its type's unit, so a number added to, subtracted from, compared with or chosen beside a quantity is stated in that quantity's unit, `m + 5 [SI::kg]`, `if m > 5 [SI::kg] ? m else 0 [SI::kg]`, and a plain result bound to a quantity is stated whole, `(k + 1) [SI::kg]`; a quantity times or over a number stays that quantity; a product, a quotient or a whole power of quantities in kept units is read as the unit it comes to, as the library reduces each unit to base units, and is written as it reads where that is the unit of what it is bound to or set beside, `force = m * acc`; one whose units cancel is the plain number v2 evaluates it to, `m / n > 1`, and bound to a quantity it is stated whole like any plain result, `(m / n) [SI::kg]`; what a function, a remainder or a power by anything but a whole number literal makes of quantities, and what a product or a quotient leaves of units of dimension one where the rest cancels, `angle * angle`, which v2 keeps named where `angle / angle`, like a ratio of two such units, `angle / solidAngle`, is a plain number, comes to a unit the migrator does not know, so bound to a quantity or set beside one it is copied as written and the entry's note says its units are not checked; the size of a collection of quantities, or a test of what it holds (`SequenceFunctions::size`, `isEmpty`, `notEmpty`, `includes`, `includesOnly`, `excludes`), is a plain number or truth value, and what such a call is made on is read like any other operand; a feature with no type of its own that redefines or subsets features of different types holds the one quantity in one unit they all measure, in a body and as a default alike; a feature whose type does not say what it holds, one of no type or one whose redefined or subsetted features measure differently or are of several types whose unit is not kept, takes whatever it is handed, a quantity included, and neither it nor a number beside it is stated in a unit, `u + 5`, so an expression setting it beside a quantity, `m = u + m`, is copied as written and may not evaluate in v2; a collection whose values are all one quantity in one unit, `(m, n)`, holds that quantity, one of a collection of quantities, `ms#(1)`, is that quantity, and a collection of plain numbers is plain whatever they are counted from, `(ms->SequenceFunctions::size(), 1)`; a number the expression itself states in a library unit, `5 [SI::kg]`, is a quantity and stays as written, also in a collection, by the unit's symbol or its name, `5 [SI::kilogram]`, and what the expression makes of it is v2's to convert within its dimension, `1 [SI::kg] + g`, a ratio of two such in one dimension being the plain number v2 converts it to, `1 [SI::kg] / 1 [SI::g]`; the branches of a conditional that come to different units, `if c ? angle else angle * angle`, or of which one is a plain number units cancelling leave, `if c ? angle else m / n`, are each read on their own, as the run takes one: none is stated in the other's unit, and the expression is written where it would be with each branch in its place; `null` is no number, so `m != null` stays as written and a `null` branch takes no unit: where the other branch is a plain number bound to a quantity, that branch alone is stated, `if c ? 2 [SI::kg] else null`, through nested conditionals and each side of `??` that may be none, `(if c ? 2 [SI::kg] else null) ?? null`, and a `null` or a `null ?? null` bound to a quantity on its own is written as it is, with no unit; a power of a feature whose type does not say what it holds is left as written like its product, `u ** 2`, so, like any expression holding such a feature, `mass = if c ? u ** 2 else m` is copied as written and evaluates in v2 only where the feature holds what the binding wants; an attribute, a port and a parameter hold a quantity alike | mapped |
| Such an expression v2 would not read as v1 does: two different quantities or units added or compared (`mass + length`), a product, quotient or power that comes to another dimension than the quantity or plain number it is bound to or set beside (`mass = m * n`, which v2 rejects), one that comes to the same dimension in another scale (a mass in grams times an acceleration, bound to a force in newtons: v2 converts between the units, where v1 hands over the number), a number beside a product or quotient that comes to a unit, also one a library unit names (`m * n / n + 1`, which v2 would evaluate with the number stated in `SI::kg`: the migrator states a number only in the unit of a typed feature), a number beside a quantity whose unit was refused, a quantity bound to a feature of another quantity or of a plain number, a number stated in a unit handed to a plain number (`k = 5 [SI::kg]`) or to a quantity of another dimension, alone or in a sum or a product (`length = 1 [SI::kg] + g`), a conditional of which one branch is any of these (`mass = if c ? m else m * n`), or whose branches would have a number beside them stated in different units, among them a number beside a conditional of which one branch is a plain number and another is in a unit of dimension one that is not the coherent one (`(if c ? angleInDegrees else m / n) > 1`: v2 reads the bare `1` as a radian), a conditional of which one branch is of another dimension than what it is bound to, also where another branch is a feature whose type does not say what it holds (`mass = if c ? u else length`): the branches whose type is stated are read as the run takes each, through a sum, a product or a power, so beside such a conditional a quantity of another dimension (`(if c ? u else length) + m`) or a number that one of them would need stated in a unit (`(if c ? u else m) + 1`, `(if c ? length else u ** 2) > 1`, `mass = if c ? u else 2`) is not written either, though it evaluates in v2 where the feature holds a plain number; a sum that states its unit converts such a branch as v2 does (`mass = 1 [SI::kg] + (if c ? u else grams)` is written), a zero in no unit, signed or not, is ordered beside any branch (`(if c ? u else m) > 0`, `(if c ? angleInDegrees else m / n) > 0`, `(if c ? m else l) > -0`: v2 reads it in the other side's unit), the two sides of `??` are read as a conditional's branches are, since the run takes one as it is (`(grams ?? 1 [SI::kg]) > m` is not written: the fallback's unit converts nothing of `grams`), and conditionals that together come to more than sixteen different units are not each followed, so the expression is not written where it is bound to a quantity or set beside a measured value, a conditional bound to a quantity of which one branch is a quantity and another a plain number (`angle = if c ? angle / angle else angle`: v2 evaluates it on the one branch and rejects the plain number on the other), a value left in a unit of dimension one handed to a plain number (`ratio = 2 / angle`, which v2 keeps a quantity in `1/rad`), a conditional with a `null` branch used in arithmetic or an ordering comparison (`(if c ? m else null) + m`, and in either order beside a number that states its unit, `1 [SI::g] + (if c ? m else null)`, and where no value is reached through a nested conditional or through `??` with both sides possibly none, `((if c ? m else null) ?? (if d ? m else null)) > 0`; `((if c ? m else null) ?? m) > m` always has a value and is written, while the conditions are not compared, so `((if c ? m else null) ?? (if c ? null else m)) > m` is not written although one side always has a value: v2 has no arithmetic and no order for no value, so it evaluates on the one branch alone) | comment keeping the expression | approximated — the reason names the two sides |
| «Unit», «QuantityKind» instance specifications that are a library unit or an `ISQ` quantity | nothing of their own: references to them are the library element | mapped — the target is the library element (`SI::kg`, `ISQBase::mass`) |
| Other «Unit», «QuantityKind» instance specifications | comment placeholder | **unmapped** — declare the unit over the `SI`/`ISQ` libraries |
| Diagram | `view 'Name' { expose …; render Views::as…; }` in the body of the v2 element written for `ownerOfDiagram`, one `expose` per shown element that is written, the rendering chosen by the diagram's kind (see [Diagrams](#diagrams)) | mapped |
| Activity diagram of a behavior written as an `action def`; state machine diagram of one written as a `state def` | `view 'Name' : StandardViewDefinitions::ActionFlowView` / `StateTransitionView` exposing the definition, whose graph the rendering draws — its nodes and edges are drawn, not exposed one by one — and the shown elements from elsewhere; rendered `asInterconnectionDiagram` | mapped |
| ControlFlow, ObjectFlow, Transition, Connector, Dependency, Extend, «Satisfy», «Verify» shown by a diagram and unnamed in v1 | the member is written with a name spelled from its written ends — `succession 'start to call' first start then call;`, `flow 'a.out to b.in' from a.out to b.in;`, `transition 'Wait accept Sig then Run' first Wait accept Sig then Run;`, `connection 'a.p to b.q' connect a.p to b.q;`, `binding 'a.p = b.q' bind a.p = b.q;`, `dependency 'A to B' from A to B;`, `satisfy requirement 'satisfy R' : R;`, `verify requirement 'verify R' : R;` inside a named `objective` — so the view can `expose` it; a name already taken in the body is numbered (`'a to b 2'`); an edge no diagram shows is written as before, anonymous (see [Edges a diagram shows](#edges-a-diagram-shows)) | mapped |
| Diagram whose owner has no v2 body (a region, a property, an enumeration, an action node, an activity that is inlined), names no owner, or names an id the document does not define | the view is written in the body of the nearest ancestor that has one — the state def a region belongs to, the part def a property is of, the action def (or the operation whose method it is) an action node belongs to, the package, or the document's top level — and the note says where | approximated |
| Diagram some of whose shown elements are not written (results, tool content, elements nothing refers to, states and action nodes, ids the document does not define), or that shows nothing | the written ones are exposed and the rest dropped, the note counting them; a view exposing nothing is still written, `view 'Name' { render …; }`, which validates, and the note says what the diagram draws — nothing at all, free symbols only, or elements the tool's list omits — when the archive's stream tells; a diagram of pasted pictures alone is a view drawing them (see [Pictures pasted onto a diagram](#pictures-pasted-onto-a-diagram)) | approximated |
| Requirement Table or Refine Requirement Matrix whose representation lists no element and names no symbol stream (Cameo stores none for these kinds) | the view exposes the `requirement`s, or the «Refine» connections and the usages they join, written under the diagram's owner; the note says the tool stored no rows (cells) and that the view is reconstructed from the owning scope, counting what it exposes | approximated |
| Diagram named like a member of the body it is written in — a «View» class's `view` usage of the same name in the same package, a state, an action | renamed `Name 2`, `Name 3`… past the taken names | approximated |
| Diagram with no representation serialized, or one naming no diagram type | a view of unknown kind, rendered `asTextualNotation`, exposing what the representation lists — nothing when there is none | approximated |
| Diagram no written element can hold: every ancestor is library content or otherwise unwritten | comment | **unmapped** |
| The standard profiles, the SysML/UML libraries themselves | — | skipped |
| The modeling tool's own profiles and their content, by exact namespace path: MagicDraw's SysML customization (`…/spec/Customization/…`), `DSL_Customization.xmi` («Customization» classes, «derivedPropertySpecification» properties and their structured-expression bodies), `UI_Prototyping_Profile.xmi` («Label», «Button», «GroupBox», … mockups), `SimulationProfile.xmi` classes other than run configurations («SequenceDiagramGeneratorConfig», …); a marked model or package, an element marked by a stereotype extending an abstract metaclass, and a marked element that has or owns, at any depth, a standard stereotype, a behavior or a package are model content and migrate as such | — ; the reason names what the content configures | skipped |

**Limitations of the unit check.** The units of an expression are checked for sums,
comparisons, products, quotients and whole powers. Four shapes come to a unit the migrator
does not know; each is copied as written, and its entry's note says the units at that place
are not checked:

- what a function makes of quantities, `RealFunctions::sqrt(m * n)`;
- a remainder of quantities, `m % n`;
- a power of a quantity by anything but a whole number literal, `m ** k`;
- a product or a quotient that leaves units of dimension one where the rest cancels,
  `angle * angle`.

The v1 element's `xmi:id` is kept as the reason a report line can be found in the source
model; the notation itself carries no IDs unless `-project-id` asks for them (see
[stable identity](#stable-identity-with--project-id)).

Names that are not v2 identifiers — with spaces, punctuation, or starting with a digit — are
quoted (`'Vehicle Design'`).

### Operations are the block's actions

The OMG mapping writes a v1 Operation as a `perform action <op>` usage of the block. In SysML
v2 such a usage is one of `Parts::Part::performedActions`: one performance the object itself
enacts, with the arguments its declaration binds, and a caller's `perform ::> target.op` joins
that performance rather than invoking the operation again with its own arguments — so under the
mapping's form two calls of `inc(2)` and `inc(3)` on a counter would not count to 5. The migrator
therefore writes the operation as the block's composite `action <op> { … }` usage, without the
`perform` keyword and without an `action def`, and writes every CallOperationAction as a perform
chaining to it: `perform action <call> ::> <target>.<op> { in <param> = …; }` when the target is
`this`, a feature of `this` or a part a port connects to; and, when the target pin holds an object
handed in or created, an action usage whose `in <pin> : <Block>` parameter the nested
`perform action <op> ::> <pin>.<op>` chains through, its other pins bound to the operation's
parameters by position (a pin past the parameters of its direction is not declared, as in a
typed call, and the report names it and the flows into or out of it). A call that reaches no object of the block (a caller outside it, an Alf
`this` with no known type) is an empty step declaring the call's pins, reported as such. Two
operations keep an `action def <Op>` with a context parameter, as every other block-owned
behavior a state runs does: one whose method a state's entry, do, exit or a transition's effect
runs — a state def's member reaches no usage of the block, so the state writes
`entry action : <Op> { in ref :>> context = <Machine>::context; }` — and one whose method acts
on another block through its ports, which a usage's `this` cannot stand for. The block's usage
of such a def binds the context to the object, `action <op> : <Op> { in ref :>> context = this; }`,
so a call chaining to it runs the method on that object.

### Diagrams

A diagram is a v2 `view`: what it shows is exposed; how it is drawn has no standard v2 form, and
is carried only through the `DiagramLayout` library's metadata when the source supplies the
geometry (see [Layout from an MTIP export](#layout-from-an-mtip-export)). The view is named after the diagram and written in the body of the v2
element `ownerOfDiagram` names — a `package`, or the `part def`, `state def`, `action def`,
`metadata def`… written for a classifier; for a behavior that is the method of an operation, the
operation's definition, whose body the behavior is written as, so the behavior's members are
exposed under the operation's name — and exposes, by qualified name, every shown element the
document writes; a shown element that is not written (a result snapshot,
tool content, an element nothing refers to, a state or an action node, which have no name of
their own outside their body) is dropped and counted in the note. A diagram showing nothing writable is still a view,
with no `expose`, so the model's inventory of diagrams is complete. Each `expose` names one
shown element by the qualified name the migrator writes elsewhere — `Package::Def::feature`,
never a package's `::**` — so a diagram of a package exposes the members it pictures, not
the package. Each `expose` also imports the exposed element's name into the view, where the
`expose` targets and the layout's `about`s resolve before the enclosing scopes do, so a name
the exposes import for anything but the element it names outside the view — a definition
shown beside a usage named after it, say — is written in full (`Package::Def`) in the view's
body, and a name one `expose` imports under its simple spelling is written as it is elsewhere.

The view takes the diagram's name unless the body already has a member so named: a tool
names a view's diagram after the «View» class, a state's after the state, and both are
written in the same body, so the diagram's view is renamed `Name 2` (`Name 3`… past the taken
names) and the note says so. An «Expose» whose supplier is a diagram exposes the diagram's
view under that written name, qualified from the client view's body when the name alone would
not resolve to it. The diagram's documentation — the first comment the diagram itself owns
that annotates nothing but the diagram, which is how a tool serializes it — is the view's `doc`.

The `render` names one of the standard `Views` library's renderings, chosen from the
diagram's kind — the tool's `type` (`SysML Block Definition Diagram`, `Dependency Matrix`)
and `umlType` (`Class Diagram`) together — by the first family below a word of either names:

| Diagram kind | Rendering |
|---|---|
| a table or matrix: Generic, Instance and Requirement Tables, Dependency and Allocation Matrices, any kind named `… Table`/`… Matrix` | `Views::asElementTable` |
| internal block, parametric, composite structure and interconnection diagrams | `Views::asInterconnectionDiagram`; a parametric diagram's constraint properties are drawn as constraint usages with their parameters as squares on the border, the binding connectors' lines ending at the squares; a parametric diagram of a block of the [Monte Carlo pattern](#monte-carlo-analyses) exposes the block's analysis def in place of the pattern's `Mean` symbol and the def's returns in place of its other statistics, the `Mean` binding routed along the def's `observed` |
| block definition, class, package, object, component, deployment, profile and other structure diagrams, and requirement diagrams | `Views::asTreeDiagram`; a requirement diagram's tree draws the requirements with their nested requirements and the satisfy, verify, derive and refine relationships it shows as dashed edges |
| an activity diagram whose owner is written as an `action def`, a state machine (or statechart) diagram whose owner is written as a `state def`, showing a node or edge of its graph | `view : StandardViewDefinitions::ActionFlowView` / `StateTransitionView`, rendered `Views::asInterconnectionDiagram` |
| a use case diagram | `Views::asInterconnectionDiagram` over the actors' `part` usages, the `use case` and `requirement` usages and the connections written for the actor associations, includes, extends and «Refine»s it shows; the renderer draws a use case's subject and `actor` parameters as pins on its node, not as nested nodes, so an actor is one node and its association one line ending at the use case |
| a sequence diagram | `view : StandardViewDefinitions::SequenceView` exposing the interaction's `occurrence def`, with a `DiagramLayout::Layout` per lifeline head and a `DiagramLayout::Route` per message line from the diagram's symbols |
| other behavior diagrams (an activity diagram of a package or one showing nothing of its activity's graph), content and free-form diagrams, a tool's own kinds, a diagram naming no kind | `Views::asTextualNotation` |

A Cameo **Requirement Table** or **Refine Requirement Matrix** is stored without its content:
the tool computes the table's rows and the matrix's cells from the diagram's owner each time it
opens the diagram, and its `DiagramRepresentationObject` carries a `binaryObject` with no
`streamContentID` (no symbol stream) and no `usedObjects`, while the scope is serialized nowhere
in the model file either — unlike a Generic Table, whose rows are its `usedObjects`. The view of
such a diagram is *reconstructed* from the owning scope by rule rather than migrated: a
Requirement Table owned by `P` exposes every `requirement` written under `P` (nested and
contained, one `expose` each, in document order); a Refine Requirement Matrix owned by `P`
exposes every «Refine» written under `P` — the `connection 'A refines B'` and the two usages it
joins, or the `dependency` when no connection is written for it. The report row says so: `the
tool stored no rows for this table; reconstructed from the owning scope: 4 requirements exposed`
(`… no cells for this matrix; … 2 refinements exposed with the usages they join`), or that no
requirement is written under the owner, and the view is approximated. A diagram of either kind
that does list `usedObjects` or has a symbol stream is migrated from what it lists, as any other;
one that carries a «DiagramTable» or «DependencyMatrix» application is lowered from that
application's `scope`, which is the tool's real source, as [Tables, matrices and relation
maps](#tables-matrices-and-relation-maps) describes.

A qualified name is written from the root Model's package — `Catalog::Parts::Wheel`, or just
`Parts::Wheel` where no scope between the reference and the package declares a `Parts` of its own —
and from the global namespace, `$::…`, only where a member still shadows the name: the rendering
is written `$::Views::…` where a member named `Views` would shadow the library, a view definition
`$::StandardViewDefinitions::…` where one named `StandardViewDefinitions` would, a shown primitive
is exposed as `$::ScalarValues::…` where a member named `ScalarValues` would, a member of one
root package is named `$::Alpha::Sensor` from another where a feature named `Alpha` would shadow
the package, and a model whose member is named like the Model itself — a diagram named `SEM` in
the Model `SEM`, say — has its references through the package written `$::SEM::…` wherever a
nearer member shadows the bare name.

A typed graph view exposes the definition whose graph it draws — the `action def` or `state def`
the diagram's owner, or the owner's nearest behavior ancestor (a region, an action node, a
composite state) is written in — in place of the shown nodes and edges of that graph, which the
rendering draws from the definition's body; shown elements from elsewhere (a block a swimlane
represents, a signal), and a shown edge of the graph the rendering does not draw (an object flow
from a parameter node, written as a `binding` an `ActionFlowView` has no edge for), are exposed as
in any view. The note names the definition and counts the nodes and edges drawn. A diagram of
the family that shows none of the graph — an empty one, or one showing only the behavior itself
— is not a graph view, since exposing the definition would draw what the diagram did not: it is
rendered `asTextualNotation`, exposing what it shows as any other diagram.

#### Edges a diagram shows

A view can only `expose` a member, and the migrator writes most edges anonymously — `first a then
b;`, `flow a.out to b.in;`, `transition first S accept Sig then T;`, `connect a to b;` — so a
diagram drawing one had nothing to name, and an MTIP route (below) nothing to attach to. An edge at
least one diagram shows is therefore written as a named member, its v1 name when it has one and
otherwise a name spelled from what it is written between, in the body it is written in:

| v1 edge shown by a diagram | named member |
|---|---|
| ControlFlow | `succession 'a to b' first a then b;` (`'start to b'` from an initial node, `if g` after the source as before); a decision's `else` branch, which v2 admits no name for, is written `else x;` on the line right after its `decide` (the grammar sequences it from the member before it) and is reported so |
| ObjectFlow between pins | `succession flow 'a.out to b.in' of T from a.out to b.in;` (or `flow 'a.out to b.in' from a.out to b.in;` as the table above says); several edges carrying one producer–pin pair share the one member, named when any of them is shown |
| ObjectFlow at a parameter | `binding 'p = a.out' bind p = a.out;` — exposable, but an `ActionFlowView` draws neither the parameter nor the binding, so its route is reported `not drawn` |
| Transition | `transition 'S accept Sig then T' first S accept Sig then T;` — the trigger, guard and target as written, the payload binding left out of the name; several triggers are several transitions, each named for its own trigger (a v1 name is numbered, `halt`, `halt2`), and the edge's route pins every one of them |
| Connector | `connection 'a.p to b.q' connect a.p to b.q;`; one written as its item flows alone names each flow instead, `flow 'a.p to b.q' of Item from a.p.x to b.q.x;` (`'a.p to b.q 2'` for a second anonymous item flow), and the view exposes and routes every flow of the connector |
| BindingConnector, delegation connector | `binding 'a.p = b.q' bind a.p = b.q;` |
| Dependency, Extend, «Refine» | `dependency 'A to B' from A to B;` (`allocation` for an «Allocate»; `connection 'A extends B' connect A to B;` for an Extend, `connection 'A refines B' connect A to B;` for a «Refine» between usages; a relationship its author named keeps that name, and the connection's `doc` is its kind, `doc /* A refines B */`); several clients or suppliers are several dependencies, one per pair, and the view exposes each |
| «Satisfy» | `satisfy requirement 'satisfy R' :> R;` in the satisfying usage's owner, one per client in its own owner's body, and the view exposes each |
| «Verify» | `verify requirement 'verify R' :> R;` in the test case's `objective`, which is named `objective` so the member can be qualified; one per pair, as for a «Satisfy» |
| Include, Message | `connection 'A includes B' connect A to B;` for an Include (a named one keeps its name, the kind its `doc`); the interaction's `message x …` is an already named member |

The name is a spelling, not a value: it derives from the ends' written names, never from ids or
hashes, so it is stable across runs and readable in the view (`expose 'Wait accept QueryCompleted
then Retrieve Segment Config';`). A name the body already holds is numbered past the taken ones,
`'a to b 2'`, by the same helpers that dedupe every other member. An edge no diagram shows is
written as before, anonymous, so naming changes nothing in a model without diagrams; and naming
reads only the model's diagrams, never `-layout`, so the notation is the same with or without an
MTIP export. What a view can expose, anything can refer to: a state, a parallel state standing
for a region, and a transition written under its v1 name are members a qualified name reaches, so
a comment annotating one now says `about` it, diagrams or not — the comment is written once the
whole model is, so it names members declared after it. Naming an edge leaves it `mapped`:
the element is unchanged, and the report's target column now names the member.

Edges with no v2 member of their own are not given one: a Generalization or InterfaceRealization
is a `:>` clause or a port's conjugation, a Composition or Aggregation between blocks is the
`part`/`ref` end usage, a constraint or information flow edge nothing realizes is not
written, and a decision's `else` branch is a clause of the node it leaves, not a member. Their
placements on a diagram expose the ends as before. A Generalization's route is written about the
specific definition, naming the general its `:>` is drawn to (`metadata DiagramLayout::Route
about Sub { points = (…); ref :>> general : Sup; }`), one per general, when a block definition
diagram shows both ends and the `:>` was written; the others' routes are reported (below), not
attached to a member that is not an edge. The rendered view still draws them: a tree draws a
specialization from each exposed element to the general it specializes, along its Route, and a composition
(filled diamond, labelled with the end usage's name and multiplicity) or reference (hollow
diamond) from each to the definition typing a part or `ref` it owns, wherever both ends are
drawn, and draws a `connection def` whose two ends are typed by drawn definitions as a line
between them, labelled with its ends, rather than as a box of its own, so a migrated block
definition diagram shows its generalization and association lines between the blocks it
exposes; such a line wears the def's `Style` and `Route` and carries its `Note`s, and is laid
out by the drawing where the model routes nothing. An end that crosses a `part` or `ref` the
tree draws as a composition or reference from its owner takes that edge over, so a composite
association is one line, with the composition's diamond, the part's name and multiplicity and
the def's `Style` and `Route`, not a composition and a line. The line is plain, as a block
definition diagram draws an association, not the heavy connector of an interconnection diagram.
An association block, whose def carries members of its own, a def that inherits its ends or
specializes another, and one whose end holds a qualifier stay boxes. Because the tree draws such a
def as a line, a v1 association's diagram route is pinned to it (`Route about WheelToCar`); the
route of one the tree keeps as a box, an association block with members say, stays `not drawn`.
A dependency-like relationship — a «Satisfy», «Verify», «Refine», «DeriveReqt», «Allocate» or
plain dependency, or a connector written as a `connection` — is routed on a view of any form,
an `ActionFlowView` or `StateTransitionView` included, when the view shows both of its ends (the
graphical notation draws a dependency between any two element nodes a view shows); the renderer
draws it as a dashed open-arrow edge labelled with its keyword, or as the connection it was
written as, between the nodes of its ends, which the action or state rendering adds as plain
boxes for exposed ends that are no node of its graph. One with an end the view does not show
is reported `not exposed`.
A shown
end the association owns exposes the def rather than the end, so two defs with a same-named end
shown on one diagram import no duplicate name. A region's initial transition is the bare entry
`entry; then s;` until a diagram draws it; then it is a member of its own, `transition 'start
then s' first start then s;` (under its v1 name when it has one, else that made-up name), so the
view can route it from the region's `start` symbol, and its row names the member.

#### Layout from an MTIP export

What a diagram's XMI does not carry is where it draws its elements; Cameo/MagicDraw keeps that
geometry outside the model. An [MTIP](https://github.com/Open-MBEE/mtip-cameo) export of the same
project — its HUDS XML — holds it, and `-layout <mtip-export.xml>` joins it to the migration: the
model document stays the one source of structure and behavior, the export is an augment, never a
second input. Each of the export's diagram records joins a migrated diagram by the element
identifier both files share (the record's `id` is the model's `xmi:id`).

A record's element placements become `metadata DiagramLayout::Layout about <ref> { x; y; width;
height; }` in the view's body, and its connector routes `metadata DiagramLayout::Route about <ref>
{ points = (…); }` — a connector's points run from the feature its first written end names to its
second's, as `bind a = b` and `connect a to b` name them, so a line the symbol stream drew from the
second end's symbol is written reversed — qualified `$::DiagramLayout::` where a member shadows the library — the
geometry form [DiagramLayout](../project/diagram-layout-annotations.md) already defines, so every
rendering honors it. Cameo stores y negated (top at or below zero); the migration writes
`x = left`, `y = -top`, `width = right - left`, `height = top - bottom`, pixels y-down from the top
left, and a connector's waypoints source to target — client point, breakpoints reversed, supplier
point. That path is all the export records of a connector's drawing (`supplierPoint`,
`clientPoint`, `breakPoint`): where the tool set the connector's name or its ends' names is not
exported, so the rendering places them itself, each end's name beside the last segment before
that end. `@DiagramLayout::Canvas { unit = "px"; width; height; }` sizes the canvas by the bounding
box of what the view writes, and is omitted when nothing is.

Geometry is written only for what the view draws: a placement whose element resolves and whose
`expose` the view carries, or which the graph a typed view exposes draws as a node (a state's
inline `entry`, `do` or `exit` action is listed inside the state's node, and an internal
transition Cameo places as text in its state's box is an edge to the rendering, so their
placements are counted as not exposed rather than pinned to a node the rendering never draws). A shape
the tool nests in a path's symbol — an association end's role symbol or a connector end's, a 10×10
box at the end of the line, and the role-name label nested in it — is the end's position on the line,
not a box of its own: its placement is counted as lying on a connection on every diagram kind and
no `Layout` is written for the end property, since the line's `Route` carries where the end is
drawn and a tree rendering labels the edge with it; a `Layout` of the property would make the
rendering draw the usage a second time, as a nested node under its definition. The line of an
association is pinned to the connection def it is written as, with its points run from the def's
first end's type to its second's, which is how a tree rendering reads a connection def's `Route`:
the stream names the element at each end of the line, so a line Cameo drew from the second end's
block is written reversed, and the composition edge the tree draws from the owning block then
follows the line from that block's box. The points stay as drawn when the stream names no end
of the line or both ends are typed by one definition. A property drawn
as its own box in a block's compartment, or as a part on an internal block diagram, is not nested
in a path and keeps its `Layout`; when an MTIP export places an element the diagram's own stream
shows only on a path, the export's bounds win but the end stays on the line, and an exported line
takes which two elements its ends are from the stream, which the export does not record, and which
of them is at which end from where the line starts and stops against the export's own boxes for
them, so a line the export lists the other way round, or between boxes it has moved, is still read
correctly; the points stay as the export lists them when it draws no box for an end. A route whose
connector's element is written as a named member (see [Edges a diagram shows](#edges-a-diagram-shows))
that the view exposes, or that its graph draws, *and* that the view's rendering draws as an edge —
a succession or flow in an `ActionFlowView`, a transition in a `StateTransitionView`, a connection
or binding `asInterconnectionDiagram`. A route for an edge the rendering does not draw (a dependency,
satisfy or include on a tree diagram, a message step) is not written: the geometry would pin
nothing. Everything else is counted, not dropped: the report's `layout`
summary section and each diagram's note say how many shown elements were positioned, how many were
not exposed, how many lay on connections, and how many resolved to no element; the routes are itemized by the connector's v1 kind
and what became of each — `written`, `no v2 member`, `not written`, `unnamed`, `not drawn`,
`not exposed`, `duplicate`, `dangling` — in the report (`# routes of Transition: 2 written`) and
the results sidecar's `routesByKind`; an export record matching no diagram of the model,
or one the migration does not write as a view, and each malformed record is an `unmapped` report row; a presentation property `DiagramLayout` has
no attribute for (a color, a font, an image) is counted by tag and dropped rather than invented.
Views the export does not cover are a normal case of export scope and are reported as a count;
they are laid out from their diagram's own symbol stream instead, as is every element a joined
record neither places nor routes (the export wins per element, the stream fills in the rest, and
the diagram's layout note and the summary's `streamSupplemented` count say when it did). A
`-layout` file exported from a different project — no record joins — or one that is not a HUDS
`<packet>` at all refuses with the mismatch stated; without `-layout` every diagram is laid out
from its own stream alone. A symbol the stream keeps but does not draw (`visible` false), with
every symbol nested in it and every part, region or compartment row it lists, shows nothing: the
view does not expose its element for it, it takes no position or style, and a hidden frame does
not bound the diagram. The shapes Cameo lists under a part shape's `parts` or a state shape's
`regions` rather than its `mdOwnedViews` — the parts, constraint usages, connectors and comments
drawn inside a part — are symbols of their own, parented to the enclosing shape, so they are
placed inside it and routed between its contents while the enclosing part keeps its own
placement. A symbol's position and style go to the element it names itself, not to
the last part or region listed under it. A route the export gives an edge the migration wrote
as several members — a control flow written as a succession into a join the migrator made up,
and from that join on — is pinned to the members whose both ends a diagram symbol stands at, so
the route is drawn where Cameo drew it and not into a node no symbol stands for.

The compartments a modeler collapsed on a symbol are kept with its box. A Cameo symbol's
`SUPPRESS_*` compartment properties — `BooleanProperty` elements in its `properties`, a `value`
of `true` meaning suppressed and no `value` the tool's default, shown — are read from the symbol
itself and then from the chain of symbol styles the stream's `symbolStyles` hold (the property
manager its `symbolStyleID` names and each `parentPropertyManager` above it), the symbol's own
setting winning over an inherited one. Each suppressed compartment is written as a `show…`
switch of the symbol's `Layout`, by the kind its members take in v2: parts (`SUPPRESS_PARTS_COMPARTMENT`,
`SUPPRESS_IBD_PARTS_COMPARTMENT`) `showParts = false`; references (`…REFERENCES_COMPARTMENT`)
`showReferences`; properties, values and class attributes (`…PROPERTIES_COMPARTMENT`,
`…VALUES_COMPARTMENT`, `SUPPRESS_CLASS_ATTRIBUTES`, the IBD values, UML-property and initial-value
compartments) `showAttributes`; constraints (`…CONSTRAINTS_COMPARTMENT`) `showConstraints`; flow
properties (`…FLOWPROPERTIES_COMPARTMENT`) `showItems`; proxy, full and class ports
(`SUPPRESS_PROXYPORTS_COMPARTMENT`, `SUPPRESS_FULLPORTS_COMPARTMENT`, `SUPPRESS_CLASS_PORTS`)
`showPorts`; operations (`SUPPRESS_CLASS_OPERATIONS`, `SUPPRESS_IBD_OPERATIONS_COMPARTMENT`)
`showActions`; a v2 compartment lists what several Cameo compartments list between them, so its
switch is written only when every one of them the symbol states is suppressed (a block's class
attributes compartment is suppressed by Cameo's own style while its values compartment is shown:
`showAttributes` stays unset). The report's layout summary counts them (`# compartments suppressed: N on M
symbols`; `compartmentsSuppressed` and `symbolsSuppressing` in the sidecar). A suppressed
compartment no v2 compartment answers to (`SUPPRESS_STRUCTURE`, `SUPPRESS_BEHAVIORS`,
`SUPPRESS_SIGNAL_RECEPTIONS`) is counted among the unsupported presentation properties and
dropped. The renderer then lists only the compartments left on and counts only their rows against
the box's stated size (see [DiagramLayout annotations](../project/diagram-layout-annotations.md)).

A note the diagram shows is written as `metadata DiagramLayout::Note about <ref> { text; x; y;
width; height; }` — a `Note` symbol whatever it names, a comment's symbol, or a free text box
saying something of its own — with the comment's body when it stands for a comment and the
symbol's own text otherwise, one `Note` `about` every element an anchor line joins it to, each
named once, so the renderer draws one box with an anchor to each (a note the view anchors to
nothing is a free `@Note`). A text symbol nested inside an element's symbol is
the element's own label (its name, stereotype or multiplicity as the tool draws it), not a note,
so it is neither written nor counted as one.

#### Pictures pasted onto a diagram

A picture pasted onto a Cameo diagram is an `ImageShape` symbol of the diagram's stream that
stands for no model element. MagicDraw serializes the picture's own bytes into the symbol's
`<image>` tag as space-separated hexadecimal octets without zero padding (`89 50 4e 47 d a 1a a`
opens a PNG), and keeps in the symbol's `IMAGE` file property only the name of the file the
picture was pasted from — that file is not in the archive. The migration decodes the octets,
recognizes the content type from the bytes (PNG, JPEG, GIF, BMP, WebP, or SVG when the text is
one well-formed SVG document — a single `svg` root in the SVG namespace; markup that is not is
no image, and the report says why: `no SVG document: a <doc> document`), and writes them
beside the notation under `images/` as the pasted file's base name with the type's suffix
(`Screen Shot.png` holding PNG bytes is `images/Screen_Shot.png`; a symbol with no file name is
named by its symbol id), the same bytes pasted onto several diagrams written once, through the
same `-o` requirement and dedup as a document's attached images. The view then draws the
picture where Cameo drew it: `@DiagramLayout::Picture { location = "images/<name>.png"; x; y;
width; height; alt = "<file name>"; }` in the view's body, in stream order under the element
symbols, or `above = true` when an element symbol drawn before it in the stream lies under it —
Cameo draws later symbols on top — or when it overlaps an earlier picture drawn over them and no
element symbol drawn after it, so that it stays over that picture. A `Picture` lies either under or
over every element symbol it overlaps, so a picture pasted over one symbol and under another
drawn after it is written under both: the element symbols stay visible, the diagram is
approximated, and its note says so (`1 pasted image drawn under the 1 element symbol it lay
over, since symbols drawn after it lie over it`) — likewise when a picture drawn over the element
symbols covers a later one they in turn cover (`drawn under the 1 pasted image it lay over`). A
symbol without area (a zero or negative width or height) is not written: `has no area to fill
(0 by -40)`. A diagram of pictures alone becomes a view exposing nothing
that draws them, so a document figure of it shows the pictures under the diagram's name as
caption, through the same `Diagram` block as a figure of any other view; there is no separate
`Image` block for it, so a hand-written view carrying a `Picture` and a migrated one render the
same way. A symbol carrying a file name and no bytes is a picture the archive does not hold —
the report names the file and the view draws nothing for it, as before; bytes that do not read
as octets are an `unmapped` row for the symbol saying which octet is not hexadecimal, and the
symbol is read without them. A picture pasted onto a table or matrix is written and annotated
the same way, but a view rendered `asElementTable` draws no picture: the diagram is
approximated, its note says so (`1 pasted image written as images/Plant.png, which a view
rendered asElementTable does not draw`), and the rendering's notices state where the picture
would have been. Each diagram's note says what was written (`1 pasted image written as
images/Plant.png`) or why not, and the report's summary counts the pictures written and drawn
(`# pasted images: 3 of 6 written as files and drawn by the view, 1 written on a view whose table
rendering does not draw them`) with the image files.

### Tables, matrices and relation maps

A Cameo/MagicDraw table is a diagram with a definition: the «InstanceTable», «DiagramTable»
(generic table) or «RelationMap» stereotype of the MagicDraw profile
(`http://www.omg.org/spec/UML/20131001/MagicDrawProfile`), or the «DependencyMatrix» of the
Dependency Matrix profile (`http://www.magicdraw.com/schemas/Dependency_Matrix_Profile.xmi`)
with the «MatrixFilter» application naming the same diagram, applied to the `uml:Diagram`.
The [view](#diagrams) is still written for the diagram; the definition is written beside it,
in the same body, as an executable query and a renderable document:

```sysml
view 'Pump Table' {
    expose p1;
    expose p2;
    expose 'Pump Table Document';
    render Views::asElementTable;
}
calc def 'Pump Table Rows' :> DocumentQueries::Query {
    DocumentQueries::Project(
        source = DocumentQueries::OrderBy(
            source = DocumentQueries::WhereFeature(
                source = DocumentQueries::WhereType(
                    source = DocumentQueries::WhereType(
                        source = DocumentQueries::Union(
                            source = DocumentQueries::Descendants(
                                source = DocumentQueries::Named(qualifiedName = ("Plant::Inventory"))),
                            other = DocumentQueries::Named(qualifiedName = ("Plant::Spares::s1", "Plant::Spares::s2"))),
                        type = ("Plant::Structure::Pump")),
                    type = ("Definition")),
                'feature' = "isIndividual", operator = "=", value = "true"),
            property = "mass", direction = "descending", missing = "last", multiple = "first"),
        properties = ("name"),
        columns = (DocumentQueries::Column(name = "mass", cell = { in row : Plant::Structure::Pump; row.mass ?? "" })))
}
part def 'Pump Table Document' :> DocumentQueries::Document {
    attribute redefines title = "Pump Table";
    part rows : DocumentQueries::Table {
        attribute redefines caption = "Pump Table";
        calc rows : 'Pump Table Rows';
    }
}
```

The query is a `calc def` specializing `DocumentQueries::Query`, named `<Diagram> Rows`, and the
document a `part def` specializing `DocumentQueries::Document`, named `<Diagram> Document`
(`Name 2`… past a taken name); the view exposes the document, so `-render-document
Plant::Inventory::'Pump Table Document'` renders the table and `-run-query` its rows. Only
the exact profile namespaces define a table: a user stereotype named `InstanceTable` or
`TableStructure` under any other URI is ordinary [user-profile](#profiles-and-stereotypes)
metadata, and a look-alike application from an unbundled profile stays a comment. The
[query cookbook](../manual/query-cookbook.md) documents every operation; the table's parts map:

| Table definition | Query |
|---|---|
| `scope` (the packages or classifiers whose subtree the table lists); `takeWholeModelAsScope` | `Descendants(source = Named(qualifiedName = (…)))`, unbounded; the whole model is the root Models' packages (and any other root) with their descendants |
| `rowElements`, `additionalElements` (explicit rows) | one `Union(source = Named(qualifiedName = (row, row, …)), other = <scope>)`, the rows in their v1 order ahead of the scope's other elements, so an unsorted table — and each level of a tree — keeps the order the tool listed them in |
| `excludedElements` | `Except(source = <rows>, exclude = Named(qualifiedName = (…)))` ahead of the sort, the row noted with their count; an excluded element that resolves to nothing, or that the migration does not write, is absent regardless and the note says so; the rows nested under an excluded row stay, as they do in the tool, which lists each row it hides by itself |
| `displayMode` — `List`, `Compact tree` or `Complete tree`, the literals of the MagicDraw profile's `TableDisplayMode` enumeration — with `showScopeAsRoot` and `expandedRows` | a list stays flat; `Compact tree` wraps the sorted rows in `Tree(source = <rows>)`, which nests each row under the nearest row containing it at the depth the renderers indent by ([hierarchical rows](../manual/outputs.md#hierarchical-rows)), so a nested row's `name` cell is the element's own name (a dotted name the tool gave a nested instance stays as written) and its depth is structural, never spaces in the name; `Complete tree` adds `ancestors = Descendants(source = <scope>)`, so the scope's elements containing the rows join as intermediate levels; `showScopeAsRoot = true` adds the scope itself to the ancestors, as the root (noted, not applied, for a flat list or a table naming no scope). A mode the profile does not define lists the rows flat with the note; `expandedRows` records which nodes the tool had unfolded (`NoExpanded` when none was), which is window state, so every nested row is listed, with the note; an entry not of the form `<level>,<id>` is dropped with the note, not a refusal |
| an instance table's `classifiers` | `WhereType(type = (<the classifiers' v2 names>))`, then `WhereType(type = "Usage")` less the `Descendants` of every `Type` a package under the scope owns — and of the scope itself when it is a classifier, whose own features are no instances — so the rows are the package-owned usages the instance specifications became — of the classifier and, as in Cameo, of its subtypes — and not the nested features bound to them; a classifier that is itself a usage once migrated (an actor, a use case, a requirement) conforms to itself and is left out by name, as is the usage the migration itself wrote for a definition a connection joins (an association's end type, an actor), which stands for no instance specification, so the table lists its instances alone; `includeSubtypesOfRowTypes = false` is approximated with the note that subtypes are listed too |
| a generic table's `rowElementType` — a UML metaclass or a stereotype | `WhereType` on the v2 kind the metaclass or a standard stereotype [maps to](#mapping) (`Class` and «Block» → `PartDefinition`…), or `Named` over the usages a kind migrates to («Requirement», `Actor`, `UseCase`), which by type a query could not tell from a property; `InstanceSpecification` lists the package-owned usages the instance specifications became, as an instance table does — never a link, which a query cannot tell from the connection a use-case-diagram line became, nor the usage an actor, use case or requirement became, nor one the migration wrote for an association's end type, nor the metadata usage a migration marker is; the abstract metaclasses list what they hold in UML, so `Type` and `Classifier` are every `Definition` plus the `ViewUsage`/`ViewpointUsage` a «View»/«Viewpoint» class became, `Namespace` adds `Package` and `StateUsage`, and `PackageableElement` adds `Package` and the dependencies — never the features a classifier owns; `Operation` is the `ActionDefinition` an operation [a state runs](#operations-are-the-blocks-actions) keeps plus, by name, the `action` usages of their blocks the other operations became, which `Namespace` lists too — never the `StateDefinition` or `CalculationDefinition` a state machine or opaque behavior became, which conform to `ActionDefinition` but which `Operation`, `Interaction`, `Activity` and `OpaqueBehavior` tables leave out; the `part` and `use case` usages actors and use cases became share their v2 type with properties, so these four, `Actor` and `UseCase` list them by name (`Named`) intersected with the scope; `Element` and `NamedElement` alone admit everything; a user stereotype the migration writes as a `metadata def` → `WhereMetadata('metadata' = (…))`, which honors specializations |
| `columnIds` `QPROP:Element:name`, `documentation`, `qualifiedName`, `owner`, `Id`, `Text`, `classifier` | `Project(properties = (…))`, in column order — `Project` lists its properties ahead of its computed columns, so a table interleaving a tag column among these is reordered, with the note: `Id` reads `shortName` and `Text` `documentation`, since a «Requirement»'s `Id` and `Text` tags are written as the requirement def's short name and `doc` — a row that is no requirement has an empty cell under either, as it has in the tool, the element's identity being the `ID` column (`@id`); `classifier` reads `general`, the row's type by name; each column is headed by the tool's property name (`Id`, `Text`, `classifier`) through `Table.columnLabels`, the query property staying the column's name; `hideColumns` omits a column, the tool's own columns (`_NUMBER_`, `PROPERTY_COLUMN`, `VALUE_COLUMN`, `MARGIN_COLUMN`) are omitted silently, and other tool properties are omitted with the note |
| `columnIds` `QPROP:stereotypeTags:<<Profile::Stereotype>>.tag` — a stereotype tag | a standard «Requirement» tag as the property above; a user stereotype's tag as `Column(name = "<tag>", cell = { in row : <Profile>::<Stereotype>; row.<tag> ?? "" })` over the feature of the `metadata def` the stereotype [became](#profiles-and-stereotypes), which reads what the row's applications bind it to — every value of a multi-valued tag, as one multi-valued cell, an enumeration literal by its name, as every element cell prints; a tag of a stereotype the migration does not write (library content), or one the archive does not define, is omitted with the reason; the same tag listed twice is two columns, the second named `<tag> 2` but headed `<tag>` like the first, since column names are unique and headings need not be |
| `columnWidth` (`-1` = automatic) | `Table.columnWidths`, one entry per projected column in `Project`'s order, `0` for automatic, a width staying with the column it was stated on when `Project` reorders; the renderers honour them proportionally ([Column widths](../manual/authoring.md#column-widths)); a width that is not a whole number is read as automatic, with the note |
| the columns' headings | `Table.columnLabels`, one entry per projected column in `Project`'s order, `""` where the heading is the column's name ([Column labels](../manual/authoring.md#column-labels)): the tool's property name over a built-in column, the tag's name over a stereotype-tag column, a DocGen column's `titles` over a property column, the caption a renamed column keeps |
| the saved row filter — `SAVE_FILTER_VALUE = true` with `OPTION_FILTER_SEARCHING_TEXT`, `OPTION_FILTER_COLUMN_INDEXES` and the `OPTION_FILTER_*` flags among the diagram's properties | `WhereText(source = <projected rows>, columns = (…), operator = "matches", value = "<pattern>")` after `Project`, since the tool applies its filter box to the rows it lists, explicit ones and exclusions included: the text as a literal, wildcard (`*`, `?`) or regular-expression pattern as the flags say, case-folded unless case-sensitive, anchored by the from-start/from-end flags. `OPTION_FILTER_COLUMN_INDEXES` is a `ChoiceProperty`: its `<value>` (`0^1^3`) is the selection, counting the shown columns from 0, each mapped to the projected column reading it — an empty value, the tool's default, searches every column — while its `<choice>` elements only list the indexes offered; an index of a column the query does not read is noted, and a filter every one of whose selected columns the query does not read is dropped with the note, since the tool searched only those columns. A filter not saved with the table (`SAVE_FILTER_VALUE` absent or `false`) is window state and is not applied; a pattern Go's regular expressions do not compile is dropped with the note, and so is a filter whose column selection is not indexes joined by `^` — the selection is not read as every column |
| `columnIds` `IColumn:<property>` — a value property of the row classifier | `Column(name = "<property>", cell = { in row : <Def>; row.<property> ?? "" })`, an empty cell where a row has no slot, as the tool draws it; the property is kept reachable (never written private) because the column names it |
| built-in and value-property columns interleaved (`name`, `mass`, `qualifiedName`) | `Project(properties = ("name", "qualifiedName"), columns = (Column(…)))` — `Project` lists its properties before its columns, so the built-in columns move ahead of the value properties; approximated with the note. Column names are unique: the built-in properties claim theirs first, and a value property captioned like one (`Pump::name`) is written `name 2` with the note |
| `sort` `<column>^Asc` / `^Desc` | `OrderBy(property, direction, missing = "last", multiple = "first")` — empty cells last and the first value of a multi-valued slot, the tool's own ordering; `-1`/`_EMPTY_` is no sort, a sort by tool identity is dropped with the note |
| a matrix's `rowScope`/`rowElementType` and `columnScope`/`columnElementType` | the rows are the row query; each `dependencyCriteria` becomes a `RelatedColumn(name, relationshipKind, direction, maxDepth = 1, aggregate = "list", targets = <column query>)`, whose cell lists the column elements the row is related to; `Row to column` is `"outgoing"`, `Column to row` `"incoming"` — the other way round for «DeriveReqt», whose v2 `derivation` runs from the original requirement to the derived one where the v1 dependency runs from the derived to the original — `Both` two columns (approximated); a second criterion with the same name is `Name 2` |
| a relation map's `contextElement`, `relationCriterion`, `depth`, `elementTypes` | `RelatedElements(source = Named(…), relationshipKind, direction, maxDepth = depth)` (0 = unbounded) filtered by `WhereType` over the element types, projected as `qualifiedName` and `@type` |

A criterion is a relationship walk only for the kinds `RelatedElements` knows: «Satisfy»,
«Verify», «Refine», «DeriveReqt», «Allocate» and UML `Generalization` (`specialization`); a
`Dependency`, an import, a user-profile relationship, a metachain or an OCL expression is
refused with the criterion named. A criterion's `includeSubtypes` has no query spelling: a
user stereotype specializing «Satisfy» is written as the same `satisfy`, so a walk of the kind
lists its relationships whether or not the criterion included subtypes. A criterion excluding
them is exact while the archive applies no such stereotype, and approximated — the stereotypes
named — when it does. Refused too is a table whose serialization is malformed — a `scope`
resolving to no element (a bare module id resolves through the href the document referenced
the element by; one that elements of several modules share names no element, and the refusal
lists the hrefs), a `sort` not of the form `<column>^Asc|Desc`, a `depth` that is not a
whole number, an instance table naming no classifier, a matrix with no filter, a criterion
whose XML does not parse — with every fault stated at once. A refused table is an `unmapped`
report row and a `not migrated` comment beside its view, which is still written; the rest of the
model is unaffected. A setting that only draws the table — a `columnWidth` that is not a number,
an `expandedRows` entry not of the form `<level>,<id>` — does not refuse it: the table is read
without the setting, and the report row notes what the tool wrote. The presentation settings the table's rendering depends on — exclusions,
display mode, scope root, column widths, the saved row filter — are applied as the table above
says, the report row stating each; the ones that only draw it in the tool (colors, `legend`,
`rowsOrder`, `expandedRows`, the number and margin columns) are dropped without one. A [DocGen
document](#docgen-documents) whose step draws the table's diagram embeds the same `Table` over
the same `… Rows` query — the query is written once, beside the view — so the section and the
standalone document render the same columns and cells.

### DocGen documents

An [MDK](https://github.com/Open-MBEE/mdk) DocGen document — a class stereotyped «Document» of
the Document profile (`http://www.magicdraw.com/schemas/manual/Document_Profile.xmi`; the
collaborator profile beside it holds the paragraphs) — is a tree of «view» classes, each
conforming to a viewpoint whose method activity says what the view shows. It is written, beside
the class, as a `part def '<Name> Document' :> DocumentQueries::Document` whose sections are
the view tree in declaration order, and each view's method is lowered into the section's
content, so `-render-document` produces the document DocGen would have. A section opens, as
DocGen prints it, with the view's own documentation as a `Paragraph` — the same comment its
`view` carries as `doc`, tool HTML lowered to text and [reference runs](#cross-references-in-documentation) —
before its method's content, unless that
comment is shown by one of the view's collaborator paragraphs, in which case it is written once, in
that paragraph's place; a collaborator paragraph that cannot be shown (a malformed application) is
refused as usual and does not hide the documentation. A view with no «Conform» gets
DocGen's default behavior, that of MDK's
[`DocumentGenerator.parseView`](https://github.com/Open-MBEE/mdk/blob/develop/src/main/java/org/openmbee/mdk/generator/DocumentGenerator.java)
when the view has no viewpoint or method: a view that is itself a diagram shows its own figure, and any other shows,
after its documentation, each diagram it exposes or imports in that order — an `Image` of a
plain diagram, the `Table` of a table diagram — and nothing for an exposed element that is not
a diagram; the view's report row says the default applied and what it showed. Only the
«Conform» generalization decides, as it does in `parseView`: the «View» stereotype's `viewpoint`
tag, which the «View» row above writes as a `satisfy`, names no method for the section. A view whose «Conform» names no element of the export is refused with that reason rather
than given the default, and a view whose «Conform» names a viewpoint keeps its method's refusal
when that method is malformed. The tree
is the one DocGen walks: every property of a view typed by a view is a section, and a view is entered
for its own sections only through a composite or shared property — a plain reference places
the view as a section without its children, and the «Expose» dependencies of a property feed
its view only when the property is composite.

```sysml
part def 'Fleet Handbook Document' :> DocumentQueries::Document {
    attribute redefines title = "Fleet Handbook";
    part Requirements : DocumentQueries::Section {
        attribute redefines title = "Requirements";
        part paragraph : DocumentQueries::Paragraph {
            attribute redefines text = "Every truck of the fleet satisfies these requirements.";
        }
        part list : DocumentQueries::List {
            attribute redefines style = "number";
            calc items : 'Fleet Handbook Requirement List Rows';
        }
        part Safety : DocumentQueries::Section { … }
    }
    part Figures : DocumentQueries::Section {
        attribute redefines title = "Figures";
        part diagram : DocumentQueries::Diagram {
            attribute redefines caption = "Truck Structure";
            ref redefines source = Fleet::Structure::'Truck Structure';
        }
        part paragraph : DocumentQueries::Paragraph {
            attribute redefines text = "The truck and what it hauls";
        }
    }
}
```

The method activity is walked from its initial node along control flow — object flows between
pins carry data and are not followed; forks whose branches rejoin are walked branch by branch.
The «Expose» suppliers (and the view's element and package imports) are the chain's root,
`Named(qualifiedName = (…))`, each once however many times it is exposed, and each collect,
filter and sort step wraps the query so far; each presentation step ends one
`calc def '<Document> <Title> Rows' :> Query` beside the document and one content part in the
section, in the activity's order:

| DocGen step | Query or content |
|---|---|
| `CollectOwnedElements(depth)`, `CollectOwners(depth)` | `Descendants` / `Ancestors(source, maxDepth = depth)`; `depth` 0 or absent is unbounded |
| `CollectByDirectedRelationshipStereotypes(stereotypes, directionOut, depth)` | one `RelatedElements(relationshipKind, direction, maxDepth)` per stereotype the kinds above cover, `Union`ed |
| `CollectByAssociation(associationType, depth)` | the types of the collected classifiers' attributes of that aggregation kind (`composite` when none is named), followed on to `depth`, are known from the source model and named, `Named(qualifiedName = (…))`; a type that is not written is left out with the note, and a chain whose elements are known only when the query runs — one run from each row of a table by a column — is refused, since no query operation tells a composite feature from a shared one |
| `CollectThingsOnDiagram` | the elements the collected diagrams show, `Named(qualifiedName = (…))`; a shown element the archive does not describe, that is not written, or that is written inside its owner with no v2 element of its own (a connector end) is left out with the note; a diagram whose content the archive does not record — no stream and no list, or a stream it names but does not hold or holds unreadable, whatever the list names — leaves the whole collection unknown, so the step is refused rather than named from the list and the other diagrams as if complete; a diagram that lists elements and names no stream is read as listed, with the note that the list need not be all it shows |
| `FilterByMetaclasses`, `FilterByStereotypes` | `WhereType` on the v2 kinds, or `WhereMetadata` for a user stereotype written as a `metadata def`; `include = false` is `Except(source, exclude = …)`; `considerDerived = false` is approximated, since `WhereMetadata` honors specializations; a stereotype with neither a v2 metaclass nor a `metadata def` is refused |
| `FilterByDiagramType(diagramTypes)` | keeps, among the collected diagrams, those whose diagram type (the tool's presentation type, `SysML Block Definition Diagram`, `SysML Internal Block Diagram`, …) is named, or the others when `include = false`; a diagram whose type the archive does not record leaves the result approximated, since the filter may keep or drop it |
| `FilterByNames(names)` | one `WhereName(operator = "matches", value = "^(?:<pattern>)$\|^(?:<pattern>)$\|…")` keeping the elements in their order; every pattern must compile as an RE2 regular expression. The filter reads the v1 name, as DocGen does, so where a collected element's v1 and v2 names fall on different sides of the pattern — an anonymous block the write names `unnamed` — the elements it keeps are named, `Named(qualifiedName = (…))`, with the note, since `WhereName` would read the v2 name |
| `SortByName`, `SortByAttribute(Name / Documentation)` | `OrderBy(property = "name" / "documentation", …)`, `reverse` descending |
| a fork whose branches rejoin at `Union` | `Union` of the branches' queries; the doubt a step before the fork leaves (a diagram type or content the archive does not record) is carried on by the branches that keep its result and ended by those that name their own targets, so the rejoined step knows what it draws when every branch does; a rejoin by `Intersection` or `XOR` is refused, and `RemoveDuplicates` is implicit in every operation and dropped |
| `CollectionAndFilterGroup`, `StructuredQuery` | the group's chain, inlined; a `StructuredQuery` with `loop = true` runs its body once per element it holds (as DocGen does, each pass seeing that element alone): the body's tables, lists and figures are written once per element in the elements' order, `calc rows` naming the element, with `createSections` putting each pass in a `Section` titled by its `titles` entry, else the element's name; a loop over no element writes nothing of its body, as DocGen prints nothing, and is ledgered mapped with the step that left it nothing. A collect-and-filter group loops to the same result as its one query, so its loop is inlined as is. A loop whose elements are known only when the queries run (a `CollectThingsOnDiagram` of a diagram the archive does not record, a collect over a used project) is written as the one query over all of them, with the note |
| `TableStructure` with `TableAttributeColumn` (`Name`, `Documentation`), `TablePropertyColumn` (a value property of the rows' definition, or a requirement's `Id`/`Text`), `TableExpressionColumn` naming a bare query property or written in the OCL subset below | `part table : Table { attribute redefines caption = …; calc rows : …; }` over `Project(properties, columns = (Column(…)))`, the built-in properties first (a built-in column behind a value property is moved ahead of it with the note) and a value property captioned like a built-in property as `<caption> 2`; a requirement's `Id` is its `shortName` and its `Text` its `documentation`, where the migration writes them; `includeDoc` adds `documentation`; a `MonteCarloAnalysis` statistic column (`N`, `Mean`, `Deviation`, `OutOfSpec`) reads the statistic the row's nested analysis records, as `Column(name = "N", path = "'Monte Carlo'.runs")` and a sort on it as `OrderBy(property = "'Monte Carlo'.runs")`, when an instance the table lists records it — otherwise the column is omitted with the note saying so; a column beyond these — a property of a used project — is omitted with the note saying which, and a table with no writable column is refused. A column whose own chain collects before it reads — a `TableAttributeColumn` behind `CollectOwnedElements`, `CollectTypes`, `CollectOwners`, a `FilterByMetaclasses`/`FilterByStereotypes`/`FilterByNames` — is `Column(name = …, cell = { in row : Element; <the chain lowered from row>.<attribute> })`, the same operations the chain would lower to as a query (`Descendants(source = row, …)`, `WhereType`, `RelatedElements(…)`) applied to the row when the query runs, reading `name` or `documentation` of every element they collect; the cell holds every value, comma-joined in a rendered table. A step of the chain with no query spelling, or one that spells its result from the elements known at migration rather than from the row (`CollectByAssociation`, a `FilterByNames` over elements the write renames), refuses the column with the step quoted. A table's `loop = true` changes nothing, as in DocGen, which keeps a table's loop and runs none — a loop runs on a `StructuredQuery` or a `Dynamic View` — so the table lists the elements its chain holds together. The caption is the table's title (`titles`, between `titlePrefix` and `titleSuffix`), and its `captions` text follows the table as a `Paragraph` unless `showCaptions` is false |
| `BulletedList(orderedList, includeDoc)` | `part list : List { attribute redefines style = "number" / "bullet"; calc items : …; }`; `includeDoc` follows each item's name with its documentation |
| `Paragraph(body)`; a «CollaboratorParagraph» reading the comment body | `part paragraph : Paragraph { attribute redefines text = "…"; }`, tool HTML reduced to text; one whose HTML cross-references an element the export contains is written as runs instead, `part span : Span { attribute redefines text = "…"; } part 'ref' : Ref { ref redefines target = …; }` ([below](#cross-references-in-documentation)); a paragraph over the targets' documentation is `calc values : …` over `Project(properties = ("documentation"))`. A collaborator paragraph stands where its `siblingId` (else `parentId`) tag puts it: one naming another paragraph of the view follows that paragraph; one with no tag comes, as Cameo prints it, before the content the method generates; one naming the generated figure of a diagram, `Containment_DiagramMainImage__<id>`, follows the figure or table the section drew for that diagram, or the refusal standing where it would have been. An anchor of that form naming no diagram of the model (Collaborator writes publish-time ids) is placed after the section's only figure when it draws exactly one and no other anchor is as unresolved, the row saying so; otherwise, and for an anchor of another kind (`Containment_<Kind>__…`) or a tag naming nothing, the paragraph follows the generated content and its row names the anchor and why |
| a «CollaboratorImageParagraph» — a comment stereotyped MagicDraw «AttachedFile», or one carrying an `<img>` | `part 'image N' : Image { attribute redefines location = "images/<file>"; attribute redefines caption = "<comment text>"; attribute redefines alt = "<file>"; }`, and the attached bytes are written beside the notation under `images/`, as the base of the file name with the suffix the bytes' content type calls for — `figure.txt` holding PNG bytes is `images/figure.png` (an `http(s)` source names the URL instead and writes no file; the comment body is the caption and an empty one is allowed). The attachment is found in the archive by the `ATTACHED_FILE` extension's stream id, then the `file` tag name or an entry with that base name; an image no archive entry holds keeps its caption as a paragraph, noted, and a captionless one is **unmapped** — the note names the file. A server-relative `src` (a path the View Editor serves) resolves against `-image-base-url`; without it the paragraph keeps its text with the same note saying so. Writing the files requires `-o`; `images/` beside the model is the migration's, so a re-run replaces the files it wrote before as it replaces the model, and a file of another name there is left alone — a run never writes over the model it is writing, the input, or its `-migration-report`/`-migration-results` files |
| an `Image` step over a diagram that draws nothing, whose note (the diagram's own comment) holds an `<img>` | `part image : Image { attribute redefines location = <resolved src>; attribute redefines caption = <the figure's title>; attribute redefines alt = <img alt>; }` instead of leaving the figure out — approximated, since layout and free symbols drop; a note that says more than the title follows as the caption paragraph; the note's image not in the archive and not resolved against `-image-base-url` leaves the figure out with the same hint |
| `Image` | one `part diagram : Diagram { attribute redefines caption = "<title>"; ref redefines source = <its view>; }` per diagram the chain collected (see below), captioned by its `titles` entry (else the diagram's name) between `titlePrefix` and `titleSuffix`, its `captions` entry following as a `Paragraph` unless `showCaptions` is false. A diagram that is a Cameo [table, matrix or relation map](#tables-matrices-and-relation-maps) is shown as DocGen shows it, as the table: `part table : Table { attribute redefines caption = "<title>"; calc rows : <its '… Rows' query>; }` over the query its definition already lowered, written once beside the view, never as a `Diagram` of the view rendered `asElementTable` (which a document would draw as a listing of the view's members); the step's row says the diagram is written as a Table over that query, and `-doc-number-figures` counts it among the tables. A table whose definition is refused (no query form) is refused in its place, the reason given, rather than drawn as that listing. A diagram written as a graph view — an activity diagram as an `ActionFlowView`, a state machine diagram as a `StateTransitionView` — is drawn like any other; one whose view renders as textual notation (a sequence diagram, whose Interaction is written as a scenario and not as the occurrence parts a `SequenceView` draws; an activity or state machine diagram whose behavior is not written as a definition) is refused with the reason, since a document draws no text view. A diagram that shows nothing — its tool lists no element and its stream draws nothing, or free symbols only (a diagram of pasted pictures draws them, so its figure is written) — would be an empty figure, so no `Diagram` is written for it: the step is reported mapped (approximated when the archive cannot tell what it shows) with the reason, and its caption stays as a paragraph, as DocGen shows it. An `Image` whose chain holds no diagram is mapped as drawing nothing, the note saying what the chain held instead |
| `Dynamic View` | a nested `Section` with the called activity's title, lowered the same way; with `loop = true`, one such `Section` per element the chain collected, titled by its `titles` entry, else the element's name, each lowered over that element alone; an activity that calls itself is refused, since a recursive section has no static spelling |

The diagrams among the collected elements are no query's rows — a migrated diagram is a view —
but each step transforms them beside the query so an `Image` shows what the chain kept, as
DocGen's does: the chain starts on the diagrams the view exposes or the node targets, and
follows the source elements it collects so that `CollectOwnedElements` gathers the diagrams
they own (to `depth`) — the way DocGen finds the figures of an exposed package or block — a
name filter matches the diagram's name, a metaclass or stereotype filter keeps a diagram for
`Element`, `NamedElement`, `Diagram` or the stereotype that is its diagram type,
`FilterByDiagramType` keeps those of the types named, a sort orders them and the source
elements they are collected from as `OrderBy` orders its rows — by name, or by the `doc` the
migrated declaration carries (a diagram's is its own comment), those without one last, ties
in place — a rejoin unites the branches'
diagrams once each, `CollectOwners` adds the diagrams' owners to the query as
`Named(qualifiedName = (…))`, `CollectThingsOnDiagram` reads what they show, and any other
collect drops them. An `Image` after a filter that kept no diagram draws nothing and the
report says which filter emptied it; one after a step whose result is known only when the
query runs is refused, since which diagrams it would draw is not known, and so is one after a
step with no query spelling, as every other presentation step downstream of it is.

A UML Constraint on a «Document» or «View» class whose specification is a `uml:Expression`
tree with no symbol whose every operand is an `InstanceValue` naming no instance (a
collaborator's presentation constraint) spells nothing, and is skipped as notation-only rather
than refused; this is the expression translator's rule for such a tree wherever it stands (see
[Mapping](#mapping)), not a document rule.

#### Expression columns

A `TableExpressionColumn` is written as a `Column` computed over the row when its `expression`
is a bare query property (`name`, `documentation`, `qualifiedName`, `owner`, `id`) or falls in
the OCL subset the migrator reads: a navigation chain `a.b.c`, `->size()`, `->isEmpty()`,
`->notEmpty()`, `->select(x | …)`, `->reject(x | …)`, `->collect(x | …)`, `->exists(x | …)`,
`->forAll(x | …)`, `->asSet()`, `oclAsType(T)` (a cast, written as the kind the
navigation reaches), `=`, `<>`, `and`, `or`, `not`, string, integer and Boolean literals. Each
UML metaproperty the chain names is written as the v2 navigation that carries the same relation
over the migrated model, so the cell is computed when the query runs, never pinned at migration
time:

| OCL over the row | written |
| --- | --- |
| `_typedElementOfType` | `RelatedElements(source = row, relationshipKind = "typing", direction = "incoming", maxDepth = 1)` — the features typed by the row |
| `end` (a connector's) | `row.connectorEnd` |
| `end.role`, `end.appliedStereotypeInstance.slot->select(… 'propertyPath' …).value…element` | the end's `chainingFeature`s — the connect expression's feature chain — its last the role and the others the nested path |
| `end.role.type`, `type` of a part or port | `.type` |
| `end.role.type` member `direction` (a flow property's) | `.type.member->select {in f; f.direction->notEmpty()}.direction` |
| `name`, `documentation`, `owner`, `qualifiedName` | the same query property |
| `->size()`, `->select`, `->exists`, … | `->SequenceFunctions::size()`, `->ControlFunctions::select {in x : <kind>; …}`, `->ControlFunctions::exists {…}`, …; `->asSet()` is `->DocumentQueries::Distinct()` |

A `->select(…).name` over the parts a connector end passes through is written as the names
collected: a cell holds every value, comma-joined where a table renders it, as DocGen prints a
collection one value per line. The row's kind is written as the `in row : …` parameter from the
chain's result kind (a `KerML::Kernel::Connector` for connectors, `KerML::Core::Type` for types,
`KerML::Root::Element` when the kind is open), and a navigation the kind cannot carry refuses the
column with the expression quoted. An expression outside the subset — `->iterate`, `->sortedBy`,
`allInstances()`, arithmetic, a `let`, a metaproperty the migration does not write — is refused
with the expression quoted, as before.

A step with no query spelling — `SortByAttribute(Value)`, `SortByProperty`,
a `*ByExpression`, a
`TableExpressionColumn` beyond the subset above, a
`CollectFilterUserScript`, a user script — is refused with the offending construct quoted,
and so is every presentation step downstream of it, while the section and its independent
siblings are still written. A malformed document — a view whose `Conform` names no viewpoint,
a viewpoint whose `method` names no element or one that is not an activity, a method with no
initial node or a dangling control flow, a `depth` that is not a whole number, a
collaborator paragraph whose `viewId` or `ownerId` names no view, an empty paragraph — is
reported the same way. Where a model member named `DocumentQueries` would shadow the library,
every reference is written `$::DocumentQueries::…`. A section, paragraph, table, list or diagram
block declares members of its own (`title`, `rows`, the nested sections), and a reference written
inside it is qualified past whichever of those it would otherwise resolve to — a section named
like a package of the model names that package's view as `<Model>::<package>::…`.

#### Rendering a migrated document

A migrated document is rendered as any other, by its qualified name (see
[Rendering a document as HTML](cli.md#rendering-a-document-as-html) and
[as PDF](cli.md#rendering-a-document-as-pdf)):

```bash
sysml Model.sysml -render-document "'Model Documents'::'Design Document'" -o design.md
sysml Model.sysml -render-document "'Model Documents'::'Design Document'" -doc-form html \
    -doc-title-page -doc-toc -doc-number-sections -o design.html
sysml Model.sysml -render-document "'Model Documents'::'Design Document'" -doc-form pdf \
    -doc-title-page -doc-toc -doc-number-sections -o design.pdf
```

What DocGen adds around a document's content — a title page, a table of contents and numbered
headings — is no part of the DocGen model and none of a `Document`'s: it is asked of the run,
with `-doc-title-page`, `-doc-toc` and `-doc-number-sections`, and shapes the HTML page and the
PDF alike: the title on a page of its own, a `Contents` section listing every section by number,
and headings numbered by nesting, `1`, `1.1`, `1.1.1`. Markdown has no page shell to put them in
and refuses the three, so `-doc-form markdown` writes the title as its first heading and the
section tree as nested headings, unnumbered. The rendered figures are the migrated views: a
block or internal block diagram drawn from its exposures, an activity or state machine diagram
drawn from its graph, each positioned where the MTIP layout put it when `-layout` was given
(see [Layout from an MTIP export](#layout-from-an-mtip-export)) — and showing, in every
`-diagram-form`, the elements the layout placed: an exposed package the source diagram did not
draw stays out of the figure rather than expanding into its whole contents, and
`-render-unplaced strip` adds the unplaced elements; a diagram the
migration left out of the document (empty, or rendered as textual notation) is absent from the
render and the report says why, so a rendered document holds no empty figure. A table cell over
a multi-valued slot (`attribute :>> tCalibNB = (69.0, 98.0);` under a column declared `[0..*]`)
lists its values in order, `69, 98`, as DocGen's did, and one over a slot with no value is empty.
Styling beyond what the model carries — a cover image, a tool's fonts, its header and footer —
is not invented; `-html-theme` and `-html-css` take a stylesheet of your own.

The whole set of a model's documents is rendered with `-render-documents <dir>` (see
[the CLI reference](cli.md#rendering-a-view)): every document in one directory, linked to one
another. A model whose documents repeat a short name across packages — DocGen templates
instantiated in several places — renders each to its own file, since the file is named by the
qualified name; naming one of them to `-render-document` by the short name alone is refused
with the qualified name of every candidate. A document that cannot be rendered does not stop the
set: the others are written, a page stating the error stands in for it, and the run lists each
such document and exits `3`.

#### Cross-references in documentation

MagicDraw and Cameo store an element's documentation as HTML, and two things in it refer to
other elements: a hyperlink to a model element, `<a href="mdel://<xmi:id>">text</a>` (the
text is what the element was called when the link was made, kept current by the tool), and a
View Editor cross-reference, `<mms-cf mms-element-id="<id>" mms-cf-type="name|val|com">[cf:…]</mms-cf>`,
whose body is the text the editor last cached for it. The editor's links to a view —
`<mms-view-link data-mms-element-id="<id>">`, and a hyperlink to its own page for the view,
whose URL names the view by `viewId=<id>` or `/views/<id>` — are hyperlinks to the view. All
are resolved through the export —
the id is the element's `xmi:id`, a diagram's included — before the HTML is reduced, so the
prose reads as the tool printed it rather than as its markup:

- In a document paragraph (a view's documentation, a `Paragraph` step, a collaborator paragraph),
  each resolved reference is a `Ref` run between `Span` runs of the prose around it, in order.
  Its target is the block of the same document standing for the element — the `Section` of a view,
  the `Diagram`/`Image` of a diagram, the `Table` of a table — so the renderers label it `Section
  N.N - Title`, `Figure N` or `Table N` and link it, as they do a native reference; a view or
  diagram shown elsewhere is referenced as its own `view` and any other element by name, each
  through its metadata (`E.metadata`, the form that names any element as a value), which
  renders as the element's current name (in HTML with its qualified name on the link). A
  hyperlink takes the label of the block it links, as Cameo's DocGen printed it; a `name`
  cross-reference keeps the target's name as its text, linked to the block. `val` reads
  the value of the slot or property, as the text of its literal at migration time; `com`
  the target's own documentation (a comment's own body, when it names one), as text — the last two are approximated with a note saying so,
  since the paragraph does not follow the value afterwards, and a `val` of a property holding no
  value, or a `com` of an undocumented element, prints nothing. A `val` or `com` that reaches
  back to the text being written — a value whose literal cites itself, two comments citing each
  other's documentation — ends there, printing nothing for the turn back, noted. A reference to a
  diagram no view is written for, and one the prose runs into with no space between
  (`<a …>Mount</a>'s`, which the spaces joining a paragraph's runs would split), are written as
  the target's name in the prose, noted on the paragraph. A paragraph with no resolved
  reference is written as before, its `text` attribute.
- Everywhere else — a `doc` comment, a requirement's `Text`, a stereotype tag, a note on a
  diagram — a reference reads as the target's current name (`val` and `com` as above), as
  Cameo prints it. A hyperlink whose text is not the target's current name is written with the
  current name and the comment's row notes the text it carried.
- A reference to an element the export does not contain — a View Editor table or figure that
  was never in the model, a slot of a deleted instance, a link to a deleted element — is
  dangling: an `<mms-cf>` prints nothing in a paragraph, as Cameo did, and its cached text with
  the `[cf:…]` wrapper removed in plain text (the name it last had), while a hyperlink keeps its
  text in both; each is noted on the comment's row (`names an element the export does not
  contain: <id>`), which is approximated, so the ledger and not the prose carries the loss. No
  `[cf:…]` is ever printed.
- The spaces the dropped markup leaves (`the  Post  Segment-Exchange  Alignment  and/or`) are
  collapsed in the same pass; the line breaks `</p>` and `<br>` stand for are kept. A body
  with no markup is text as written, its spacing and tabs included.

The mapping has been run over the XMI of the [OpenMBEE TMT SysML model](https://github.com/Open-MBEE/TMT-SysML-Model)
(27 MB; 49,116 elements once the nodes and edges of its behaviors are counted): it writes 60 MB
of notation that analyses without an error. Nine elements in ten map or are approximated
(32,102 mapped, 12,378 approximated, 4,636 unmapped), figures the
[TMT migration gate](../project/tmt-migration.md) pins. Over half of the unmapped rest (2,447)
is instance specifications with no classifier; the remainder is dominated by the time and
duration observations and constraints of interactions and by simulation verdicts stored in
slots of constraint properties.

## Profiles and stereotypes

A v1 model's profile layer — the `uml:Profile`s it defines, the `uml:Stereotype`s in them and
the applications (`<Org:Org_Requirement base_Class="…" Rationale="…"/>`) — is read as three
kinds of provenance, each written differently.

**Standard profiles** (OMG SysML and UML, in the OMG or Papyrus namespaces, and the copies a
tool bundles under `SysML`/`UML Standard Profile` roots) classify: «Block» makes a `part def`,
«Requirement» a `requirement def`, and so on through the mapping table. The profiles themselves
are skipped; v2 has the constructs.

**The modeling tool's own profiles**, recognised by exact namespace path under
`magicdraw.com`/`nomagic.com` — `/spec/Customization/…`, `/schemas/DSL_Customization.xmi`,
`/schemas/UI_Prototyping_Profile.xmi`, `/schemas/SimulationProfile.xmi` — configure the tool,
not the model. Their profiles are skipped, and so is the content they mark, with a reason naming
what it is: specification-dialog customization («Customization» classes and
«derivedPropertySpecification» properties, whose structured-expression bodies are not
translated), UI prototyping mockups, or simulation-tool configuration other than the
«SimulationConfig» run configurations, which [migrate](#run-configurations).

A stereotype of one of these profiles makes an element the tool's own only when it defines the
element's kind and the element holds nothing of the model; otherwise it annotates model content,
which migrates as such with the stereotype as an `AppliedStereotype` marker. The rule is the
same for every tool profile and at every depth:

- a model, package or profile is never the tool's own: its members are each decided on their
  own, so a tool stereotype on the root model (Cameo's «NumberOwner» numbering settings, for
  one) leaves the whole model migrated;
- a stereotype extending an abstract metaclass (`base_Element`, `base_NamedElement`,
  `base_Classifier`, …) applies to elements of every kind, so it defines none and only annotates;
- an element with a standard stereotype, a behavior, or a classifier that is active or names a
  classifier behavior is the model's however the tool also marks it, and so is an element owning
  any of these, or a package, at any depth — a mockup class nesting a block is written, the
  block inside it.

What is left is skipped: a plain element with nothing of the model in it whose stereotype
extends its own metaclass (a «Button» class, a «Customization» class, a
«derivedPropertySpecification» property). A host alone decides nothing: Cameo gives every locally defined profile a
`http://www.magicdraw.com/schemas/<Name>.xmi` namespace, so a profile there that is not one of
the known paths is a user profile.

**User profiles** — every other profile the document defines, on any host — are written as
packages of `metadata def`s, at the place the profile sits in the model, because that is what a
user stereotype is in v2. The package is written like any other: its enumerations become
`enum def`s and its comments `doc`s. Each stereotype becomes a `metadata def` whose tag
definitions are the stereotype's owned attributes: an `attribute` typed `ScalarValues::String`,
`Integer`, `Real` or `Boolean`, or by the `enum def` or `attribute def` the attribute's type
becomes; a `ref` when the type is a metaclass, a block or any other element, with the v1
multiplicity (`[0..*]`) and collection (`ordered`, `nonunique`). The `base_*` attributes and
`uml:Extension`s that bind the stereotype to the metaclass it extends are skipped with that
reason: v2 metadata applies to any element, and the migrated model applies it where v1 did.
The "profile or library content" skip covers the standard and tool profiles only; a user
profile is model content, so everything else in it — enumerations, value types, comments,
nested packages — migrates as it would anywhere in the model.

Generalization between stereotypes is followed, transitively, through every general, whether
the general is in the document, in the OMG XMI (`href="…/SysML.xmi#SysML.Requirement"`, with or
without MagicDraw's `referentPath`), in a Papyrus pathmap
(`pathmap://SysML_PROFILES/SysML.profile.uml#…`), or in a tool's bundled module. It decides
two things:

- **What an application means.** An application of a user stereotype applies every standard
  stereotype among the definition's generals too: a class stereotyped «Org Requirement» :>
  «Requirement» is a `requirement def`, its `Id`/`Text` (in either spelling) the short name and
  `doc`, exactly as a direct «Requirement» is; an `Abstraction` stereotyped «Checked By» :>
  «Verify» is a `verify`; a «Probability» descendant weights its edge. The user-added tags —
  those the standard general does not define — become the metadata usage `@Profile::'Org
  Requirement' { Rationale = "…"; }` in the same body, so nothing is written twice and nothing
  is lost. Diamonds and multiple generals all apply; a cycle is walked once. A same-named
  stereotype with no standard general («Requirement» in `Legacy`) means nothing standard: the
  class is an `occurrence def` with a `@Legacy::Requirement { Text = "…"; }` usage.
- **What a metadata def specializes.** A user stereotype specializing another user stereotype
  in the document writes `metadata def B :> A`; one with no user general writes no `:>`, since
  every `metadata def` specializes `Metadata::MetadataItem` implicitly; a standard general is
  carried by the applications instead and adds nothing to the def; a general the document does not define
  (an `href` into a used project not in the archive, or an id the document lacks) is not
  written and the report says so; the edge closing a generalization cycle is not written
  either, since v2 forbids the cycle, and the report names it.

**Generals outside the document.** MagicDraw and Cameo archives apply the stereotypes of their
used modules — the SysML profile, the tool's customizations — without defining them; what the
archive holds instead is a *snapshot* of each module (`…shared_umodel.snapshot` entries), which
declares the module's stereotypes with their generalizations. Those generalizations are
followed as the document's own are: a class stereotyped «Subsystem», which the tool's SysML
profile derives from «Block», is a `part def`, mapped, with nested parts and ports, connection
defs typed by it, and tables filtered by it (rows filtered as blocks, with the note) all as for
a «Block»; its own kind is kept as an `AppliedStereotype` marker, `stereotype = "Subsystem";`.
A snapshot's generalizations count whatever module declares them — a user profile module's
«Structural» :> «Block» classifies and filters as «Subsystem» does — and a stereotype the
document itself defines as specializing a module's stereotype by `href` inherits the
snapshot's generalizations through it: «Instrument» :> «Subsystem» is a block, and its classes
carry `@Tailoring::Instrument` as a user stereotype's classes do.
When no snapshot declares the stereotype either — a plain XMI export — the tool's block
stereotypes are known by name: «System», «Subsystem», «Domain» and «External», applied under
the OMG SysML namespace, which MagicDraw's SysML profile defines as specializations of «Block»
and the SysML Plugin's element descriptions document as blocks
([System](https://docs.nomagic.com/display/SYSMLP2022x/System),
[Subsystem](https://docs.nomagic.com/display/SYSMLP2022x/Subsystem),
[Domain](https://docs.nomagic.com/display/SYSMLP2022x/Domain),
[External](https://docs.nomagic.com/display/SYSMLP2022x/External)). Such a class is a `part
def` too, approximated with the reason that the generalization is taken from the tool's
documented profile rather than the archive; under `-strict` the kind is the line comment
`// applied stereotype «Subsystem»`, as every marker is. The table reaches only applications in
the SysML namespace that no document or snapshot declares: a user profile's own «Subsystem», in
the document or in a module's snapshot, means what its own generalizations say — nothing
standard when it has none — and a snapshot's generalization by `href` into the OMG profile
(`SysML.xmi#Block`) counts as the standard general it names, bundled or not.

### Stereotype markers

A stereotype the element's v2 form does not carry is never written as a comment next to the
element: a modeling tool renders a package-owned comment as a note on every diagram. It is kept
instead as a `MigrationMetadata::AppliedStereotype` metadata usage in the element's body —
`stereotype` naming it, `profile` its namespace when the document does not define it, and `tags`
the `tag = value` pairs no v2 feature holds — so tooling can still query it, and the `-portable`
output inlines the library package as it does `SynthesizedName`. Three cases write one:

- a stereotyped dependency the mapping keeps as a plain `dependency` (a «Trace», a «Copy», an
  «Allocate» whose ends cannot type an allocation): the dependency is also *named by its kind*,
  `dependency 'Speed Requirement traces Engine' from 'Speed Requirement' to Engine { @MigrationMetadata::AppliedStereotype { stereotype = "Trace"; } }`,
  as a «Refine» or an include is named `'A refines B'` / `'A includes B'`, so the kind is on the
  line a diagram draws; a relationship the author named keeps its name;
- a classifying stereotype with tags no v2 feature holds (`«Block» isEncapsulated`, a
  «ValueType»'s `unit`, a «Stakeholder»'s `concern`, a «SimulationConfig»'s tool settings);
- an application from a profile the document does not define, or one with no v2 meaning.

Under `-strict`, which names no OpenSysML library, the marker is a line comment
(`// applied stereotype «Critical»: level = high`) — not a model element, so no tool draws it —
and a plain dependency's name alone carries its kind. The source element is reported as
approximated: its finding distinguishes stereotype and tag text retained in a comment from
an annotation omitted entirely, and identifies any profile URI lost from the structured marker.
Combining `-strict` with `-portable` does not restore that metadata. Documentation (`doc`, v1 Comments) and the
`/* not migrated: … */` records of refused elements are comments as before.

An application is written as metadata only when the document defines its stereotype: an
application from a profile that lives in a used project the archive does not bundle, or from an
unknown namespace, stays an `AppliedStereotype` marker naming the profile, and the report notes
once per element that the profile is outside the document. Tag values are written by the tag's type — a string,
integer, real or boolean literal, an enumeration literal by name, an element reference by the
shortest name resolving where the usage sits — and a value that does not fit (an unknown
literal, a reference to an element not written, a tag the stereotype does not define) is kept as
a comment inside the usage, approximating the element with the reason. Rich text a tool stores
as `<html><body>…</body></html>` becomes plain text, as a requirement's `Text` does, its
cross-references read as the names of their targets
([Cross-references in documentation](#cross-references-in-documentation)).

One tool stereotype is read as a type, not kept as a comment: MagicDraw's «typeModifier» on a
property or parameter, whose tag spells a C-style shape after the type. `[]` on a feature
whose declared multiplicity is `[1]` or absent writes `[0..*] ordered nonunique`, and `[n]`
writes `[n] ordered nonunique`, so the feature is the sequence the tool meant — `ordered`
alone, with the drop noted, on a usage that must be unique (the `isUnique` row); `*` (and `&`)
on a part or item property held by value writes it `ref`, a reference rather than a
containment. A shape with no v2 form is kept in the `AppliedStereotype` marker with the reason
in the report: `[][]`, `[n*m]` and other two-dimensional shapes (a multiplicity has one
dimension), `[]` on a feature already declared a collection (a collection of collections has
no multiplicity) or whose declared bounds are not natural numbers, `*` on an attribute or on
a parameter (neither is held by reference), and a tag that is not one of these spellings. A
same-named user stereotype outside the MagicDraw profile namespace is a `metadata def` like
any other.

### Adjunct properties

SysML v1 gives a behavior or block a property for something that is not a property — a call
action of an activity, a connector of a block — by applying «AdjunctProperty» to a property whose
`principal` names that element, so the element can be an association end, be allocated or be shown
in a compartment. In v2 the principal is already a usage, so the pair is written once: as the
usage the principal is written as.

| Principal (SysML v1.6, 8.3.2.2) | The one usage |
|---|---|
| `CallBehaviorAction`, `CallOperationAction`, `StartObjectBehaviorAction` | the action usage of the call, `action fill : Fill;` |
| `Parameter`, or the `ActivityParameterNode` standing for one | the parameter, `in level : Real[1];` |
| `Variable` | the private feature of the variable, `private attribute count : Integer;` |
| `Connector` | the connection usage, `connection feed connect pump to tank;` |
| `State` with a `submachine` | the state usage, `state Cycling : Cycle { … }` |
| `InteractionUse` | the occurrence usage of the referenced interaction, `occurrence priming : Prime;` |
| `CentralBufferNode`, `DataStoreNode`, `ExpansionNode` | the usage the node is written as, when it is written as one; a buffer the flows through it replace has none, and the property is then written apart |
| `InputPin`, `OutputPin`, `ValuePin`, `ActionInputPin` of a `CallBehaviorAction` | the parameter the call is written with: the called definition's, by position (`fill.into` for `action fill : Fill;`), or the one the action declares for the pin when it is typed by no definition. A pin past the definition's parameters is not written, and a pin of any other action is not collapsed; the property is then written apart |

The property declares nothing: no `ref action`, no name of its own (v1 requires it to bear the
principal's name, so the principal keeps the name the two share rather than becoming `name 2`), no
`AppliedStereotype` marker. Its report entry is **mapped** and gives the usage's qualified name.
Whatever referred to the property refers to the usage: an association the property is an end of
writes that end as `end call : Fill crosses run.call;`, an «Allocate» from it as
`allocate source.empty to target;`, and a diagram that shows it exposes and lays out the usage. The
usage keeps the principal's kind, type and multiplicity; the property's, which v1 constrains to
agree with or generalize them, are not written. Anything else the property owns (a default value, a
comment) has no place on the usage and is reported **unmapped**.

Three cases give way so that the output still resolves, each with a note. A variable is written
`private` unless an association end crosses it through its adjunct property; it is then written
without `private`, since no path reaches a private feature; that holds as well when the property
belongs to a specialization of the variable's activity. A principal nested in a structured
node, or a pin, which is nested in its action, is reached by a chain (`stage.rinse`, `fill.into`),
which a connector end, an allocation and a view's `expose` take but an association end's `crosses`
does not, so that end is written uncrossed. A pin a diagram shows by its own symbol is still not
exposed; only the adjunct property's symbol exposes the parameter. A further stereotype applied to the property
(other than a tool's notation profile) is not written, since the usage carries no application of
the property's, and the property's entry is **approximated**.

The collapse applies only where the v1 constraints that tie the two together hold. Otherwise
the property is written as it would be without the stereotype, the principal as it would be
without the property, the application is kept as an `AppliedStereotype` marker whose `tags` name
the principal, and the property's entry is **approximated** with a note beginning
`«AdjunctProperty» is not collapsed into its principal:` and one of

- `its principal is not in the document` — the tag is unset or names an id nothing defines;
- `its principal … is a <Type>, which SysML v1 admits as no principal`;
- `its principal … is owned by <owner>, neither its owner nor a generalization of it`;
- `its type is neither that of its principal … nor a generalization of it` — the behavior a call
  invokes, the state machine or interaction referred to, or the type of the connector, node,
  variable or parameter;
- `its principal … is a pin of the <Type> …, and only a pin of a call behavior action is written as
  one usage with its property`;
- `its principal … is not written as a v2 usage` — the principal is refused, inlined or elided.

Neither half of the pair is dropped in any of these cases.

## Behaviors

A behavior is migrated so that it *runs*: the `action def` an activity becomes is a token flow
the [action executor](../guide/06-behavior.md) performs, and the `state def` a state machine
becomes is one the state debugger steps. Every generated model is gated to analyse clean, and
the migration tests execute a generated activity and a generated state machine, not only parse
them.

Every name the migration makes up because the source had none — an edge's spelling from its
ends, a node's kind made unique (`decide`, `fork2`, `final`), the `unnamed` and typed-after-type
refs, an anonymous end named for its type — is recorded in the body it is written in, once per
body, as `metadata MigrationMetadata::SynthesizedName about 'start to call', 'fork', final;`
(`$::MigrationMetadata::` where a member shadows the library). The names stay as written and
keyed by — an `expose`, a route, a qualified name all reach them — and what reads the model can
tell them from names the source gave: the [graphical renderings](../project/view-rendering-forms.md#node-labels)
draw such an element as its source did, unnamed — a bare control-node symbol, an edge with no
label — and every other name as it is. `MigrationMetadata` is a bundled OpenSysML library, not a
standard one; a v1 name is never marked, however it was spelled, and a model whose bodies hold
no made-up name gains no line. A member the migration made up that stands for no v1 element at
all — the join several edges into one node wait through, the fork several edges leave one node
by — is marked besides as `metadata MigrationMetadata::StandIn about wait;`, so a rendering can
tell it from a v1 node the source merely left unnamed: no diagram symbol stands at a stand-in,
and a positioned rendering draws the edges through it as one, where an unnamed v1 fork is drawn
as its bar.

A root declaration — a root Model or a root package of the document — named like a standard
library root package — `Requirements`, `Views`, `ScalarValues`, and the rest — is renamed, since
a qualified name starting with that name would resolve to the library package instead: a bare
identifier becomes `<name>Model` (a root `Requirements` writes as `package RequirementsModel`),
any other name gains `" Model"`, and a taken result adds ` 2`, ` 3`, … until it is free.
References into the package follow the rename, the declaration is annotated
`metadata MigrationMetadata::LibraryNameAvoided about <written> { sourceName = "<source>"; }`
once per renamed root at the document's top level, and its report entry is approximated with the
note `written as <written> since a root package named <source> would be hidden by the standard
library's <source>`. An opaque expression copied verbatim has its references through the
renamed root rewritten to the new name too, wherever a nearer element does not take the source
name. A member of the root Model, like any nested package, keeps its name: it is reached as
`<Model>::Requirements`, and inside the Model's package the library's own root is named
`$::Requirements::…` where that member would shadow it.

**Activities.** The nodes are written first, then the edges. A node's name is its v1 name when
it has one, else its kind (`call`, `decide`, `fork`, …) made unique within the activity. A
call action is `action call : Def;`, so the callee's flow runs as a nested performance; its pins
are `bind`/`flow` statements from the object flows that reach them. An object flow between two
actions is a `succession flow`: the target waits for every succession flow that reaches it, and
each succession flow leaving a node starts its target beside the node's other successions, as
after a fork. A node several control flows leave without a fork is written through one
(`fork fork2;`), and a node several control flows reach without a join waits through one, both
reported as approximations. An opaque action whose body is a
script is read statement by statement through the [opaque-language subset](#the-opaque-language-subset):
`i = 1; GS_Found = false;` becomes two `assign` statements, `i += 1` an
`assign context.tcs.i := context.tcs.i + 1;`, and the body is kept as a comment naming its language
and the token refused when any statement is outside the subset or names something unwritten.

**Activities of a block.** A v1 activity a block owns is an `action def` nested in the
`part def`, and a call of it `action call : Def;`, when its body reads nothing of the block: a
definition nested in a type is not a feature of it, so v2 gives it no access to the block's
features, and the pilot implementation rejects `accept sig via rx`, `perform action x ::>
motor.spin` or `p = bias` written in one. An activity whose body does read or write a feature of
the block — an attribute it assigns, a port a signal arrives at, an operation of a part it calls,
a `«Probability»` property, or another activity of the block already written so — is written
instead as an `action` usage of the `part def` carrying the body, `action run { … }` (`perform
action run { … }` for the classifier behavior, which every object runs from creation), named in
lower case as a usage is (`Run` → `run`; `Drive` stays when a part `drive` already exists); its body
runs on the object and reaches its features by their bare names. What names the activity then
names the usage: a call from another behavior of the block is `perform action x ::> run;` (`::>
tcs.run` from a swimlane representing the part `tcs`, `::> obj.op` for an operation of the
object a call's target pin holds), an interaction's receiving event `perform action x ::> Part::op { in p =
arg; }`, a simulation configuration `perform action run ::> target.run;`; a call whose target is
not an object reached from `this` — a parameter, an object the activity creates — or one from a
state's `entry`, `do` or `exit`, whose `state def` reaches no feature of the block, is one no
usage of the block can stand for, so such an activity stays an `action def` with `action x :
Def;` calls. A reception whose
signal arrives at a port, or whose method is such a usage, is likewise `perform action sig
{ action receive accept sig : Sig via rx; perform action run ::> apply { in value =
receive.sig.value; } first run then receive; }`, the payload of a sibling accept reached by dot
notation. The report notes each: "written as an action usage of `Block`, which a call on an
object performs, so its body runs on the object and reaches its features".

**Swimlanes.** An `ActivityPartition` that `represents` a property of the activity's context
block names the object whose features the nodes inside it read and write: a body `i = 1` in
the partition of the part `tcs` is `assign context.tcs.i := 1;`, and a guard `GS_Found` on an
edge whose source sits in that partition is `if context.tcs.GS_Found`. Names are looked up among
the node's own pins first — the tool binds a pin as a script variable, so a pin `Retries` on a
node in the partition is the value flowing into that node, not `context.tcs.Retries` — then in the
represented object, then among the activity's own parameters and locals, then in the owning
block; a nested partition reads through its enclosing ones (`context.tank.valve.open`), a
partition representing the context block itself reads `this`, and one representing a classifier,
or a property of one, that the context holds only through a chain of composite parts reads
through the whole chain, however long (`context.site.control.rack.controller.status`), when exactly
one such chain exists. A body's explicit `this` is the same object: the tool runs a node in a
partition in the represented object's context, so `context.status = true` there is the part's
`status`, and a feature the part lacks is refused (`Tank has no feature level`) rather than read
from the context block — a node that needs the block's own features sits outside the partition
or in one representing the block. A node in no partition, and a
partition whose `represents` is unset, names an id the document does not define, a property
with no v2 type, or a classifier the activity does not run in, fall back to the activity and
its block, and the partition's report line says which of these it is. A node held by two
partitions that do not nest — a diagram's two dimensions — resolves through the one that
represents an object when the other represents nothing, and through either when both represent
the same object; when they represent different objects, no partition applies, the node's names
fall back to the activity and its block, and both the node's and the partitions' report lines
say so. An edge in no partition takes its source node's partitions, its target's only when
the source is in none — so a guard leaving such a node is refused the same way, never read
through the target's partition. A name read through a part that holds more than one object —
a partition representing `cells : Gauge[2]`, or a dotted path `cells.reading` — is a
collection, so it feeds `java.util.Collections.max` but not arithmetic or a scalar assignment,
and an assignment through it (`cells.reading = 1`) is refused as writing several objects; a
`CallBehaviorAction` in such a partition runs in the caller's context, no one of the objects
performing it, and its report line says so. A part whose multiplicity is not written in numbers
(`banks : Bank[1..n]`) may hold one object or several, and the migrator cannot tell which: a
name read through it, a partition representing it, and a partition whose object is reached
through it are refused with the part named, never read as one object. The partition's comment
stays as documentation of its membership; its verdict is
*mapped* when a name was resolved through it.

**The clock.** The tool's time variable — `simtime`, or whatever the model's
`SimulationConfig.timeVariableName` names — reads the simulation clock, so a body reading it
is executable; the report line names the configuration that names it, or counts the
configurations when several do. The variable is the tool's global — every configuration's
name is recognized in every body, whichever activity the configuration targets — so a
parameter, pin or property of the same name visible where the body lands shadows it and is
read as that feature. `Time_Acq_Total = simtime;` is
`assign context.Time_Acq_Total := localClock.currentTime;`, and
`Time_Acq_Total = simtime - Time_Acq_Total;` the elapsed time since. `localClock.currentTime`
is the standard library's own form (`Occurrences::Occurrence::localClock`, a `Clock` whose
`currentTime` the [runtime](../guide/06-behavior.md#reading-the-clock) evaluates against the
run's clock), so a migrated model needs no extension library and the attribute is one a run
reports: `-observe this.Time_Acq_Total`, or `%runs` with the same. The clock is read, never
written: a script assigning `simtime` is refused. A `DurationObservation` whose two events are
nodes of the activity is the same bookkeeping written for the modeler: an `attribute` of the
`action def` named after the observation, stamped when the first node starts and assigned the
elapsed clock when the second ends (`firstEvent` chooses, per event, the instant the node's
execution enters it or the instant it exits, as UML defines; UML gives the omitted flag no
default, and the span then covers both nodes whole, from the first's start to the second's
end; a node executed again in a loop
stamps again, so the attribute holds the span between the latest executions of the two
nodes). An initial node is the point the activity's `start` reaches, so an observation
beginning there is stamped right after `start`, before the activity's own wait and its first
nodes, and spans the run when it ends at the final node; a flow final is the point a token
ends, so an observation ending there is stamped as the token reaches it, before `done` (the
edges into it lead to the stamp, through a `merge` when there are several); only an action has
an end of its own, so a flag asking for the end of an initial, final, flow final or control node
is refused with the node named. Both attributes are `[0..1]` with no default, and the elapsed
clock is assigned only when the stamp has happened, so a run that reaches neither node, or only
one, leaves the attribute without a value — a blank cell in the `-observe` table, outside the
summary — rather than a duration of zero; observations whose events are not nodes of the
activity, whose `event` list names an element the document does not define (the observation
is refused whole, never read as the one event that does resolve), and observations owned
outside any activity, are comments whose report line says which.

**The object an activity acts on.** A block's own activity acts on the block's object. In
SysML v2 `this` inside a behavior definition is typed `Occurrence` (`Occurrence::this : Occurrence[1]`,
bound to the performer only when the definition is performed), so a block's features are no
members of it and a definition owned by a block cannot name them through it — it reads them through a reference parameter the migration appends after its declared ones, `in ref context : Host;`,
spelling them `context.tx`, `context.level`, `context` where a bare `this` value stood. The
same holds of every block-owned definition whose body needs its owner — an activity reading
the block's features, sending through its ports, passing the object on — and of an activity no
block owns, or one whose sends, accepts and calls all go through the ports of another block,
which acts in v1 on whichever object ran it and takes the parameter for it. A call binds the
parameter inside the call usage's own body by redefinition: `in ref :>> context = this;` where
the caller is the block or one of its usages, and `in ref :>> context = Caller::context;`
where the caller is itself a definition carrying the parameter. The parameters a call
usage's body declares redefine the definition's own positionally — `action run : Nudge
{ in delta = nudge.delta; in ref :>> context = Caller::context; }` binds `delta` because
it stands where `Nudge` declares `delta` — so the context redefinition goes last, after
the declared ones. A usage the block owns —
states, nested actions, entry/do/exit actions, transition guards and effects — sees the
block's features lexically instead and names them bare (`assign level := value;`), a bare
`this` value staying `this`. A read of the block's features is any name the migration
resolves to one of them wherever the body carries it — an opaque action's body, a guard on a
control flow, a pin's value — the block's own features and, through a swimlane over one of its
parts, that part's (`context.'ESW Seq'.i` in a definition, `'ESW Seq'.i` in a usage) alike; a
name the body declares as a local (`let count = 1;`) reads nothing of the block, and neither
does a body the writer keeps as a comment — a guard or an action outside the translated subset —
since nothing written reads through it. A definition
reading its owner acts on the owner, over the ports of another block its actions name: a send
through such a port loses the port and the report says so. The block is otherwise the one whose
ports the activity or the behaviors it calls
name; activities calling each other in a cycle name the ports of the whole cycle and take the
same block. An activity naming ports of several blocks none of which specializes the others
takes no parameter, and the report says which blocks; an activity naming none accepts through
the ports the signals it waits for arrive at, on the blocks whose behaviors run it. A
definition reading its owner holds nothing over its callers: a definition of the same block
calling it binds its own parameter (`in ref :>> context = Caller::context;`, the block's
activities calling each other in a cycle all taking the block); one of another block binds
the block's object among its parts — one part holding one object, never a collection or a
part whose bounds do not tell — or leaves the parameter unbound and the report says so;
one no block owns takes the block as its own parameter, the block holding as parts the
owners of whatever else it calls — v1 ran the callee on the caller's object, so the caller's
is one of the block.

An action whose input pin must hold a value (`lower` of 1 or more) but which only flows from
parameters nothing values, or from object flows that trace back to no pin or parameter at all (a
buffer nothing fills, an expansion node whose collection is not expanded), can never fire — the
token would wait forever at it — so it is written and reported as approximated with the pin that
starves it, no succession reaches or leaves it, and the report on the activity says
which of its parameters the caller has to value. A call whose target pin is fed from a part of
the context block, or from the activity's `context` parameter, performs the callee on that
object, `perform action x ::> drive.motor.spin;`.

**Values that never arrive.** v1 lets a call fire holding no value for a parameter that must
have one — the callee runs with the parameter empty — so the call is performed all the same,
and the parameter, and every pin and `out` parameter it feeds through any depth of nesting, is
declared admitting no value: its lower bound is written as zero, its upper bound kept, and the
report says on each why a value may fail to reach it (`declared admitting no value: …`). The
reasons are the ones the model itself decides: the call passes no argument for a required
parameter (one with no default and a lower bound above zero; `out` and `return` parameters and
the operation's target pin are not arguments), or the pin it passes is fed only by flows no value
travels — from a parameter nothing values, from an action that is not migrated (an opaque
action's result, or a value specification action whose literal is no value of its result's
type), from a call whose callee gives that `out` parameter no value, judged by the same analysis
of the callee's own activity, or from a call's result pin past the callee's `out` parameters,
which stands for none. Such a flow into a call is bound as any other; one from a source that
will hold nothing is kept as a comment naming it, never written as a `flow` from that feature.
A write of such a value to a feature requiring one is guarded, `if x->SequenceFunctions::notEmpty()
{ assign … }`, so the run neither invents a value nor fails the feature's multiplicity where v1
left it untouched. A signal send is the exception: v2 does not admit `send new Sig(x)` with a
required attribute unbound, so a send passing no argument, or a valueless pin, for a required
attribute of its signal, inherited ones included, keeps its place in the flow but performs
nothing, written as an empty action carrying the token, with the reason in its comment and in the
report. A call whose callee acts on an object the caller does not hold — the method reads
ports of its block, and the caller is a behavior of another block with no part of that type —
is refused the same way, since running it on the caller's object would go through ports it lacks.
A call behavior action that names no behavior yet has pins is written as a declared stub,
`action x { in a : T; out r : U[0..1]; }`: nothing in the model says what it performs, and no v1
relation it stands in names it — an «Allocate» from the action to a part says where it runs, not
what it does, and the report says so — so its pins are declared as its parameters, typed and
bounded as they are, no behavior or value is made up for it, and each output is declared admitting
no value, since nothing computes it. The flows into and out of it are written as for any action;
at run time a flow out of an unassigned output carries nothing, so its target reads the parameter
empty, and a required parameter it feeds is reported as holding no value rather than made up. A
call that does name a behavior keeps the parameters the behavior declares: a pin the behavior has
no parameter for is ill-formed v1, so the pin and its flows are dropped, the reason naming the
behavior and its parameters of that direction, while the call itself stays.

**Control nodes carrying data.** A fork, join, merge, decision or buffer node that lies on no
control path and whose every outgoing edge leads to an action's pin routes values, not control:
the flows through it are written from their sources to the pins it leads to, and the node
itself is reported as routing data only. A control node no edge leaves ends the token that reaches it, as
`done` does — through the stamp or wait a DurationObservation or DurationConstraint places on it, as a
flow final does — and one no edge reaches is skipped as a node nothing refers to. An action whose
input is fed by an object flow from an action outside its control path waits for the value as
well as for the control flow — the flow is a `succession flow` beside the control flow's
succession — but only when the producer runs on every
pass of the surrounding loop; a producer a later pass can skip, through a decision or a guarded
edge, is not waited on, since the wait would starve the consumer where v1 would go on with the
value the last pass left.

**Durations and probabilities.** A `DurationConstraint` on an action is a wait the action's
token takes before it: `accept after 3.0 [SI::s]` for a point interval, and
`accept after RandomFunctions::uniform(1.0, 80.0) [SI::s]` for a proper one — a draw from
the [model seed](../guide/06-behavior.md#seeds-where-the-draws-come-from). A simulation
tool's `min`/`max`/`average`/`random` duration mode belongs to its run configuration, not to
the model, so the interval is migrated faithfully as a random duration and the mode is the
[draw policy](../guide/06-behavior.md#draw-policies-min-max-average-and-random) of the run —
`-draws random -seed <n>` reproduces the tool's random mode, `-draws max` its max mode — which
each migrated configuration records (below). An interval open on one side — `{5s..}`, a max of
`*` — is satisfied by every wait past its bound, so no one delay stands for it and the
constraint is reported with the bound it lacks; the exception is a MagicDraw document, where a
constraint written with one value, `{60s}`, is stored as that min beside a max that is a
duration with no expression, and is written as the fixed wait it shows. «Probability» on the edges out of a decision is
written as `@Stochastic::Probability { p = … }` on each succession: a tag that is a number is
the constant `p = 0.5;`, and one that names a property of the activity or of the block whose
classifier behavior it is — the v1 idiom of an analysis block whose `ProbabilityBTOOP : Real`
each run configuration sets to `1.0` or `0.0` through its execution target's slots — is the
reference `p = ProbabilityBTOOP;`, which the run reads from the object performing the action
when the decision is reached, so the same behavior takes different odds on differently
configured objects. The property must be reachable from the action's execution context: a
numeric property holding one value, visible from the activity or inherited by its context
block; a tag naming anything else leaves the decision unweighted and the report says what it
names. An edge without a tag beside tagged ones takes its share of the remainder, `1.0 -
ProbabilityBTOOP` when the tagged one is a reference; constants that do not sum to 1 are scaled
by their sum, and a constant outside `[0, 1]` leaves the decision unweighted, each reported.
Guards that are opaque English (`[Align BTO]`) are kept as comments and the
edge written unguarded, so such a decision is a scheduling choice the runtime draws at random
with the model seed; the report says so. A guard in English that the subset reads — `TRUE`, a
Boolean property's name, `not Found and i < Retries` — is written as the `if` it means.

**State machines.** A composite state's regions become sub-states of a `parallel` state, so
the orthogonal regions run together — a region holding no vertex is skipped as content
nothing enters, so a machine whose one other region is populated is written inline and its
paths hold no parallel state; a submachine state is a `state` usage typed by the
referenced machine's `state def`, composing through any depth. Triggers are written on the
transition that refers to them — `accept Sig`, `accept after 2.0 [SI::s]`,
`accept when context.temperature > 200.0`, `accept at dawn` for an absolute time the `state def`
holds as a `Time::TimeInstantValue` attribute — and the event's own report line says where. An
event no trigger refers to is not a gap in the migration: nothing would ever accept it, so it
is skipped and the summary counts it apart from profile content. An effect with parameters
reads the accepted signal: the accept names it, `accept sig : Sig`, and the parameters the
signal fits are bound to that name. Entry, do and exit behaviors owned by the state are inline
action bodies, on a submachine state as on any other; those it only refers to are `entry x;`
references.

A region's entry is its initial pseudostate's transition, `entry; then s;`. The initial a
region takes as its own is the one whose transition enters a vertex of the region; a further
one entering the region is refused, as a region has one initial pseudostate. An initial
whose transition enters an *orthogonal* region — a sibling region of the same state, or a
region nested in one, which some tools draw an arrow into from the next region over — is
written as the entry of the region that owns its target, in whatever body that region is
written as: the sub-state of the `parallel` state, or the body of a nested composite state.
Its effect follows the initial-effect rules there and its triggers and guards are dropped as
an initial transition's are; the pseudostate and transition are approximated, the report
naming the region written. When the target's region has an initial of its own entering the
same vertex, the stray one coincides with it and nothing is written twice; when its own
initial enters another vertex the two conflict, the region's own entry is kept and the stray
one is refused with both targets named (`-strict` reports its triggers, guard and effect as
refused with it). An initial pseudostate no transition leaves is no entry, so a donated one
may enter its region; an initial whose transition enters a region of another state — one that
is not orthogonal to its own — is refused, since an initial transition enters its own region.
The owner's default entry into its `parallel` state is written once every region has an
entry, its own or a donated one; a region none of whose initials enters it is listed in the
owner's `no default entry` note.

A state whose entry or do behavior takes parameters is entered by transitions that carry no
arguments, so the parameters are valued from the signal those transitions accept when every
transition into the state accepts the same signal and its attributes match the parameters in
order, type and multiplicity — the signal's own attributes first, then those it inherits from
its generals: the `state def` declares an item of the signal's type,
`item setPoint : SetPoint;`, each transition into the state assigns what it accepted to it,
`accept setPoint2 : SetPoint … assign setPoint := setPoint2;`, and the behavior's parameters
read its attributes, `in target : ScalarValues::Real = setPoint.level;` inline, or
`entry action : Handle { in level = setPoint.level; }` where the state refers to a behavior
written elsewhere, an `inout` parameter bound as `inout` so its value is written back. A state some
transition enters without a signal — from the initial pseudostate, on a time or change event,
or carrying a different signal — or whose parameters the signal's attributes do not fit, keeps
the parameters unvalued and the report says which transition or attribute is the reason; an
exit behavior with parameters is refused the same way, since nothing of the exit carries a
signal. A referred-to behavior whose parameter must hold a value is then not run, as a call
passing no argument for such a parameter is not.

A trigger naming a port of the behavior's owner is `accept Sig via rx`; one naming a port of
another block is written without it and the report says whose port it is. A trigger naming no
port is written plain, and it is also written accepting via each port of the owner the signal
arrives at, so a message a connector delivers to the port is taken as one addressed to the
object is. A signal arrives at a port when the document sends it through a port the connectors
and delegations join to it, when an item flow a connector realizes conveys it there, or when the
port's type — its generals and the interfaces it realizes included — declares a flow property of
the signal's type flowing in (out on a conjugated port) or a reception of the signal; a special
of a declared type arrives as well. A port that is untyped, or whose type declares neither flow
property nor reception, says nothing about what reaches it, so a signal nothing sends there is
not accepted via it and the report names the port left unrouted.

A transition whose ends lie in different regions or nesting levels is written at their
innermost common ancestor and names the far end by its dotted path —
`transition first Idle accept Resume then Work.Run;` — which the runtime executes as
the compound transition v1 meant, exiting and entering the enclosing states along the way; a
local transition from a composite state into its own substate has no v2 form that stays inside
the state, so it is written external and reported as running the exit and entry behaviors. The
pseudostates are written as their StateMachines metadata spellings: `#StateMachines::junction
state`/`#StateMachines::choice state` for the guarded chains, `fork`/`join` to enter and leave
the regions of an orthogonal state, `#StateMachines::shallowHistory
state`/`#StateMachines::deepHistory state` to re-enter what was active when the state was last
left — qualified by the package name so a member named `junction` or `choice` cannot shadow
the metadata, and `private import StateMachines::*;` is added to each package that holds one.
An entry or exit point of a
state machine is a `state` of its `state def` whose own transition continues into the machine,
and a submachine state's connection point references address them by path,
`then Cell.warmStart;` / `first Cell.spent then Idle;`. An entry or exit point of a composite
state (UML `State.connectionPoint`) is a `#StateMachines::junction state` of that state — its transient node, so a
transition in from outside, `then Work.start;`, runs the state's entry behavior, then the
junction's own transition and the target's entries in the same step, and a transition out,
`first Work.leave then Idle;`, runs the inner transition's exits and effect, the state's exit
behavior, then the outgoing effect and the target's entry — the order UML 2.5.1 §14.2.3.4.5 and
PSSM give connection points. An entry point whose transitions each start a region of an
orthogonal state is a `fork`, an exit point its regions reach from each side a `join`; an entry
point no transition leaves is the state's default entry, and the transition is written to the
state. An entry point that leads straight to an exit point of the same state, so the state is
crossed without settling in it, is refused: the runtime would run neither its entry nor its exit
behavior; so is an entry point whose transition leads back to the state itself (v1 enters it by
its default entry where the runtime would leave and re-enter it), out of the state, on into a
history pseudostate or to no target, one whose transition has a trigger (a junction's transition
is followed at once, not on an event), and any point whose transitions do not form one of the
shapes above. An exit point's outgoing transition is held to the same: one with a trigger, to
no target, into a history, back to the state or to a vertex within it refuses the point, as does
an exit point no transition leaves, since the runtime would halt at the junction. A guard on that transition is kept: UML evaluates a junction's guards with the
rest of the compound transition's before it fires, not after entering the state, and the
runtime evaluates the junction's guard when it selects the transition; where UML leaves the
compound transition disabled by a false guard, the runtime reports it, as at any junction.
A connection point a tool lists among a region's vertices rather than as the state's
`connectionPoint` is still the state's, and is named through the state, not the region. An
internal transition is a self transition, faithful when re-entering the state is not observable (no entry, exit, do or
substates) and reported otherwise; one written with no target stays in its source, one that
targets another vertex or leaves a pseudostate is refused, and one without a trigger is a
comment, as a self transition would fire again on every re-entry. A transition into an exit point of a
region, or a terminate pseudostate, is written to `done`.

**Interactions.** An interaction owned by a block is written as a SysML v2 sequence, the
form the OMG v1→v2 mapping names: an `occurrence def` nested in the block whose members are
one usage per lifeline and one `message` per v1 message. A lifeline standing for a feature
of the block is resolved to the feature path through its parts, ports and references and
their types — `drive.motor` — and declared as a usage typed by the feature's type, `ref part m
: Motor { … }`, which the block's occurrence usage of the def binds to the feature,
`occurrence spinup : Spinup { ref part :>> c = ctrl; ref part :>> m = drive.motor; }` (two
parts of one type are two paths, `left.motor` and `right.motor`, so a lifeline standing for
their shared `motor` is ambiguous and refuses the interaction); a lifeline standing for a
property the interaction itself owns — the usual shape of a use case's black-box scenario — is
that property's usage, typed as the property is. Each lifeline usage holds an `event
occurrence` per message occurrence on it, ordered by `then`, and each message runs between
the events it leaves and reaches in the order the occurrences take on the lifelines: a signal
message carries the signal as its payload with the arguments bound, `message go of goPayload
: Go = new Go(n = 3) from c.goSent to m.goReceived;`; a call message's receiving event
performs the operation's usage with the arguments bound to its `in` and `inout` parameters
by name or by position, `event occurrence spinReceived { perform action spinCall ::>
Motor::spin { in rpm[1] = 30.0; } }`; a reply answers the latest call of its operation
between its lifelines that no earlier reply has answered, so nested calls pair with their
replies stack-like, and carries that call's result as its payload, `message spun of result :
Real = m.spinReceived.spinCall.result from m.spunSent to c.spunReceived;` — a sequence states
transfers, not assignments, so the attribute of the caller the reply's argument names is not
assigned, which the report says. The nested def has no access to the block's features, so an
argument, guard or invariant reading them is kept unbound or as text and reported. The
interaction's `in` parameters are attributes of the def, which its occurrence usages bind.
Combined fragments have no form in v2 sequence notation the renderer draws: their operands'
messages are written in occurrence order between comments naming the operator and each
operand's guard, `/* alt [mode == 1] */ … /* else */ … /* end alt */`, and the fragment is
reported as approximated. Duration and time constraints time nothing in a sequence and are
reported; the events they span stay ordered. Create and delete messages are ordinary messages
to the object's event, as v2 sequence notation has no creation or destruction message, and a
message through a gate states no ends, since the grammar states a source and target together.
An interaction use is an occurrence usage of the referenced interaction's def where it
stands, `occurrence warm : 'Spin Up' { attribute :>> rpm = 30.0; }`, ordered by successions
from the covered lifelines' events before it and to their next ones; a state invariant is an
event occurrence of the covered lifeline asserting its condition, `event occurrence at30 {
assert constraint { speed == 30.0 } }`, its names read on the lifeline's object. An
interaction that is a `TestCase` is a `verification def` whose subject is the block, its
lifelines subsetting the subject's parts, `ref part m :> context.drive.motor { … }`. A SysML
Sequence Diagram of the interaction is a `view : StandardViewDefinitions::SequenceView`
exposing the def, carrying a `DiagramLayout::Layout` per lifeline head and a
`DiagramLayout::Route` per message line from the tool's symbol stream, which the sequence
renderer draws. The runtime does not execute `message`s between event occurrences: a migrated
sequence is rendered and analysed, not run.

**Receptions.** A block's reception is an `action def` of the block that accepts its signal,
`action receive accept setLevel : Signals::SetLevel;`, and runs the method as a nested typed
action whose `in` parameters read the accepted signal's attributes of the same name through the
accept that holds the payload, `action run : 'Apply Level' { in value = receive.setLevel.value; }`
(a feature of a sibling action is reachable only by dot notation), then returns to the accept,
`first run then receive;`; a method that is also the method of an operation of the block is
written once, as that operation's body, so the reception runs the operation's `action` usage,
binding the parameters it declares. The block performs it, `perform action setLevel : SetLevel;`, so
every object of the block listens from the moment it is created — nothing starts the reception —
and a signal sent to the object at any time is accepted and its method runs against the object,
not the signal, as many times as the signal arrives. The runtime keeps a message delivered to a
port apart from one addressed to the object, so where the document's connectors or port
declarations bring the signal to ports of the block, the accept is forked: after `start` a
`fork spread;` leads to the accept from the object and to one accept per port,
`action 'receive via rx' accept 'setLevel via rx' : Signals::SetLevel via rx;`, each running the
method and returning to its own accept, so a signal sent to the object or through any of those
ports runs the method; a port nothing declares or sends the signal to is named in the report as
not accepting it, as for a trigger. A reception without a method, or with one
that is not an Activity, accepts the signal and listens again, and the report names the method
it does not run; so does one whose method has an `in` parameter with no default and a lower bound
above zero that no attribute of the signal supplies, since v2 does not run an action holding no
value for it, and one whose same-named attribute is typed by a type that does not conform to the
parameter's (a `String` attribute for an `Integer` parameter) or whose multiplicity does not lie
within the parameter's (`[0..*]` for `[1]`), since binding it would violate the parameter.

**Operation calls over ports.** A `CallOperationAction` with `onPort` is resolved the way the
connector paths are: a connector of the caller's block from that port to a port of a part
whose type owns the operation makes the call a perform of the part's usage,
`perform action 'spin over p' ::> motor.spin;`; a port of the target itself names the target;
a port no connector joins, or one whose connectors reach several parts that own the operation
(the call names no one of them), leaves a block's operation an empty step declaring the call's
pins, and an operation kept as an `action def` an action typed by it, running in the caller's
context; the report says which and why.

**Running a migrated behavior.** Instantiate the block whose classifier behavior the activity
or state machine is, then step it or run it many times with the model seed:

```text
%runs 100 1 Model::'Mission'::'Acquire Target'::'Acquire Target - Logical'
%instantiate Model::APS::'Acquisition Pointing and Tracking Assembly'
%state Model::APS::'Acquisition Pointing and Tracking Assembly'::CC_APT
%send Model::APS::Signals::'Select APT Filter_Cmd'
%step
```

`%runs` reports the clock at the end of each run — the workflow's total duration — as min,
mean, max, p50 and p90 with a histogram, and `sysml model.sysml -action <name> -runs 100 -seed 1`
does the same from the command line. An attribute the migrated body assigns from the clock is
observed beside it with `-observe this.Time_Acq_Total`; an action that reads its performer's
features (the `context.tcs.i` of a swimlane) is run through the performer, `-action "'Block' 'Action'"`.

### Calls to the fUML and Alf libraries

A `CallBehaviorAction` whose behavior is an element of the
fUML library document (`http://www.omg.org/spec/FUML/<date>/fUML_Library.xmi`) or the Alf
library document (`http://www.omg.org/spec/ALF/<date>/Alf-Library.xmi`) calls a primitive the
tool computes, not an activity the model holds. The migrator knows the behavior by the document
the href names and the fragment within it — whatever date the URI carries, and whether or not
the model bundles a copy of the library, whose copy is then read for the pins' types but never
for the mapping — never by the behavior's bare name, so a model's own `Concat` is an ordinary
call. A tool that ships the library as a module of its own rather than pointing at the OMG
document — MagicDraw and Cameo reference the used project `fUML-Library.mdzip`, by an href such
as `fUML-Library.mdzip#_jJIy63OeEd2TgN94jve35g` with the element's qualified name recorded
beside it as a `referentPath` — is known the same way, by the library's identity: the href must
name the library's own document (`fUML-Library` or `fUML_Library`, `Alf-Library`, whatever its
model extension or the path to it), and the behavior it resolves to — the bundled copy when the
module's contents are in the archive, else the `referentPath` — must sit under the library's
own root package (`fUML_Library` or `FoundationalModelLibrary`; `Alf::Library`), family and
name: `fUML_Library::PrimitiveBehaviors::ListFunctions::ListSize`. Both are required, so a
package of the model's own that happens to be named `fUML_Library`, referenced within the
document or by an href into another module, is the model's, and its `ListSize` an ordinary
call. The report says which provenance identified each call: the OMG href, the bundled copy the
href resolves to, or the `referentPath` recorded beside the href into the library module. The
boundary is the module's name: a module file literally named `fUML-Library` or `Alf-Library`
is trusted as the library, whatever project it came from, since the migrator reads neither the
used-project URI nor the module's read-only marker.
The call is written with its pins, and each result pin takes the v2 library expression
over the argument pins, so the flows out of it carry the computed value:
`out result : ScalarValues::String = StringFunctions::'+'(x, y);`. The pins bind to the
primitive's parameters by position, as v1 orders them, and their types and multiplicities are
not checked against the primitive's signature — v1 requires a pin to conform to its parameter,
so a call whose pins do not is ill-formed, and is written as it stands. A sequence parameter may be
passed nothing — the empty sequence — but a scalar parameter must hold a value: a call that
passes no argument for one, or whose pin only flows from something that produces none, never
fires in v1, and is written as an empty action carrying the token, as any starved call is.
So is a call whose value pin holds a value v2 cannot spell — an unlimited natural `*`, a real
that is not a finite number — since v1 computes on a value the written call would lack; the note
says which value and why.
Where the v2 function differs from the v1 behavior — an index outside the sequence fails in v2
where v1 gives no result; `ToBoolean` reads `TRUE` in v1 and only `true` in v2 — the call is
approximated and the note says how; where the v2 library has no equivalent, the call is
refused with the reason, and its result flows are comments. The table holds every behavior of
both library documents, and `ListConcat`, which fUML 1.5 Table 9.7 lists but the 2018
`fUML_Library.xmi` omits. The mapping, as the tests pin it:

| v1 behavior (arguments in v1 order) | v2 expression per result, in v1 order | Verdict |
|---|---|---|
| `fUML IntegerFunctions::Neg(x)` | `IntegerFunctions::'-'(x)` | mapped |
| `fUML IntegerFunctions::Abs(x)` | `IntegerFunctions::abs(x)` | mapped |
| `fUML IntegerFunctions::plus(x, y)` | `IntegerFunctions::'+'(x, y)` | mapped |
| `fUML IntegerFunctions::minus(x, y)` | `IntegerFunctions::'-'(x, y)` | mapped |
| `fUML IntegerFunctions::times(x, y)` | `IntegerFunctions::'*'(x, y)` | mapped |
| `fUML IntegerFunctions::divide(x, y)` | `RealFunctions::'/'(x, y)` | approximated: v2 fails on a divisor of 0 where v1 gives no result |
| `fUML IntegerFunctions::Div(x, y)` | `RealFunctions::ToInteger(IntegerFunctions::'/'(x, y))` | approximated: the quotient is truncated toward zero, as in v1; v2 fails on a divisor of 0 where v1 gives no result |
| `fUML IntegerFunctions::Mod(x, y)` | `IntegerFunctions::'%'(x, y)` | approximated: v2 fails on a divisor of 0, which v1 leaves undefined |
| `fUML IntegerFunctions::Max(x, y)` | `IntegerFunctions::max(x, y)` | mapped |
| `fUML IntegerFunctions::Min(x, y)` | `IntegerFunctions::min(x, y)` | mapped |
| `fUML IntegerFunctions::lt(x, y)` | `IntegerFunctions::'<'(x, y)` | mapped |
| `fUML IntegerFunctions::gt(x, y)` | `IntegerFunctions::'>'(x, y)` | mapped |
| `fUML IntegerFunctions::le(x, y)` | `IntegerFunctions::'<='(x, y)` | mapped |
| `fUML IntegerFunctions::ge(x, y)` | `IntegerFunctions::'>='(x, y)` | mapped |
| `fUML IntegerFunctions::ToString(x)` | `IntegerFunctions::ToString(x)` | mapped |
| `fUML IntegerFunctions::ToUnlimitedNatural(x)` | `IntegerFunctions::ToNatural(x)` | approximated: v2 fails on a negative argument where v1 gives no result |
| `fUML IntegerFunctions::ToInteger(x)` | `IntegerFunctions::ToInteger(x)` | approximated: v2 fails on text that is no decimal integer where v1 gives no result |
| `fUML RealFunctions::Neg(x)` | `RealFunctions::'-'(x)` | mapped |
| `fUML RealFunctions::Abs(x)` | `RealFunctions::abs(x)` | mapped |
| `fUML RealFunctions::Inv(x)` | `RealFunctions::'/'(1.0, x)` | approximated: v2 fails on an argument of 0.0 where v1 gives no result |
| `fUML RealFunctions::Floor(x)` | `RealFunctions::floor(x)` | mapped |
| `fUML RealFunctions::Round(x)` | `RealFunctions::floor(RealFunctions::'+'(x, 0.5))` | mapped: a half rounds to the larger integer, as in v1 (-2.5 to -2); the v2 round would round it away from zero |
| `fUML RealFunctions::plus(x, y)` | `RealFunctions::'+'(x, y)` | mapped |
| `fUML RealFunctions::minus(x, y)` | `RealFunctions::'-'(x, y)` | mapped |
| `fUML RealFunctions::times(x, y)` | `RealFunctions::'*'(x, y)` | mapped |
| `fUML RealFunctions::divide(x, y)` | `RealFunctions::'/'(x, y)` | approximated: v2 fails on a divisor of 0.0 where v1 gives no result |
| `fUML RealFunctions::Max(x, y)` | `RealFunctions::max(x, y)` | mapped |
| `fUML RealFunctions::Min(x, y)` | `RealFunctions::min(x, y)` | mapped |
| `fUML RealFunctions::lt(x, y)` | `RealFunctions::'<'(x, y)` | mapped |
| `fUML RealFunctions::gt(x, y)` | `RealFunctions::'>'(x, y)` | mapped |
| `fUML RealFunctions::le(x, y)` | `RealFunctions::'<='(x, y)` | mapped |
| `fUML RealFunctions::ge(x, y)` | `RealFunctions::'>='(x, y)` | mapped |
| `fUML RealFunctions::ToString(x)` | `RealFunctions::ToString(x)` | approximated: v1 leaves the text of a real unspecified beyond reading back as the same value; v2 writes the shortest such text, with an exponent for large or small magnitudes (1e+21) |
| `fUML RealFunctions::ToInteger(x)` | `RealFunctions::ToInteger(x)` | mapped |
| `fUML RealFunctions::ToReal(x)` | `RealFunctions::ToReal(x)` | approximated: v2 fails on text that is no real number where v1 gives no result |
| `fUML UnlimitedNaturalFunctions::Max(x, y)` | `NaturalFunctions::max(x, y)` | approximated: v2 Natural has no unbounded value, so an argument of * has no v2 rendering; bounded values compare as in v1 |
| `fUML UnlimitedNaturalFunctions::Min(x, y)` | `NaturalFunctions::min(x, y)` | approximated: v2 Natural has no unbounded value, so an argument of * has no v2 rendering; bounded values compare as in v1 |
| `fUML UnlimitedNaturalFunctions::lt(x, y)` | `NaturalFunctions::'<'(x, y)` | approximated: v2 Natural has no unbounded value, so an argument of * has no v2 rendering; bounded values compare as in v1 |
| `fUML UnlimitedNaturalFunctions::gt(x, y)` | `NaturalFunctions::'>'(x, y)` | approximated: v2 Natural has no unbounded value, so an argument of * has no v2 rendering; bounded values compare as in v1 |
| `fUML UnlimitedNaturalFunctions::le(x, y)` | `NaturalFunctions::'<='(x, y)` | approximated: v2 Natural has no unbounded value, so an argument of * has no v2 rendering; bounded values compare as in v1 |
| `fUML UnlimitedNaturalFunctions::ge(x, y)` | `NaturalFunctions::'>='(x, y)` | approximated: v2 Natural has no unbounded value, so an argument of * has no v2 rendering; bounded values compare as in v1 |
| `fUML UnlimitedNaturalFunctions::ToString(x)` | `NaturalFunctions::ToString(x)` | approximated: v2 Natural has no unbounded value, so an argument of * has no v2 rendering, where v1 writes "*" |
| `fUML UnlimitedNaturalFunctions::ToInteger(x)` | `x` | approximated: a v2 Natural is an Integer and passes through unchanged; v2 has no unbounded value, for which v1 gives no result |
| `fUML UnlimitedNaturalFunctions::ToUnlimitedNatural(x)` | `NaturalFunctions::ToNatural(x)` | approximated: v2 fails on text that is no decimal natural, "*" included, where v1 gives no result |
| `fUML BooleanFunctions::Or(x, y)` | `BooleanFunctions::'|'(x, y)` | mapped |
| `fUML BooleanFunctions::Xor(x, y)` | `BooleanFunctions::xor(x, y)` | mapped |
| `fUML BooleanFunctions::And(x, y)` | `BooleanFunctions::'&'(x, y)` | mapped |
| `fUML BooleanFunctions::Implies(x, y)` | `ControlFunctions::implies(x, y)` | mapped |
| `fUML BooleanFunctions::Not(x)` | `BooleanFunctions::not(x)` | mapped |
| `fUML BooleanFunctions::ToString(x)` | `BooleanFunctions::ToString(x)` | mapped |
| `fUML BooleanFunctions::ToBoolean(x)` | `BooleanFunctions::ToBoolean(x)` | approximated: v2 reads "true" and "false" only, where v1 reads them in any letter case, and fails on other text where v1 gives no result |
| `fUML StringFunctions::Concat(x, y)` | `StringFunctions::'+'(x, y)` | mapped |
| `fUML StringFunctions::Size(x)` | `StringFunctions::Length(x)` | mapped |
| `fUML StringFunctions::Substring(x, lower, upper)` | `StringFunctions::Substring(x, lower, upper)` | approximated: v2 fails on bounds outside 1..Size(x) or a lower bound above the upper where v1 gives no result |
| `fUML ListFunctions::ListSize(list)` | `SequenceFunctions::size(list)` | mapped |
| `fUML ListFunctions::ListGet(list, index)` | `SequenceFunctions::'#'(list, index)` | approximated: v2 fails on an index outside 1..ListSize(list) where v1 gives no result |
| `fUML ListFunctions::ListConcat(list1, list2)` | `SequenceFunctions::union(list1, list2)` | mapped |
| `fUML BasicInputOutput::WriteLine(value)` | — | unmapped: writes a line to the standard output channel, which the v2 library has no function for |
| `fUML BasicInputOutput::ReadLine()` | — | unmapped: reads a line from the standard input channel, which the v2 library has no function for |
| `Alf IntegerFunctions::ToNatural(x)` | `NaturalFunctions::ToNatural(x)` | approximated: v2 reads decimal text only, where v1 also reads the 0b, 0o and 0x forms of a natural literal, and fails on other text where v1 gives no result |
| `Alf BitStringFunctions::IsSet(b, n)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::BitLength()` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::ToBitString(n)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::ToInteger(b)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::ToHexString(b)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::ToOctalString(b)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::~(b)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::&(b1, b2)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::^(b1, b2)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::|(b1, b2)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::<<(b, n)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::>>(b, n)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf BitStringFunctions::>>>(b, n)` | — | unmapped: v2 has no BitString type: no library function performs bitwise operations |
| `Alf SequenceFunctions::Size(seq)` | `SequenceFunctions::size(seq)` | mapped |
| `Alf SequenceFunctions::Includes(seq, element)` | `SequenceFunctions::includes(seq, element)` | mapped |
| `Alf SequenceFunctions::Excludes(seq, element)` | `SequenceFunctions::excludes(seq, element)` | mapped |
| `Alf SequenceFunctions::Count(seq, element)` | `IntegerFunctions::'-'(SequenceFunctions::size(seq), SequenceFunctions::size(SequenceFunctions::excluding(seq, element)))` | mapped |
| `Alf SequenceFunctions::IsEmpty(seq)` | `SequenceFunctions::isEmpty(seq)` | mapped |
| `Alf SequenceFunctions::NotEmpty(seq)` | `SequenceFunctions::notEmpty(seq)` | mapped |
| `Alf SequenceFunctions::IncludesAll(seq1, seq2)` | `SequenceFunctions::includes(seq1, seq2)` | mapped |
| `Alf SequenceFunctions::ExcludesAll(seq1, seq2)` | `SequenceFunctions::excludes(seq1, seq2)` | mapped |
| `Alf SequenceFunctions::Equals(seq1, seq2)` | `SequenceFunctions::equals(seq1, seq2)` | mapped |
| `Alf SequenceFunctions::At(seq, index)` | `SequenceFunctions::'#'(seq, index)` | approximated: v2 fails on an index outside 1..Size(seq) where v1 gives no result |
| `Alf SequenceFunctions::IndexOf(seq, element)` | — | unmapped: the v2 library has no function giving the position of an element in a sequence |
| `Alf SequenceFunctions::First(seq)` | `SequenceFunctions::head(seq)` | mapped |
| `Alf SequenceFunctions::Last(seq)` | `SequenceFunctions::last(seq)` | mapped |
| `Alf SequenceFunctions::Union(seq1, seq2)` | `SequenceFunctions::union(seq1, seq2)` | mapped |
| `Alf SequenceFunctions::Intersection(seq1, seq2)` | `SequenceFunctions::intersection(seq1, seq2)` | mapped |
| `Alf SequenceFunctions::Difference(seq1, seq2)` | `SequenceFunctions::excluding(seq1, seq2)` | mapped |
| `Alf SequenceFunctions::Including(seq, element)` | `SequenceFunctions::including(seq, element)` | mapped |
| `Alf SequenceFunctions::IncludeAt(seq, element, index)` | `SequenceFunctions::includingAt(seq, element, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged |
| `Alf SequenceFunctions::InsertAt(seq, element, index)` | `SequenceFunctions::includingAt(seq, element, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged |
| `Alf SequenceFunctions::IncludeAllAt(seq1, seq2, index)` | `SequenceFunctions::includingAt(seq1, seq2, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged |
| `Alf SequenceFunctions::Excluding(seq, element)` | `SequenceFunctions::excluding(seq, element)` | mapped |
| `Alf SequenceFunctions::ExcludingOne(seq, element)` | — | unmapped: the v2 library removes every occurrence of an element from a sequence (excluding); none removes the first alone |
| `Alf SequenceFunctions::ExcludeAt(seq, index)` | `SequenceFunctions::excludingAt(seq, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged (one past the end is seq unchanged in both) |
| `Alf SequenceFunctions::Replacing(seq, element, newElement)` | — | unmapped: the v2 library has no function replacing the occurrences of an element in a sequence |
| `Alf SequenceFunctions::ReplacingAt(seq, index, element)` | `SequenceFunctions::includingAt(SequenceFunctions::excludingAt(seq, index), element, index)` | approximated: v2 appends at Size(seq)+1 and fails on an index outside 1..Size(seq)+1, where v1 requires one within 1..Size(seq) |
| `Alf SequenceFunctions::ReplacingOne(seq, element, newElement)` | — | unmapped: the v2 library has no function replacing the first occurrence of an element in a sequence |
| `Alf SequenceFunctions::Subsequence(seq, lower, upper)` | `SequenceFunctions::subsequence(seq, IntegerFunctions::max(lower, 1), IntegerFunctions::min(upper, SequenceFunctions::size(seq)))` | approximated: the bounds are clamped to 1..Size(seq) as in v1; v2 fails on a lower bound above Size(seq), which v1 leaves undefined |
| `Alf SequenceFunctions::ToOrderedSet(seq)` | — | unmapped: the v2 library has no function removing the repeated elements of a sequence |
| `Alf CollectionFunctions::size(seq)` | `SequenceFunctions::size(seq)` | mapped |
| `Alf CollectionFunctions::includes(seq, element)` | `SequenceFunctions::includes(seq, element)` | mapped |
| `Alf CollectionFunctions::excludes(seq, element)` | `SequenceFunctions::excludes(seq, element)` | mapped |
| `Alf CollectionFunctions::count(seq, element)` | `IntegerFunctions::'-'(SequenceFunctions::size(seq), SequenceFunctions::size(SequenceFunctions::excluding(seq, element)))` | mapped |
| `Alf CollectionFunctions::isEmpty(seq)` | `SequenceFunctions::isEmpty(seq)` | mapped |
| `Alf CollectionFunctions::notEmpty(seq)` | `SequenceFunctions::notEmpty(seq)` | mapped |
| `Alf CollectionFunctions::includesAll(seq1, seq2)` | `SequenceFunctions::includes(seq1, seq2)` | mapped |
| `Alf CollectionFunctions::excludesAll(seq1, seq2)` | `SequenceFunctions::excludes(seq1, seq2)` | mapped |
| `Alf CollectionFunctions::equals(seq1, seq2)` | `SequenceFunctions::equals(seq1, seq2)` | mapped |
| `Alf CollectionFunctions::at(seq, index)` | `SequenceFunctions::'#'(seq, index)` | approximated: v2 fails on an index outside 1..Size(seq) where v1 gives no result |
| `Alf CollectionFunctions::indexOf(seq, element)` | — | unmapped: the v2 library has no function giving the position of an element in a sequence |
| `Alf CollectionFunctions::first(seq)` | `SequenceFunctions::head(seq)` | mapped |
| `Alf CollectionFunctions::last(seq)` | `SequenceFunctions::last(seq)` | mapped |
| `Alf CollectionFunctions::union(seq1, seq2)` | `SequenceFunctions::union(seq1, seq2)` | mapped |
| `Alf CollectionFunctions::intersection(seq1, seq2)` | `SequenceFunctions::intersection(seq1, seq2)` | mapped |
| `Alf CollectionFunctions::difference(seq1, seq2)` | `SequenceFunctions::excluding(seq1, seq2)` | mapped |
| `Alf CollectionFunctions::including(seq, element)` | `SequenceFunctions::including(seq, element)` | mapped |
| `Alf CollectionFunctions::includeAt(seq, element, index)` | `SequenceFunctions::includingAt(seq, element, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged |
| `Alf CollectionFunctions::insertAt(seq, element, index)` | `SequenceFunctions::includingAt(seq, element, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged |
| `Alf CollectionFunctions::includeAllAt(seq1, seq2, index)` | `SequenceFunctions::includingAt(seq1, seq2, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged |
| `Alf CollectionFunctions::excluding(seq, element)` | `SequenceFunctions::excluding(seq, element)` | mapped |
| `Alf CollectionFunctions::excludingOne(seq, element)` | — | unmapped: the v2 library removes every occurrence of an element from a sequence (excluding); none removes the first alone |
| `Alf CollectionFunctions::excludeAt(seq, index)` | `SequenceFunctions::excludingAt(seq, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged (one past the end is seq unchanged in both) |
| `Alf CollectionFunctions::replacing(seq, element, newElement)` | — | unmapped: the v2 library has no function replacing the occurrences of an element in a sequence |
| `Alf CollectionFunctions::replacingAt(seq, index, element)` | `SequenceFunctions::includingAt(SequenceFunctions::excludingAt(seq, index), element, index)` | approximated: v2 appends at Size(seq)+1 and fails on an index outside 1..Size(seq)+1, where v1 requires one within 1..Size(seq) |
| `Alf CollectionFunctions::replacingOne(seq, element, newElement)` | — | unmapped: the v2 library has no function replacing the first occurrence of an element in a sequence |
| `Alf CollectionFunctions::subsequence(seq, lower, upper)` | `SequenceFunctions::subsequence(seq, IntegerFunctions::max(lower, 1), IntegerFunctions::min(upper, SequenceFunctions::size(seq)))` | approximated: the bounds are clamped to 1..Size(seq) as in v1; v2 fails on a lower bound above Size(seq), which v1 leaves undefined |
| `Alf CollectionFunctions::toOrderedSet(seq)` | — | unmapped: the v2 library has no function removing the repeated elements of a sequence |
| `Alf CollectionFunctions::add(seq, element)` | `SequenceFunctions::including(seq, element)`; `SequenceFunctions::including(seq, element)` | approximated: the sequence the inout parameter hands back and the result are one value in v2, as the in-place function assigns them in v1 |
| `Alf CollectionFunctions::addAll(seq1, seq2, index)` | `SequenceFunctions::union(seq1, seq2)` | approximated: the library document declares addAll with the in parameters seq1, seq2 and an unused index, and one result: seq1 with seq2 appended |
| `Alf CollectionFunctions::addAt(seq, element, index)` | `SequenceFunctions::includingAt(seq, element, index)`; `SequenceFunctions::includingAt(seq, element, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged; the sequence the inout parameter hands back and the result are one value in v2, as the in-place function assigns them in v1 |
| `Alf CollectionFunctions::addAllAt(seq1, seq2, index)` | `SequenceFunctions::includingAt(seq1, seq2, index)`; `SequenceFunctions::includingAt(seq1, seq2, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged; the sequence the inout parameter hands back and the result are one value in v2, as the in-place function assigns them in v1 |
| `Alf CollectionFunctions::remove(seq, element)` | `SequenceFunctions::excluding(seq, element)`; `SequenceFunctions::excluding(seq, element)` | approximated: the sequence the inout parameter hands back and the result are one value in v2, as the in-place function assigns them in v1 |
| `Alf CollectionFunctions::removeAll(seq1, seq2)` | `SequenceFunctions::excluding(seq1, seq2)`; `SequenceFunctions::excluding(seq1, seq2)` | approximated: the sequence the inout parameter hands back and the result are one value in v2, as the in-place function assigns them in v1 |
| `Alf CollectionFunctions::removeOne(seq, element)` | — | unmapped: the v2 library removes every occurrence of an element from a sequence (excluding); none removes the first alone |
| `Alf CollectionFunctions::removeAt(seq, index)` | `SequenceFunctions::excludingAt(seq, index)`; `SequenceFunctions::excludingAt(seq, index)` | approximated: v2 fails on an index outside 1..Size(seq)+1, where v1 gives seq unchanged (one past the end is seq unchanged in both); the sequence the inout parameter hands back and the result are one value in v2, as the in-place function assigns them in v1 |
| `Alf CollectionFunctions::replace(seq, element, newElement)` | — | unmapped: the v2 library has no function replacing the occurrences of an element in a sequence |
| `Alf CollectionFunctions::replaceOne(seq, element, newElement)` | — | unmapped: the v2 library has no function replacing the first occurrence of an element in a sequence |
| `Alf CollectionFunctions::replaceAt(seq, index, element)` | `SequenceFunctions::includingAt(SequenceFunctions::excludingAt(seq, index), element, index)`; `SequenceFunctions::includingAt(SequenceFunctions::excludingAt(seq, index), element, index)` | approximated: v2 appends at Size(seq)+1 and fails on an index outside 1..Size(seq)+1, where v1 requires one within 1..Size(seq); the sequence the inout parameter hands back and the result are one value in v2, as the in-place function assigns them in v1 |
| `Alf CollectionFunctions::clear(seq)` | `()` | mapped: the inout parameter hands back the empty sequence, as v1 assigns null to it |

## The opaque-language subset

A v1 body carries a `language` and a text the tool executed — JavaScript, in Cameo's case, or
"English" for guards written as prose. The migrator translates a bounded subset of each into
v2 expressions and statements, and refuses the rest with a typed reason naming the token, so a
translation is always complete or absent — never partial.

**Scripts** (`language` JavaScript, ECMAScript, Java, or none) are read as statements. A
JavaScript label is `JavaScript`, `ECMAScript` or `JS`, or its engine (`Rhino`, `Nashorn`), in
any combination with at most one version (`Javascript Rhino`, `JavaScript (Nashorn)`,
`ECMAScript 2015`, `JavaScript 1.8 Rhino`); a Java label is `Java` alone or followed by one
version (`Java 8`, `Java 1.8.0_202`, `Java 17.0.2+8`). Any other word makes the label a
language the translator does not read: `JavaCC`, `Java Expression Language`, `JavaScript
Expression Language`, `ECMAScript for XML`, `JSON`:

| Script | v2 |
|---|---|
| `x = e;` `x += e;` `-=` `*=` `/=` `x++` `x--` | `assign x := e;` `assign x := x + e;` … |
| `x = e;` in a JavaScript body, `x` a name nothing declares — no pin, parameter, property, local or member of any scope the body sees | `attribute x : ScalarValues::T;` `assign x := e;` with `T` the type of `e`, as the tool's script engine creates a variable on assignment to an undeclared name; reported as an approximation naming `x`. A name some scope does declare but the body may not read — a private property, a feature reached through a swimlane whose object is plural — stays refused, as does a name read before its assignment, and every such name in a Java body, which declares its variables |
| a read, in a script body, of a property declaring no default, before the body assigns it | the read as written; reported as an approximation naming the property: in v2 the property holds no value until assigned, so a run reaching the read first stops, where the tool's script engine reads null and its arithmetic takes 0. A body that assigns the property first, a property declaring a default, and one declared admitting no value (read under a guard, see above) are not reported |
| a read, in a script body, of a property declaring no default, after the body assigns it only under guards — from names admitting no value, so each assignment is made only when the name it reads holds one | the read as written; reported as an approximation naming the property and every guard made before the read: a run in which none of those names holds one reaches the read unset and stops, where the tool's script engine reads null. An unguarded assignment before the read settles the property on every path, and the read is not reported | approximated |
| `var x = e;` `let x = e;` `const x = e;` (one name, initialized) | `attribute x : ScalarValues::T;` `assign x := e;` with `T` the type of `e`; a later assignment to a `const` is refused, as is a declaration of a name already declared, of a pin, parameter or property visible where the body lands, or of a member every action has (`start`, `done`, `self`) |
| several statements, on `;` or newlines | a sequence of the above |
| integer, real, Boolean and string literals | the same literal; a whole number is refused beyond what an `Integer` holds (2⁶³ − 1), and in a JavaScript body beyond 2⁵³ − 1, since the script would round it to a `Number` (a Java body's `long` is exact); a string's `\n` `\t` `\r` `\b` `\f` `\\` `\'` `\"` `\xHH` `\uHHHH` `\u{H…}` escapes and line continuations are decoded, a high and low surrogate escape pair as the one character they spell, while a legacy octal escape or a character the notation cannot spell (`\0`, `\v`, other control characters, a lone surrogate) is refused |
| `a`, `a.b.c` naming features that resolve | `context.a`, `context.a.b.c` inside a definition, `a`, `a.b.c` inside a usage (through the swimlane's object when it has one) |
| `+ - * / %`, comparisons, `&& \|\| !`, parentheses | `+ - * / %`, comparisons, `and or not`, parentheses; a Java body's `/` of two whole numbers drops the remainder, so it is `OpenSysMLMathFunctions::quotient(x, y)` (the exact Integer quotient truncated toward zero, refused at run time only for the least Integer by `-1`, whose quotient no Integer holds), and is refused when the operands' types cannot tell whether both are whole. Whole-number arithmetic is the exact arithmetic of a v2 `Integer`: a script that rounds a result beyond 2⁵³ to a `Number`, or a Java `int`/`long` that wraps past its range, computes something else there, which the translation does not reproduce — the translated feature holds the modeler's `Integer`, not a floating-point or fixed-width number |
| Java's `a.equals(b)` / `"x".equals(b)` on strings | `a == b`, the comparison of their content; a Java body's `==` or `!=` with an operand known to be a string is refused, since Java compares strings there by identity, which no comparison of their values reproduces, and `equals` is translated only on a receiver known to be a string — a string literal, or a feature or local declared `String` — since any other type's `equals` is that type's own method, and is refused where the argument is known not to be a string (a script's `==` on strings compares their content and translates as it stands) |
| `c ? a : b` | `if c ? a else b` when `a` and `b` are of one scalar type |
| `Math.min` `Math.max` `Math.abs` `Math.floor` `Math.ceil` `Math.round` `Math.sqrt` `Math.pow`, `a ** b` | `RealFunctions::min` … `RealFunctions::sqrt`, `**`; `Math.min` and `Math.max` take any number of arguments in a script, folded pairwise (`max(max(a, b), c)`; one argument is that argument, none is refused as the infinity the script answers), and exactly two in a Java body, as Java's do; `Math.ceil(x)` is `OpenSysMLMathFunctions::ceiling(x)` (the extension library's `Integer` ceiling, so the least Integer is a value where `-floor(-x)` would overflow on its negation) and `Math.round(x)` is `RealFunctions::floor(x + 0.5)`, which rounds a half toward +∞ as JavaScript does. The three answer the library's `Integer` in a script, and in a Java body `Math.round` does where `Math.floor` and `Math.ceil` answer a `Real` as Java's answer a `double` (so a Java `/` after them is real division, not `quotient`); each result is exact up to the `Integer` range and a whole Real at or beyond 2⁶³ (or below −2⁶³), which the script would keep as a `Number` and Java's `Math.round` would clamp to a `long`, is a typed arithmetic-overflow error at run time, never a wrapped Integer; `-a ** b` is refused, as JavaScript rejects a unary operand of `**` without parentheses, and a Java body's `**` is refused, Java having no such operator. `Math.abs`, `Math.min` and `Math.max` are written through `IntegerFunctions` when every argument is an Integer, `RealFunctions` when every argument is a Real (or Rational), and `NumericalFunctions` otherwise (a `Number` or an argument of unknown type); `Math.abs` of a `Complex` is its modulus `ComplexFunctions::abs`, a Real; `Math.min` and `Math.max` of a `Complex`, which has no order, and `Math.sqrt`, `Math.floor`, `Math.ceil` and `Math.round` of one, their parameters being Reals, are refused as a type |
| `java.util.Collections.max(s)` / `.min(s)` | `RealFunctions::max(s)` / `RealFunctions::min(s)` over a collection |
| the tool's time variable (`simtime`) | `localClock.currentTime` |
| `print(…);` `println(…);` `System.out.print(…);` `System.out.println(…);` (also qualified `java.lang.System.out.…`) as a statement | nothing: the call writes to the tool's console and changes no value of the model, so it is left out of the translation, the other statements of the body stand, and the report notes each print left out as an approximation; a body of prints alone is an empty action. The arguments are read for what they could change: one that assigns (`print(i = 1)`), counts (`i++`), deletes (`delete x`), constructs (`new Date`) or calls anything but a function of this table computing a value (`Math.max`, `Collections.max`, a Java `equals` on a receiver known to be a string — one on any other receiver may be that type's own method) could change the model, so that print is refused rather than left out; a print used as a value (`i = print(x)`) is a call outside the table |

**English** (`language` English, natural language, text) is read as one Boolean expression:
`TRUE` / `FALSE` / `true` / `false`; a property name, spaces and all; `not X`; `X and Y`;
`X or Y`; comparisons written with `=` or `==`, `<`, `>`, `<=`, `>=`, `!=`; parentheses. A run
of words between operators is one name (`not Guide Star Lost and i < Retries` reads the
property `Guide Star Lost`), refused whole when nothing visible is called that. The one call
English reads is of a mathematical function by its bare name, in any case, followed by `(`:
`sin` `cos` `tan` `cot` `arcsin` `arccos` `arctan` (also spelled `asin` `acos` `atan`) are
`TrigFunctions::sin` … `TrigFunctions::arctan`; `sqrt` `abs` `min` `max` `floor` `ceil` (or
`ceiling`) `pow` are written as the script table's `Math.sqrt` … `Math.pow` above, `abs`, `min`
and `max` through the library of the arguments' scalar (`IntegerFunctions::abs(i)`), `min` and
`max` taking exactly two arguments as the library's do; `round` is `RealFunctions::round`;
`exp` `ln` `log` `atan2` are the extension library's `OpenSysMLMathFunctions::exp(x)`, `ln(x)`,
`log(x, base)` and `atan2(y, x)`, refused in a strict migration, which writes the standard
library alone. Each takes the number of arguments the library function takes, all of them
numbers, and answers the function's result type (`sine_wave = sin(t)` is
`sine_wave == TrigFunctions::sin(t)`, a `Real`); a `Complex` argument is refused where the
function's parameter is a `Real` and from `min` and `max`, a Complex having no order, while
`abs` of one is its modulus `ComplexFunctions::abs`. Any other call — a name outside the table
(`Ready(x)`), a dotted one (`Math.sqrt(t) > 3`, `name.equals(other)`), a run of several words
before the `(` (`Guide Star sin(t)`) — is refused as a construct outside the subset, the reason
listing the names the dialect does read, never run as the script functions of the same name; and
`sin t`, with no parenthesis, is the two-word name `sin t`, refused when nothing is called that.

**Refusals.** Anything else is refused, and the report line carries the reason with the token
that caused it: a language not in the table (`the language "Groovy" is not translated`), text
that is not expression syntax, a construct outside the subset (`for`, `while`, `if` statements,
`new`, `function`, a declaration of several names or of a name a feature already has, an
assignment to a `const`, to an `in` parameter or to an input pin, a string method, a regular expression, an expression that assigns nothing, text
after the one expression a guard or default is), a call not in the table (`the call "log" is not in the
translated function table`), a name that resolves to nothing readable (`context.` where the activity carries no such parameter
no object, a property of no v2 type, a name no scope defines and no JavaScript assignment creates), or types that disagree (an
`Integer` guard, a `Boolean` added to a `Real`, a plural where a scalar is wanted, a feature
typed by an enumeration or a block where a number or Boolean is wanted, assigned to a feature
of a type that neither is nor generalizes its own, or compared with or chosen beside one sharing
no type with it). A feature whose type the migrator does not know is trusted to fit. A body
whose language the translator reads but whose text it refuses — as not that language's syntax
any more than as a construct, call, name or type it rejects — is never re-read as v2 syntax:
the refusal is final, and the body is a comment. A body in a language the translator does not
read, or in none, is read as v2 syntax.

A translation is emitted only when every name resolves to a written feature visible where the
statement lands, the types agree wherever they can be told (a guard is `Boolean`, an
assignment fits its target, a property's or parameter's default, the value of a typed pin or result, or the result
expression of a `calc def` is of the feature's or the return parameter's type — its scalar, or a
block or enumeration it is or specializes — and one value unless the feature holds several, a
duration is `Real`), and the result parses with the v2 parser.

## Run configurations

A simulation tool's run configuration — MagicDraw's «SimulationConfig», recognised by the
provenance of its profile (`magicdraw.com` or `nomagic.com`, at `/schemas/SimulationProfile.xmi` and no
other path; a stereotype so named from any other profile is kept as an `AppliedStereotype` marker), not by its name — states which
object a behavior ran on, how many times, and how the tool resolved its random durations. Each
becomes an `action def` a user runs as any other:

```sysml
action def 'Group 0' {
    @Simulation::Configuration {
        runs = 1000;
        draws = Simulation::DrawPolicy::random;
        timeVariable = "simtime";
        startTime = 0.0;
        stepSize = 0.01;
        timeUnit = "second";
        parallelForks = true;
    }
    part target : Analysis::'Analysis Group 0';
    perform action run ::> target.'acquire Target - Logical';
    /* results of the simulation tool: 13 snapshot(s) in Analysis::Results::'Group 0' holding ProbabilityBTOOP, Time_Acq_Total, … */
    @MigrationMetadata::AppliedStereotype {
        stereotype = "SimulationConfig";
        tags = ("animationSpeed = 97", "silent = true", …);
    }
}
```

- The `executionTarget` is the `target` part, subsetting the usage the target instance
  became — so its slots, the configuration's property values, are the attributes the run reads,
  its «Probability» references included — and the classifier behavior of the target's
  classifier (the nearest written one, up the generalizations) is performed on it by `run`. A
  target that is absent, several, outside the document, not migrated, or written as a
  definition no part can be typed by (a port def, an attribute def), a classifier with no
  classifier behavior, and a classifier behavior that is a state machine each leave the
  configuration performing nothing, with the reason in the report and the `action def` still
  written, holding its metadata and whatever part it could.
- `numberOfRuns` and `durationSimulationMode` are the `runs` and `draws` of
  [`Simulation::Configuration`](../guide/06-behavior.md#draw-policies-min-max-average-and-random):
  the count to pass as `-runs` and the policy to pass as `-draws`, which OpenSysML's runs do not
  read from the model but the harness below applies. `timeVariableName`, `startTime`, `stepSize`,
  `timeUnit` and `runForksInParallel` are recorded as `timeVariable`, `startTime`, `stepSize`,
  `timeUnit` and `parallelForks`: they describe the clock the tool ran on, and OpenSysML's clock
  is the run's own, so a run reads none of them. One of them the harness does apply: a
  configuration stating `startTime` ran on the tool's internal clock, which ticks by `stepSize`
  (`(endTime − startTime) / numberOfSteps` when those two are stated instead, else `1.0`) in
  `timeUnit` and notices a wait's end at the tick after it, so the sidecar
  records that step in seconds as `clockStep` and `-compare-results` runs the configuration on a
  clock stepping by it (`-clock-step` overrides it). A `timeUnit` the migration cannot read as a
  fixed number of seconds, a `stepSize` of zero or less, or one that in its unit is more seconds
  than a number holds or fewer than it tells from none, leaves the step out with a note and
  the runs on a continuous clock; an unstated `timeUnit` is the tool's default, the millisecond,
  as a bare duration of the model is read, and the reading is noted. The tool's clock started at
  `startTime`; a run's starts at 0, so a `startTime` other than 0 is noted as an approximation —
  an instant read on the clock, by an `at` trigger or the clock variable, is offset by that start
  in a run — and the note reaches the sidecar and the comparison. A
  configuration without `startTime` ran on the tool's real-time clock and records no step. A mode
  that is none of the four policies,
  and a run count beyond what a Monte Carlo can make (a 64-bit count), are kept among the
  tool's other tags in an `AppliedStereotype` marker, as are `animationSpeed`,
  `silent` and every setting with no v2 meaning; `autostartActiveObjects` and
  `treatAllClassifiersAsActive` set to true state what every v2 object does anyway, so they are
  consumed, and set to false they are kept in the comment and reported as having no v2 form.
  `UI` names the tool's UI prototype frames (a «UI_Prototyping_Profile» `Frame`), through which
  a user of the tool's run posts signals and reads values: it is kept in the comment by its
  frames' titles and reported as an approximation, since a run here takes no input from it.
- The tool's own results — the snapshots it stored of the configuration's runs under its
  `resultLocation` packages, one instance per run whose slots hold the observed values, most
  naming no classifier — are migrated as part usages typed by the most special block their slots'
  features belong to, provided those blocks are one lineage ending in the configuration's target
  classifier or a general of it (a classifier-less instance anywhere else, or whose slots are of
  unrelated blocks, is unmapped with the reason), and indexed per configuration — a snapshot
  classified by the target's classifier, a general or a special of it, not one classified by a
  sibling special sharing only a general with it, which is of a run on another kind — in the JSON sidecar
  `-migrate sysml … -migration-results results.json` writes beside the notation:

  ```json
  {"source": "model.xmi", "configurations": [
    {"id": "_g0", "name": "Group 0", "runs": 1000, "draws": "random", "clockStep": 1.0,
     "target": "target", "behavior": "run", "resultLocation": "Analysis::Results::Group 0",
     "observables": ["Time_Acq_Total", "Time_Dither"],
     "snapshots": [{"id": "_s1", "name": "Acq 1", "values": {"Time_Acq_Total": 80.228, "Time_Dither": 0.0}}],
     "notes": ["the slot of Verdict holds a LiteralBoolean, which is no number in 13 snapshot(s), so it is not among the results"]}]}
  ```

  A JSON sidecar rather than a v2 result table, because the snapshots are the tool's
  measurements of the *tool's* run, not facts of the model: the notation carries them as
  usages a reader can inspect, and the sidecar carries them in the form the comparison
  reads without re-parsing the model. A snapshot records the state of the object the run was
  made on, its configured features included, so one whose slots record other values of the
  features the target's own slots set — several configurations often share one result
  package — is of another configuration and left out with a note counting it. A configured
  value tells snapshots apart whatever its kind — a number, a Boolean, a string or an
  enumeration literal — though only the numbers are results; a number is compared exactly,
  however its literal spells it (`1` is `1.0`); a literal left blank configures nothing.
  Locations that
  repeat or nest (a package and a sub-package of it) index each snapshot once. A
  `resultLocation` outside the document, a snapshot slot with no defining feature in the
  document or holding no one finite number, a number the sidecar's float64 cannot spell
  exactly (an integer beyond 2^53, a decimal of more digits than a float64 keeps; the
  statistics are float64s, so it is noted rather than rounded), a feature two slots of one
  snapshot hold numbers
  for (left out of that snapshot whether or not a float64 spells each: it has no one result
  there, so it also records no other value than the target configures and does not put the
  snapshot out), and a target with no
  classifier to match snapshots against are each noted in the configuration's `notes`.
- A target whose classifier specializes MagicDraw's `MonteCarloAnalysis` (the analysis pattern
  of the SysML customization module, recognised by the module's provenance) summarises its runs
  rather than recording
  each: a snapshot's `N`, `Mean`, `Deviation` and `OutOfSpec` slots are the count, mean,
  standard deviation and out-of-specification count of the observable the analysis binds its
  `Mean` to, so they are kept out of the observables and written as the snapshot's
  `"statistics"` (`runs`, `mean`, and `deviation` and `outOfSpec` only when the snapshot
  records them — a summary without a `Deviation` states none rather than a zero), standing for
  `N` runs, and the configuration's `"analysis"` names that observable, which the snapshot
  holds the same mean for; `"analysisCase"` names the `analysis def` written for the target
  (see [Monte Carlo analyses](#monte-carlo-analyses)) and `"statistics"` on the configuration
  lists the statistics it returns, in order, as the tool names them (`["Mean", "Deviation"]`). An analysis binding its `Mean` to no feature, or to several, a
  snapshot recording `N` without `Mean` or the reverse, an `N` that is no count, a negative
  `Deviation`, an `OutOfSpec` that is no count of the `N` runs, a statistic that is no one number
  (a string, `NaN`, two values in one slot, one statistic over two slots; a blank literal is the
  tool's zero), or a `Mean` no
  value of the observable holds is noted and the snapshot read as an ordinary run of the
  numbers it does hold; one whose `Mean` another feature holds instead summarises an analysis
  of another configuration and is set aside with a note.
- A target whose classifiers, and their generals, have no classifier behavior but hold
  constraint properties — the parametric configurations a tool solves for values — performs
  nothing, since a v2 run checks a constraint and does not solve it; the note lists each
  constraint property the target holds, through its parts, with its constraint block and whether
  the block's rule is migrated as a constraint or, for an opaque rule the translated function
  table lacks, which call stops it.

`sysml model.sysml -compare-results results.json` then runs every configuration the sidecar
indexes — with its `runs`, `draws` and `clockStep`, or the `-runs`, `-draws` and `-clock-step` given, seeded from `-seed` —
and prints, per observable, the tool's and OpenSysML's min, mean, p50, p90 and max with their
relative difference; see
[Comparing a migrated configuration with the tool's results](cli.md#comparing-a-migrated-configuration-with-the-tools-results).
A stored observable is read off the target by default (`Time_Acq_Total` beside
`target.Time_Acq_Total`), or off the feature `-observe Time_Acq_Total=clock` names, so a total
the tool read from its time variable is set beside the run's clock. The observable a Monte
Carlo analysis summarises is compared statistic by statistic, one row per `return` the
analysis def declares and one per output of `Simulation::MonteCarlo` the tool stored without
a return: the tool's `Mean` and `Deviation`, pooled over its summaries, against the
runs' by the same aggregation (the arithmetic mean and the sample standard deviation), `N`
side by side, and `OutOfSpec` shown but not compared, being the tool's own criterion. An observable the completed
runs produce in more than one unit (a quantity in some, a bare number or another unit in others)
has no one distribution to set beside the tool's and is noted, not pooled; so is one some completed
runs produce as no number, with the count of those runs. The numbers are printed
as they are: a difference is a fact about the migration's fidelity, to be read against the
report's approximations, not tuned away.

### Monte Carlo analyses

MagicDraw's SysML customization module ships an analysis pattern the Simulation Toolkit
fills: a user block generalizes its `MonteCarloAnalysis`, owns the value it analyses, and a
«BindingConnector» binds that value to the pattern's `Mean` (or `Deviation`, `N`,
`OutOfSpec`); after `N` runs the tool writes the four statistics into the result instance. The
pattern is recognised by the module's provenance alone — the generalization's `general` is the
module's `MonteCarloAnalysis` — so a user's own block named `MonteCarloAnalysis` is an ordinary
block, and so is everything generalizing or binding to it.

The block is written as its `part def` (the pattern's generalization left out, the report saying
so) and, beside it, an `analysis def` specializing `Simulation::MonteCarlo`, the OpenSysML
library's analysis of repeated runs, whose `subject` is the part def, whose one run performs the
block's classifier behavior, whose `observed` is the value bound to `Mean`, and whose returns
are the statistics the block's connectors bind:

```sysml
part def 'Timer Analysis' :> Timer { attribute t : Real; }
analysis def 'Timer Analysis Monte Carlo' :> Simulation::MonteCarlo {
    subject analysed : 'Timer Analysis';
    perform action run ::> analysed.tick;
    attribute :>> observed : Real = analysed.t;
    return Mean : Real = mean;
    out Deviation : Real[0..1] :>> deviation;
}
```

`Mean` and `Deviation` are returned as `Real`, `N` and `OutOfSpec` as the scalar of the value
bound to them, and a note says when that is not the value's own type (a value type over
`Integer`, say); a binding of a value of no numeric type, of a statistic the pattern
is not known to have, a second binding of one statistic, or a binding to a statistic other
than `Mean` with nothing bound to `Mean` (a statistic of nothing) is a comment naming the
reason. A block specializing such a block has an analysis def of its own when it binds a
statistic itself, returning what its own connectors bind and then what it inherits and does not
rebind (a general's `Deviation` beside its own `N`, say). A snapshot's four statistic slots
become a recorded `analysis` of that def in the snapshot's usage, with the snapshot as its
subject and the statistics as its outputs.

The block's parametric diagram shows the pattern as a symbol per statistic it binds (`Mean`,
`Deviation`, …), the value's symbol and the binding lines between them. Its view, hosted in
the part def and rendered `Views::asInterconnectionDiagram`, is written from the elements
above rather than from a constraint and binding the model does not have: it exposes the
analysis def in place of the `Mean` symbol, positioned by a `DiagramLayout::Layout` where that
symbol was, and the def's `return`/`out` statistic in place of a `Deviation`, `N` or `OutOfSpec`
symbol; the analysed value is exposed as the ordinary value property it is. The rendering draws
the analysis def as one box with its subject, statistics and `observed` as pins on its border
— the graphical notation's parameters of a case, not boxes inside it — so the def keeps the
symbol's size. The `Mean` binding is the def's `observed`, whose value `analysed.t` binds it to
the analysed value, so the rendering draws it as a binding edge from the `observed` pin to the
value's node, steered by a `DiagramLayout::Route` along the symbol's line; the report counts
that connector as routed. A `Deviation`, `N` or `OutOfSpec` binding is a return bound to a
statistic of the library case (`= deviation`), which the rendering draws no edge for, so the
report counts its route as not drawn, and the statistic's symbol as positioned, though the pin
sits on the def's border rather than at the Layout written for it. In general an interconnection
rendering draws every exposed analysis def as such a node and every drawn feature — node or
pin — whose value names another drawn feature as a binding between them.

```sysml
part def 'Timer Analysis' :> Timer {
    view 'Timer Parametrics' {
        expose 'Timer Analysis Monte Carlo'::observed;
        expose Timer::t;
        expose 'Timer Analysis Monte Carlo';
        metadata DiagramLayout::Layout about 'Timer Analysis Monte Carlo' { x = 70; y = 56; width = 81; height = 26; }
        metadata DiagramLayout::Layout about Timer::t { x = 35; y = 98; width = 156; height = 26; }
        metadata DiagramLayout::Route about 'Timer Analysis Monte Carlo'::observed { points = (105, 82, 105, 98); }
        render Views::asInterconnectionDiagram;
    }
}
```

`sysml out.sysml -analysis "'Timer Analysis Monte Carlo' <object>" -runs 100 -seed 7` then
runs the case: each run on a fresh subject seeded from the seed and the run number, its
observation tabled, and the case concluded once over the sample — `runs`, `mean`,
`deviation` (the sample standard deviation, none under two runs) and `outOfSpec` (the runs in
which a check of the case did not hold) bound and the declared returns evaluated over them; see
[Running an action many times](cli.md#running-an-action-many-times). Run once, without
`-runs`, the statistics stay unbound: an analysis of one run is not passed off as one of many.

## The report

Nothing is dropped silently. Every element the reader saw is in the report exactly once with
one of four verdicts:

- **mapped** — a faithful v2 form.
- **approximated** — written, but not one-to-one; the note says what was lost or changed.
- **unmapped** — no v2 form was written. The element appears in the notation as a comment at
  the place it would have gone, so a reader of the migrated model can see the gap.
- **skipped** — the standard profiles and libraries, the modeling tool's own profiles and the
  content they mark (specification-dialog customization, UI mockups, simulation-tool
  configuration; the reason names which), and the user's own elements nothing in the model
  refers to (an event no trigger names), which no v2 form would represent; the summary counts
  the profile and library content apart from the unreferenced elements. A user's profile is
  not skipped: its stereotypes are mapped to `metadata def`s.

The text form (default) groups by verdict, unmapped first, one line per element: kind with its
stereotypes, qualified v1 name, `xmi:id`, the v2 name it became, and a note. The JSON form
(`-migration-report x.json`) is the same content as `{formatVersion, source, exporter, entries: [{id, kind,
name, target, verdict, note}], input, output, files}` for tooling, described by
[`migration-report.schema.json`](migration-report.schema.json). `formatVersion` is `1`; it moves when a
field is removed or changes meaning, not when one is added (see the [compatibility contract](#compatibility-contract)). `input` and `output` are `{sha256, bytes}` of the
document read and of the model written, and `files` maps each image file written beside the model, by its
relative path, to the same pair, so a reader can tell whether a model it holds is the one the report accounts for. Without `-migration-report`, the one-line summary
goes to stderr. The report and the results are written once the model is, and a run that fails
leaves neither: what an earlier run wrote at those paths is removed when the run starts, so a
report found there is the report of the last run and of a model that was written. The one exception is an
earlier file the run can neither remove nor empty (a read-only file in a read-only directory): the run stops
with exit `2` naming that file, which is still there. A migration that wrote nothing of a document holding elements — none mapped or
approximated — opens its summary with `nothing of the model was written` and the counts, and
`sysml` exits `3` after writing the output and the report, which gives the reason for each
element; pushed to a repository branch (`-o flexo://…`), such a migration is refused instead
and the branch left as it was. `-migration-results x.json` writes beside it the
[result snapshots](#run-configurations) of every run configuration, and reports what it wrote
in one line: `results of 3 run configuration(s): 2 with 15 stored snapshot(s)`.

## Compatibility contract

The migration is experimental, so most of what it writes may change between releases. This
section names the part that is already held, the part that stays free to improve whatever the
status, and the part that is not held yet, so that lifting the experimental status is a matter
of closing the last list rather than of deciding what "stable" means then. Each clause that is
held is pinned by a test.

**Held today**

| Clause | What a caller may rely on | Pinned by |
| --- | --- | --- |
| Repeatable | The same document, migrated by the same build under the same options, is written as the same bytes: the notation, the text report and the JSON report. Holds by default and under `-portable` and `-strict`. | `TestMigrationIsRepeatableAndItsReportConformsToTheSchema` |
| Report schema | The JSON report `-migration-report x.json` writes conforms to [`migration-report.schema.json`](migration-report.schema.json) (JSON Schema, draft 2020-12). `formatVersion` is `1`. A property may be added without the version moving, so a reader ignores what it does not know; removing a property, or changing what one means, moves the version, and a reader refuses a version it does not know. | `TestMigrationReportSchemaRefusesWhatAReaderCannotRelyOn`, `TestMigrationReportSchemaDescribesEveryProperty` |
| Verdicts | Every element the reader saw has exactly one entry, with one of `mapped`, `approximated`, `unmapped` and `skipped`. A fifth verdict moves `formatVersion`. | The schema, and [Guarantees](#guarantees) |
| One migration on every surface | `Migrate` over gRPC answers the notation `sysml -migrate` writes and, with `report: true`, the same report text and entries, entry for entry and in the same order. The request has no `-portable`. It carries the entries as a `MigrationReport` message, whose shape `api/proto/sysml.proto` states; the schema above describes the JSON file only. | `TestMigrateReturnsWhatTheCommandLineWrites` |
| Sidecars on every surface | `Migrate` with `results` answers the result index `-migration-results` writes, byte for byte apart from the name the caller gave the document, and the image files `-migrate` writes beside the model, in path order. A document sent inline is migrated as the same document named by path. | `TestMigrateReturnsTheSidecarsTheCommandLineWrites` |
| One model in every container | A document is migrated to the same notation and the same report entries whether it arrives as `.xmi`, `.xml` or `.uml`, or inside an `.mdzip` or `.zip` archive under any entry name the reader reads. | `TestMigrationReadsTheSameModelFromEveryContainer` |
| Checkable output | What is written parses and analyses clean, and `-strict` output refers to no library beyond the standard's. | [Guarantees](#guarantees) |

**Free to improve, experimental or stable**

Stable promises what a verdict means, the report and identity. It does not promise the text
written for an element, so these may change from one release to the next after the experimental
status is lifted as they may today:

- **The v2 form of a v1 element.** What an element is written as, the names the migration makes
  up and the wording of a note. A release that writes an element in a better form may move the
  verdict that element gets with it, an `approximated` element becoming `mapped`; what each
  verdict means does not move. The measured corpora pin the count of each verdict, so a change
  that moves one shows it. A caller that follows an element from one release to the next goes
  by its identity, not by its text.
- **Text report layout.** The text form is for reading. A program reads the JSON form.
- **Order of `entries`.** It is repeatable and not otherwise specified, so a reader matches
  entries by `id`.

**Not held yet**

- **Identity across migrations.** With `-project-id`, or `MigrateRequest.project_id` over the
  service, each v1 element written as a named declaration of its own carries its `xmi:id`,
  which follows a rename or a move ([Stable identity](#stable-identity-with--project-id)); so
  do the declarations written beside a rule and a port's payload, under ids made of it,
  and the pins, results, accepted payloads, receptions and `context` parameters of a behavior.
  Not held: an element written without a name has no identity an edit leaves in place, the
  other named declarations a migration writes beside an element's own are identified by
  their qualified names and move with a rename (the table under Stable identity says
  which), and nothing merges a later v1 export into a model edited in v2.

A change to a held clause is a breaking change: it is announced in the changelog under
**Changed**, and where it concerns the report it moves `formatVersion`.

## Guarantees

Every migrated model is gated in the test suite to:

1. parse and analyse clean under the v2 semantic passes (`go test ./internal/translate/migrate`),
2. round-trip through Turtle (notation → `.ttl` → notation → `.ttl`) without changing its graph,
3. account for every element in the report, and leave a comment for every unmapped one.

A model the reader cannot make sense of — not XMI, a zipped project container, a document
without a model — is refused with an error naming the reason rather than migrated partially.

### Stable identity with `-project-id`

A migration names v2 declarations after their v1 elements, so by default a v2 element is
identified by its qualified name: rename a block in the v1 tool, migrate again, and the result
holds a different element. `-project-id <id>` carries the v1 identity over instead. Each root
package is bound to the project by an `IdentityMetadata::ProjectRef` annotation, and every v1
element that has a v2 declaration of its own states its `xmi:id` in an
`IdentityMetadata::ElementId` annotation about that declaration (see
[element identity annotations](../project/element-identity-annotations.md)):

```sysml
metadata : IdentityMetadata::ProjectRef about Model { projectId = "my-project"; }
metadata : IdentityMetadata::ElementId about Model::Design::Vehicle { id = "_blk_vehicle"; }
```

The annotations follow the model at the top level. A member written `private` or `protected`, or a
variable of an activity, a structured node or a loop, cannot be named from there, so its annotation, and
those of what it holds, are written in its owner's body; the root holding it is bound to the project even when no other identity is written under it. Migrating the same v1 model again writes the same bytes; migrating it after a
rename or a move writes the same `id` about the declaration's new name, which is what lets a
repository or a diff pair the two versions of the element.

Over the service the project is `MigrateRequest.project_id`, under the `migrate_project_id`
capability, and the migration it answers is the one the command writes. Every client's migrate
call takes it (`WithProjectID`, `project_id`, `projectId`, `ProjectId`, `withProjectId`) and
refuses to send it to a service that does not report the capability, since that service would
answer a migration without the identities asked for. A blank id, or one holding a control
character, is `INVALID_ARGUMENT`.

The identities hold through an edit of the migrated text: a declaration renamed there, along
with the annotation that names it, keeps its id, and a declaration added there declares none
and takes a derived id that meets no written one. Folding a later migration of the v1 model
into v2 text that has been edited since is not done by the migrator.

Not every v1 element takes its id along, and the report says which do not:

| v1 element | Identity |
|---|---|
| Written as a declaration of its own, under a name | Its `xmi:id` |
| A constraint written as a rule of its owner (a constraint usage, the constraint definition it asserts and that definition's `context` parameter) | The usage takes the `xmi:id`, the definition `<xmi:id>-def`, the parameter `<xmi:id>-context`; a rule with no name writes the definition alone, which takes the `xmi:id` |
| A port typed by a value type, a signal or a block (the port and the directed feature it holds, written under the port's name inside it) | The port takes the `xmi:id`, the feature `<xmi:id>-payload` |
| An association written as a connection def with its one connection usage beside it | The def takes the `xmi:id`, the usage `<xmi:id>-usage` |
| A relationship written as one connection between usages of its ends, under its own name or a made one (a derivation, a refinement, a use case relationship) | Its `xmi:id`; one written once for each pair of its ends takes none |
| The part, action, occurrence or item usage written of a definition in its package for a connection to join (the usage a connection written for an association, a derivation, a refinement or an actor's link joins), which is no v1 element of its own | `<xmi:id>-joined`, of the definition's `xmi:id`; written only where the definition's own id is |
| The event occurrence a lifeline holds for the end of a message | Its `xmi:id`, of the occurrence specification |
| A pin an action declares, the result an action writes for its output pin and the payload an accept names | Its `xmi:id`; a pin standing for a parameter of the called definition takes none, as below |
| A reception (the action usage its owner performs, and the action definition that usage is typed by when one is written, with that definition's `context` parameter) | The usage takes the `xmi:id`, the definition `<xmi:id>-def`, the parameter `<xmi:id>-context` |
| A fork, join, merge or terminate the migrator makes up in a behavior's body, which is no v1 node of its own: the fork written off `start` where several nodes start the behavior, the fork, join or merge written before or after a node that several control flows leave or reach, the terminate written for a `RaiseExceptionAction`, and the fork `spread` of a reception accepted via several ports | `<xmi:id>-start` of the behavior's (or the structured node's) `xmi:id` for the fork off `start`; `<xmi:id>-setup-start`, `-test-start` or `-body-start` of the loop's for the fork off the `start` of a loop's setup, test or body; `<xmi:id>-fork`, `<xmi:id>-join` or `<xmi:id>-merge` of the `xmi:id` of the node it is written for; `<xmi:id>-terminate` of the raise action's; `<xmi:id>-spread` of the reception's. None where that behavior's or node's own `xmi:id` is not written as its identity (a final node written as another's `done`, for example) |
| The features a v1 fork, join or merge carries its object flows by (`inputObjectN`, `outputObjectN`), which are no v1 elements of their own | `<xmi:id>-in-<flow xmi:id>` for the feature an object flow enters the node by and `<xmi:id>-out-<flow xmi:id>` for the one it leaves by, of the node's `xmi:id` and the flow's, so the id follows the flow where the order of the node's flows, and with it the feature's name, changes. Written only where the node's own id is, and where the flow's `xmi:id` holds only the characters of an element id; a made id that is an `xmi:id` of the document stays that element's, and two features whose ids join to the same one (a node's or a flow's `xmi:id` that itself holds `-in-` or `-out-`) take it for neither, with a note |
| The actions the migrator makes up to write a loop, which are no v1 nodes of their own: its `setup`, the `iterate` loop and its `cycle`, the `test`, the `closing` decision and its `again` branch of a loop tested first, the `body`, the `next` assignments and the `results` | `<xmi:id>-setup`, `-iterate`, `-cycle`, `-test`, `-closing`, `-again`, `-body`, `-next` and `-results`, of the loop's `xmi:id`; written only where the loop's own id is. The private `ended` flag takes none, as no name written outside the loop reaches it. An id made of another `xmi:id` that would be an id derived under one of these (the payload of a port whose `xmi:id` is `<xmi:id>-iterate_p`, `<xmi:id>-iterate_p-payload`) is no longer written, and that element's entry says so |
| The parallel state the migrator makes up to hold the several regions of a state or a state machine (`regions`), which is no v1 element of its own | `<xmi:id>-regions`, of the `xmi:id` of the state or state machine; written only where that element's own id is. An id made of another `xmi:id` that would be an id derived under it (the payload of a port whose `xmi:id` is `<xmi:id>-regions_p`, `<xmi:id>-regions_p-payload`) is no longer written, and that element's entry says so |
| The members of each accept loop written for a reception: the accept (`receive`), its payload and the performed method (`run`) | `<xmi:id>-receive`, `-payload` and `-run`, of the reception's `xmi:id`; for a loop accepting via a port, `<xmi:id>-receive-via-<port xmi:id>`, `-payload-via-<port xmi:id>` and `-run-via-<port xmi:id>`, written where the port's `xmi:id` holds only the characters of an element id, whether or not the port's own id is written; all only where the reception's own id is written. `<xmi:id>-spread` and `<xmi:id>-def` are written as before, whether or not it is. A member's id that is also made for another declaration (the payload of a port whose `xmi:id` is `<xmi:id>-receive-via`, another reception's `-def` or `-spread`) stays that one's, and the reception's entry says so; two members that join to the same id (`xmi:id`s that themselves hold `-receive-via-`, or a port's that is a role) take it for neither, and both receptions' entries say so. The parameters bound in the performed method take none. An id made of another `xmi:id` that would be an id derived under one of these (the payload of a port whose `xmi:id` is `<xmi:id>-receive_p`, `<xmi:id>-receive_p-payload`) is no longer written, and that element's entry says so |
| The attributes written for a duration observation of an activity, and the `stamp` action that reads the clock beside a node | The observation's `xmi:id` for the attribute holding the elapsed clock and `<xmi:id>-started` for the one holding its start; `<xmi:id>-start-stamp` and `-end-stamp`, of the node's `xmi:id`, for the stamp before the node and the one after it, written only where the node's own id is; `<xmi:id>-started` only where the observation's own id is. The observation's own id gives way, with a note, to an `xmi:id` of the document that is an id derived of it (`<xmi:id>_om`, `<xmi:id>_p0`), and neither attribute then takes an id; `<xmi:id>-started` and the stamp ids give way, with a note, to any other declaration the same id is written for, such as a reception's member via a port whose `xmi:id` ends in `-started` or `-start-stamp`. The attributes and stamps of an activity written inline, as a state's entry, do or exit action or as a transition's effect, take these ids as those of any activity do. Those of an observation a loop node owns take none, which are written in the loop's setup, test and body: the observation's and the node's entries say that no name written at the annotation reaches the declaration. An id made of another `xmi:id` that would be an id derived under one of these (the payload of a port whose `xmi:id` is `<xmi:id>_p`, `<xmi:id>-started_p` or `<xmi:id>-start-stamp_p`, its `-payload`) is no longer written, and that element's entry says so |
| A behavior written inline as a named action: a state's `entry`, `do` or `exit` action and a transition's effect, with the nodes of its body and the declarations made up there (the fork off `start`, a fork, join or merge beside a node, a duration observation's attributes and stamps) | The action takes the behavior's `xmi:id`, and each declaration in its body the id it takes in any behavior. Under a named transition and under a state the annotations are written with the others, by qualified name; the effect of a transition written without a name, which no qualified name reaches, and the effect of an initial transition, written as the entry action beside it, state their identities at the end of the effect's own body: the effect's by an annotation of no name (`metadata : IdentityMetadata::ElementId { … }`), which no declaration of the body can take, and those of its body by their names in it; an effect of no body is then written with one that holds the annotation alone. The action's `xmi:id`, and that of a node in such an effect, gives way, with a note, to an `xmi:id` of the document that is an id derived of it (`<xmi:id>_om`, `<xmi:id>_p0`). An effect written without a name of its own (`do action { … }`) takes none, a known limit, as does the effect of a transition written without a name once for each of its triggers or ports, with a note: no copy is the effect more than another, as do the declarations made up in an inline action for no v1 element (a script's local attribute, the actions deferring an event of a state) |
| The `context` parameter written in the definition of an operation, an activity, an opaque behavior or a state machine | `<xmi:id>-context`, of the behavior's `xmi:id` |
| An id made this way (`<xmi:id>-def`) that is an `xmi:id` the document writes (of an element, a stereotype application, a diagram or a diagram's symbol), or that an `xmi:id` of the document would be an id derived under (`<xmi:id>-def_om`, `<xmi:id>-def_p0`); the `xmi:id` of a connection, of an event occurrence, of a derivation written under a made name, of a node of a part of a loop or its pin, or of an activity node written as a placeholder action, that another `xmi:id` of the document would be derived under | None for that declaration: the id gives way and the other element keeps its id; the entry's note names the id |
| Any other named declaration written beside the element's own or for no single element (an instance usage written for a slot, the calculations and viewpoints of a document, a terminate written under a perform, a control node made up for a node whose own `xmi:id` is not written, the parameters bound in the method a reception performs) | None, a known limit: such a declaration is identified by its qualified name, so it reads as removed and added when a name on its path changes |
| An `xmi:id` holding anything but letters, digits, `_` and `-` | None; the entry's note says the id is not an element id |
| Written without a name (an anonymous private part) | None; the entry's note says no name refers to it |
| A behavior written as the body of its operation | The operation's; the behavior's entry says so |
| A pin standing for a parameter of the called definition | The parameter's |
| An `xmi:id` that is another element's id in the migrated model, or an id derived under one (its owning membership, a node of its expressions) | None; the entry's note names what the id meets. Ids meet only within the project: a root with no identity of its own is bound to none, and its derived ids are a space apart. An id that meets only an identity taken back is kept, and a root left with no identity loses its binding, so an id that meets only an id derived in that root is kept as well, also where such roots meet each other in a circle |
| A node of a part of a loop (its setup, its test or its body), with its pins | Its `xmi:id`: the loop is written as `action iterate loop action cycle { … } until ended;`, the loop and its body both under made names, so a node of the setup is a member of `setup`, one of the test of `iterate::cycle::test`, and one of the body of `iterate::cycle::body`, or of `iterate::cycle::closing::again::body` in a loop that tests first, whose body is the `else` clause `again` of the decision `closing`. A node the model names `cycle`, `closing` or `again` keeps its name and the made action takes a number (`cycle2`), as it does beside a variable or a pin of the loop under that name and beside any element of that name a part could refer to bare (a member of an enclosing package or block, such as an activity a part calls, the type of a pin or a signal accepted), so the reference still reaches the element; the made action is reserved nowhere outside its loop, so a later loop's variable of that name keeps it too; a loop that tests last writes neither `closing` nor `again`. A node or a pin at any depth inside a part gives way to an `xmi:id` that would be an id derived under its own; a variable, a loop variable among them, keeps the identity it has always taken |
| A declaration no name written at its annotation reaches (one written inside a body that has no name) | None; the entry's note says so. No fixture of the migrator writes one |
| A diagram, written as a view | Its `xmi:id`, on the view, so a renamed diagram is still the same view. None when the diagram writes no `xmi:id`, when the id is not an element id, when another element or diagram of the model writes the same `xmi:id` (the documents of an archive may), when it is an id derived under an element's (its owning membership, the id made for an element that writes none), when another `xmi:id` of the document would be an id derived under it, or when the view alone would bind its root to the project and an element's `xmi:id` is an id derived in that root; the diagram's entry says which. A diagram not written as a view takes none |
| A table, matrix or relation map diagram written as a view and a Document (the Document definition, the Table it holds with its `rows` calculation, and the row query with its parameter) | The Document takes `<xmi:id>-document`, the Table `<xmi:id>-table`, the query `<xmi:id>-query`, of the diagram's `xmi:id`, so a renamed diagram keeps all three; the Table's `rows` calculation takes `<xmi:id>-table-rows` where the Table's id is written, and the query's `candidates` parameter `<xmi:id>-query-candidates` where the query's id is written and the query has that one parameter (several are numbered in the order the expression meets them and take none). None when the view takes no identity or has it taken back, when the diagram carries more than one table definition, or when the Document is written at the top level; a made id gives way as the row on made ids says, with a note on the diagram's entry |
| The Document definition written for a «Document» class | `<xmi:id>-document`, of the class's `xmi:id`, beside the class's own declaration. None where the class's own `xmi:id` is not written as its identity, nor for a Document written at the top level. The row query definitions written beside the Document are identified with the blocks they serve, as the next row says |
| A Section of that Document and a block in it (a Paragraph, Table, List, Diagram or Image), the `rows`, `items` or `values` calculation a block holds, and the row query of a block with its parameter | The Document's id, then the `xmi:id` of each source element on the way to the declaration and what it is of it, joined by `-`: the property that places a view writes `-<property>-section`; a block writes the `xmi:id` of its node and its kind (`-<node>-paragraph`, `-table`, `-list`, `-diagram`, `-image`), with the `xmi:id` of the diagram before the kind when it shows or captions a diagram (`-<node>-<diagram>-diagram`, `-<node>-<diagram>-caption`, `-note`) and, where that diagram has several table definitions, the `xmi:id` of the definition after it for each Table and its caption (`-<node>-<diagram>-<definition>-table`, `-caption`), of each call it is reached through, and of the element of each loop pass it is written in; a Section a node writes takes `-<node>-section`, and what it holds starts from the Section's id; a calculation adds its name to its block's id (`-rows`, `-items`, `-values`). So the id does not hold the declaration's name or place: it is the same after a rename and after the views, exposed elements or nodes change order. None where the Document's id is not written, where an `xmi:id` on the way is not an element id, or where two declarations of the document would make one id (each then carries a note on the class's entry); a calculation takes none where its block takes none. The row query written beside the Document for a Table, List or Paragraph adds `-query` to its block's id, and the query's `candidates` parameter `-candidates` to the query's, where the query has that one parameter (several are numbered in the order the expression meets them and take none); the query takes none where its block takes none, the parameter none where the query takes none. A made id gives way as the row on made ids says; a Section's id that gives way leaves the ids inside it |
| A reference usage that Document declares of a definition, through which a Diagram block reaches a view the definition holds (`ref modes : Pump::Modes;`), which is no v1 element of its own | The Document's id, then the `xmi:id` of the definition and `-reference` (`<xmi:id>-document-<definition xmi:id>-reference`), so the id follows the definition where a rename of it, or another member of the Document taking its name, changes the reference's name. None where the Document's id is not written, where the definition's `xmi:id` is not an element id, or where another declaration of the document would make the same id (each then carries a note on the class's entry); a made id gives way as the row on made ids says |
| The viewpoint usage nested in a viewpoint's definition | `<xmi:id>-viewpoint`, of the viewpoint's `xmi:id`. None where the viewpoint's own `xmi:id` is not written as its identity |
| The end a connection def writes for a member end that a class owns, which is written as that class's property as well | The property takes the `xmi:id`, the end `<xmi:id>-end`, so a renamed property keeps both. None where the property's own `xmi:id` is not written as its identity, a private or protected property or port that states its identity in its class's body among them, nor where two connection defs write an end for the one property; an end the association owns takes its own `xmi:id` |
| The two ends of the connection def written for a derivation | `<xmi:id>-original` and `<xmi:id>-derived`, of the derivation's `xmi:id`. None where the derivation's own `xmi:id` is not written as its identity, as for one written once for each pair of its ends |
| The usage by which an object runs its classifier behavior (`perform action` of an activity, `exhibit state` of a state machine), a viewpoint's method among them | `<xmi:id>-usage`, of the behavior's `xmi:id`, or of the operation's when the behavior is written as the body of its operation. None where that `xmi:id` is not written as the identity of the definition |
| The occurrence usage by which a block binds the lifelines of an interaction it owns to the features they stand for | `<xmi:id>-usage`, of the interaction's `xmi:id`: one usage for an interaction, however many interaction uses refer to it. None where that `xmi:id` is not written as the identity of the definition. The id rests on this migration's scheme of made ids, the interaction having no v1 element for its usage |
| An interaction use written without a name | Its own `xmi:id`, on the occurrence usage written under the name made of the interaction it refers to, as a named one takes; each of several in one interaction takes its own. It gives way, with a note, to an `xmi:id` of the document that would be an id derived of it (`<xmi:id>_om`, `<xmi:id>_p0`). None, named or not, for an interaction use under a combined fragment's operand: a known limit |
| A message written without a name | Its own `xmi:id`, on the message written under the name made of what it does (`callSpin`, `sendGo`, `replySpin`, `createM`), as a named one takes; each of several in one interaction takes its own, and the action its receiving event performs and the parameters that action binds take theirs as a named message's do. It gives way, with a note, to an `xmi:id` of the document that would be an id derived of it (`<xmi:id>_om`, `<xmi:id>_p0`), and, once every identity is written, to any other declaration of an archive written with that `xmi:id`, whatever element it is written for (a class, the action performed for a reception, the parameter of a pin, the parameter another call binds with an argument of that `xmi:id`), which keeps it and which the note names; not to a diagram, a comment or an import that writes it, which take none, though no element takes an `xmi:id`, a named one's either, where the report's one entry for it is that of such a comment or import, read in a later document; the note is the message's where the report's entry for that `xmi:id` is its own, the report keeping one entry for an `xmi:id`; its call then takes none. Where the parameter of another call that keeps the `xmi:id` takes none afterwards, its own message's id being taken back, the `xmi:id` is written for neither, as before, and the note says so and why. Where the parameters of two or more other calls are written with it, none of them nor the message takes it in any document order, as before, and the note names them. A message two occurrences of one lifeline name as theirs is written once, received at the event it names, and takes one id |
| The action a call message's receiving event performs, and a parameter it binds | The action takes `<xmi:id>-call`, of the message's `xmi:id`, and a parameter the `xmi:id` of the message argument bound to it. None where the message's `xmi:id` is not written as its identity; none for a parameter, with a note, where the action's id is not written, where its argument's `xmi:id` holds a byte an id may not, or where another declaration of an archive is written with that `xmi:id` as well, which keeps it whatever becomes of the action's id, though not where a diagram, a comment or an import writes it, which take none. The action's id rests on this migration's scheme of made ids, a call having no v1 element for its performance: an execution specification is not written and its `xmi:id` is not the action's |
| The analysis def written beside a block of the tool's Monte Carlo pattern, with its subject `analysed`, its `run` and each statistic it returns | `<xmi:id>-analysis` of the block's `xmi:id` for the def, and that id followed by the member for each of the others (`-analysis-analysed`, `-analysis-run`, `-analysis-Mean`, `-analysis-Deviation`, `-analysis-OutOfSpec`, `-analysis-N`). A statistic a named connector of the block is written as keeps that connector's `xmi:id` and takes none of these. Where that connector's own `xmi:id` is not written (one outside the element-id shape, for example), the statistic takes no id at all. None where the block's `xmi:id` is not written as its identity, none for the members where the def's id is not written, and none for a def at the top level |
| The analysis `Monte Carlo` an instance's statistic slots are recorded as; the `target` part and the `run` a simulation configuration is written with | `<xmi:id>-analysis` of the instance's `xmi:id`; `<xmi:id>-target` and `<xmi:id>-run` of the configuration class's `xmi:id`, under whatever name the part and the run take. None where that `xmi:id` is not written as the identity of the instance or the configuration |
| An activity node written as a placeholder action (`action x { in a : T; /* not migrated: … */ }`): a node of no v2 form, a call whose behavior is not found or has no v2 function, a variable, feature or reduce action that cannot be written | Its `xmi:id`, as any node's: the placeholder is the declaration that keeps the node's place in the flow, and the successions, flows and relationships written to it and the pins it declares are the node's. The id does not mean the node was migrated: the report's verdict for the node is unchanged, **unmapped** for a node that is not migrated, and the placeholder performs nothing. Where another element's `xmi:id` is an id derived of the node's (`<xmi:id>_om`, `<xmi:id>_p0`, `<xmi:id>_p0_p1`), that element keeps its id and the placeholder takes none, with a note on the node, wherever the placeholder is written (an activity, a state's entry, do or exit action, a transition's effect) and whatever the other element is, another placeholder and a chain of them (`_x`, `_x_om`, `_x_om_om`: the last stands) included. Where the documents of an archive write the node's `xmi:id` for another element as well, the placeholder takes none either, with a note. A node that is not migrated never takes an id from another declaration. In an inline action it is stated as any node there is |
| Mapped onto a relationship or a clause of another declaration, unmapped with no placeholder written or skipped | None |

A project id is at least one character that is not a space and holds no control character (a tab,
a line break). `-project-id` with an empty id, a blank one or one holding a control character is a
usage error, exit 2, as it is for the library's `Options.ProjectID`.

`-strict` writes no identity annotation: `IdentityMetadata` is an OpenSysML library.

### Portable output with `-portable`

The default migration writes what v1 has no standard v2 form for through OpenSysML's own
library packages — `StateMachines` for a pseudostate, `Stochastic` for a branch probability,
`DiagramLayout` for a view's geometry, `MigrationMetadata` for the names the migration made up,
`DocumentQueries` for a document or table, `RandomFunctions` or `Simulation` for a simulation
profile — which OpenSysML ships and a tool built on the standard library alone does not.
`-portable` leaves the migration as it is and appends those packages to the output: every
library package the notation refers to by qualified name, and every one those refer to in
turn, follows the model under a comment saying so, written as the library ships it — a
`library package`, not a `standard library package`, which is what a file of one's own may
declare. A KerML library (`RandomFunctions`, `OpenSysMLMathFunctions`) is written in
its SysML spelling, its functions as `calc def`s; one with no SysML spelling is left
referenced, and the report says so. The report's summary names the packages inlined —
`inlined 5 OpenSysML library package(s): DiagramLayout, DocumentQueries, MigrationMetadata,
StateMachines, Stochastic` — and its JSON form lists them under `libraries`. The one file then
loads in the pilot implementation, or a modeling tool built on it, on its own; OpenSysML loads
it too, the inlined packages standing in for its own. A migration that must also read as
standard notation, with no OpenSysML reference left in it, is `-strict`'s, below.

### Portable output with `-strict`

A migration under `-strict` writes only notation a pinned SysML v2 production admits, so the
output analyses clean under [strict conformance](../guide/03-command-line.md#strict-conformance),
and refers to no library beyond the standard's, so a tool without OpenSysML's libraries — the
pilot implementation, or a modeling tool built on it — loads the file on its own. What the
default migration writes through an OpenSysML library a strict one writes otherwise, or refuses
with a report line:

- the `MigrationMetadata::SynthesizedName`, `StandIn` and `LibraryNameAvoided` markers become
  comments (`// names the migration made up: a, b`), the report carrying the same information;
- an `AppliedStereotype` marker becomes a line comment (`// applied stereotype «Critical»: level =
  high`), and the one recording a plain dependency's kind is omitted: the dependency's name,
  `'A traces B'`, carries it alone;
- a `choice` or `junction` pseudostate, by default `#StateMachines::<kind> state x;`, is a plain
  `state x;` whose guarded transitions are the pseudostate's, reported approximated since a
  run no longer passes through it in one step; its `else` branch, which a plain state's
  transitions would compete with rather than fall back to, is guarded by the negation of the
  other guards (`if not (count < 2)`), or written unguarded with a report line saying so when
  one of them is not a v2 expression; a `shallowHistory` or `deepHistory` pseudostate,
  which has no standard form, is refused, with the transitions into and out of it;
- a decision node's branch probability, by default `@Stochastic::Probability`, trails the
  succession as a comment (`then b; // probability 0.25`);
- a duration constraint over an interval, by default a `RandomFunctions::uniform` draw, is a
  fixed wait of the interval's midpoint when both bounds are literal numbers, refused otherwise;
- a «Document», a «DiagramTable» or «InstanceTable», whose forms are `DocumentQueries`
  documents, are refused, a «Document» before its content is planned, so every view and
  paragraph in it is reported unmapped with it; a Monte Carlo analysis is written as the ordinary analysis without its
  `Simulation::MonteCarlo` generalization, reported approximated, and a simulation configuration
  with its run settings as a comment in place of `@Simulation::Configuration`;
- a view carries no `DiagramLayout` geometry; a `-layout` export and the diagrams' own symbol
  streams are still joined to the views they match, the report's layout account counting the
  views whose geometry is omitted rather than reporting them missing.

The one OpenSysML reference a strict migration keeps is the deferral encoding's
`@MigrationMetadata::DeferredEvent` and `#MigrationMetadata::DeferredKeeper` annotations,
described under [Deferred signals](#deferred-signals): the encoding itself is standard notation,
and the annotations are what lets a run give a transition on the deferred signal its due; a
tool that does not know them reads the state as it is written. A transition to or from an
unmapped vertex is refused rather than written to an undeclared name.

Strict output validates against the pinned pilot implementation with the standard library
alone; see [Pilot differential](../project/pilot-differential.md). Default output needs the
whole OpenSysML library directory beside it, `.kerml` files included (`RandomFunctions`, which
migrated Monte Carlo analyses call, is KerML).

#### Deferred signals

A v1 state that defers a signal keeps every occurrence arriving while it is active and
dispatches them once the state machine leaves it. SysML v2 has no deferral notation, so the
migration writes, in both modes, the same behavior with standard members of the state, each
named through `MigrationMetadata::SynthesizedName` so it cannot collide with the state's own:

```sysml
state Off {
    @MigrationMetadata::DeferredEvent { ref :>> signal : Door; }
    item deferred : Door[*] ordered;
    do action buffer {
        first start then receive;
        #MigrationMetadata::DeferredKeeper action receive accept kept : Door;
        then action keep { assign deferred := SequenceFunctions::including(deferred, receive.kept); }
        then receive;
    }
    exit action flush {
        for kept in deferred { send kept to self; }
        then action clear { assign deferred := (); }
    }
}
```

The do action's accept loop keeps each occurrence in the `item` buffer for as long as the
state is active — a do action runs for the whole activation, substates included, which is
exactly when v1 defers — and the exit action sends the kept occurrences back to the object in
order, so the state entered next takes them as if they had just arrived, then empties the
buffer so a later visit to the state replays only what that visit kept. With several
deferred signals the state has one buffer and one accept loop per signal, the loops forked
beside each other in the one do action, and the one exit action flushes every buffer — one
signal at a time, each in arrival order, so the order between occurrences of different
signals is not kept (UML leaves the order of the event pool open, so this is a permitted
approximation; the note says so). A do
behavior of the state's own runs as one more branch of that fork; an exit behavior of its own
runs first in the exit action, the flush following it; a do behavior that has no action
form (a state machine, say) is left out of the fork and noted. The trigger and its signal event are
reported approximated with a note naming the members. The signal is kept by every route it
reaches the object, as a transition's trigger would accept it: an accept loop from the object
itself and one `via` each port a connector or declaration delivers the signal to, or, when
the deferrable trigger names ports, one `via` each of those ports alone. The flush sends every
kept occurrence to the object itself, which a trigger naming no port accepts (the note says
so). A signal a transition out of the state itself accepts unconditionally is not kept by the
routes that transition accepts by — in v1 the transition wins — while a route it does not accept
by (the object itself, when the transition's trigger names one port) keeps its loop; a state an
unguarded completion transition leaves keeps none, as its do action would never complete (both
reported; the dropped deferral is kept as a comment), while a state whose completion transitions
are all guarded keeps the signal — the guard may hold it active for as long as the deferral
matters — and the completion transition then never fires, the state leaving by triggered
transitions alone (the note says so). A
transition accepting the signal under a guard, or out of a substate, does not stop the
deferral: in v1 the transition wins only while its guard holds or its substate is active,
and the signal is deferred otherwise; the standard leaves open which of a transition and a do
action's accept takes an occurrence both could, which the OpenSysML runtime settles for the
transition whenever it fires — out of the deferring state or out of a substate within it — and
for the accept loop otherwise; the note names the transition. A transition out of a state
enclosing the deferring one, or out of a state in a region beside its own, that accepts the
signal is one v1's deferral takes precedence over while the deferring state is active; the
standard encoding cannot hold a signal back from either, so the enclosing state's transition
takes each occurrence it can fire on, and a transition of another region fires on an occurrence
the loop keeps as well — the note names the transition, so the difference is on record. Only a
transition the migration
writes takes a signal, whatever it is written to — a transition into a terminate pseudostate,
written to `done`, or into a submachine state through a connection point reference, written to
the entry point's state, counts as any other: one it refuses — into a final state of another region, a state of
another machine, a vertex whose ends it refuses, or, under `-strict`, a history pseudostate,
which has no standard v2 form — takes none, so the deferral keeps every route it would have
accepted by; nor does such a completion transition drop the deferral. This is the one point
where the modes differ: the default migration writes the history pseudostate and the
transition into it, so that transition wins over the deferral as any other, while `-strict`
refuses both and the state keeps the signal. An internal transition of the
state is written as a self transition, which exits and re-enters the state where v1 stayed in
it: the exit action sends the kept occurrences to self, and the accept loop, started again by
the re-entry, keeps them again unless a transition then accepts them — so the buffer survives
the internal transition, though its occurrences pass through dispatch once more (the note says
so).

The `@MigrationMetadata::DeferredEvent` annotation is written for every signal the state
declares deferrable, kept or not, so a consumer sees what the state deferred without reading
the encoding; `MigrationMetadata` is a bundled OpenSysML library the migrated document imports.

The accept of each keeping loop is written
`#MigrationMetadata::DeferredKeeper action receive accept kept : Sig;`. The annotation marks
it as the accept that keeps the signal for the state rather than consuming it: the runtime
lets any other accept of the signal the state's own do behavior is parked at take an
occurrence first, and the loop keeps only what nothing else of the state takes. The keeper is
known by the annotation's resolved type alone, never by where the accept stands, so an accept
of the deferred signal written without it — at any level of the do action — is an ordinary
accept. Output migrated before the marker existed wrote the loop's accept bare, so the checker
reports an unmarked accept of a deferred signal at the root of a `DeferredEvent` state's do
action, where no accept of that signal is marked, with the `deferred-keeper-unmarked` warning ([diagnostics](diagnostics.md#deferred-keeper-unmarked)):
the model still analyses and runs, the accept consuming each occurrence rather than keeping it;
re-migrate it, or write the marker on the accept. Both annotations are written through
`$::MigrationMetadata` where a package of the
model shadows the library's name.
