# The SysML ↔ RDF mapping

This page describes which triples a model becomes, and which constructs the mapping does not
represent. For saving and converting as a task, see [guide chapter 7](../guide/07-saving-and-rdf.md).

## Status: experimental

RDF conversion (`sysml -convert ttl`, `%save model.ttl`, the service's `Convert`
to or from `ttl`, and each in reverse) is **experimental** as of 0.1.0, and so is
the [API element form](#the-api-element-form) (`api-json`, `.json`), which is the
same graph written as JSON. Saving
and converting notation (`.sysml`, `.kerml`) is stable; this mapping is not. Each
of the following is a deliberate property of the mapping rather than a defect to
report:

- **What is not mapped is refused, not partly converted**, and the refusal names
  the construct. Every one of the 365 models under `examples/` (committed, training and
  pilot corpora) converts to Turtle, and a second
  conversion of the written-back notation reproduces the Turtle byte for byte for
  all but seven, whose two graphs differ only in the whitespace inside their
  source-text literals — the notation is written from the [source text](#source-text) the
  graph carries. These figures are the
  per-file ratchet in `tests/corpus/roundtrip_test.go`, described
  in [rdf-corpus-roundtrip.md](../project/rdf-corpus-roundtrip.md). See
  [Behavior](#behavior) and [Limitations](#limitations).
- **The vocabulary is frozen, and a graph written by release 0.11.0 or a later
  one still reads.** A term is added and never renamed, removed or given another
  meaning, so a stored `.ttl` or `.json` needs no migration and carries no version
  mark. A graph an older release wrote is refused by the term it states.
  [Vocabulary versions](#vocabulary-versions) states the rule and what holds it.
- **Interoperability is not yet demonstrated**, and the gap is measured rather
  than argued. The `sysml:` vocabulary and the `elmt:` element base match Flexo
  MMS's `Namespaces.kt`. OpenSysML's ids (the part of an IRI after the final
  `:`, for elements and expression nodes alike) match that service's
  `requireValidId` (`[a-zA-Z0-9_-]+`). Every element carries the
  `sysml:elementId` that paged listing and query select use, and ownership is
  written as the memberships and owner references the roots endpoint filters on.
  A collection-valued property is written twice, as the typed triples and as the
  JSON annotation literal that service reads a collection from
  ([Collections](#collections)). A round trip through a running Flexo MMS stack
  delivers every element of the reference fixture and every one of its standard
  properties, the multi-valued ones included; what it loses is the `sysx:`
  properties, since the reader ignores predicates outside `sysml:` and
  `urn:sysmlv2:annotation:json:`. The measurement lives in
  `tools/referee/flexo`, an opt-in gate described in
  `.agents/skills/flexo-interop`, and its committed report records what changes
  as the remaining work lands.

The same stack is also a place a model is read from and pushed to: `-convert`
names a project branch of the configured stack by URL
(`host[:port][/base]/projects/{p}/branches/{b}` of the `FLEXO_SYSMLV2_URL`
endpoint — one naming another endpoint is refused, so a run cannot read one
stack and write another — or `flexo://{p}/{b}`), reads the branch's head commit
through Layer 1's SPARQL
endpoint as the graph this document describes, and converts it as Turtle from
there — `-convert sysml` writes the notation back, `-convert ttl` the
normalized document. Pushed the other way, `-convert ttl -o <branch-url>`
replaces the branch's whole model graph through Layer 1's graph endpoint,
conditional on the branch's etag so a moved head is refused rather than
overwritten. The bearer token is `FLEXO_INTEROP_TOKEN`; the head commit a read
or push stood at is recorded in the sync state, so a later push refuses a
branch another writer moved.

Every surface reports this status where it is used: the command line writes a
`note:` to stderr, `%save` prints one, and `ConvertResponse` carries `experimental`
and `experimental_notice`, which the Python client raises as an
`ExperimentalFeatureWarning`. The wording is a single constant,
`convert.ExperimentalNotice`. `ConvertResponse` also states the status outright as
`stability`, which a client believes ahead of `experimental` and of the formats
([wire contract](wire-contract.md)), so the day this mapping is stable the service says so and
no client has to be told separately.

### What stands between this mapping and a stable one

The label stays until each of the following is true by a run, and this section records where
each stands rather than what is intended.

| Commitment a stable mapping makes | Where it stands |
|---|---|
| The service states the status and every client believes it | Done: `ConvertResponse.stability`, read by all eight maintained clients, with the fallback against an older service tested in each. |
| A graph an earlier release wrote still reads | Gated for one structural model written by 0.11.0, 0.12.1, 0.13.0 and 0.14.1, and for a requirements model and a behavior model written by 0.11.0 and 0.12.1 (`TestPriorReleaseGraphsStillRead`, as written and with the kept source removed). A redefinition 0.13.0 wrote by a short name is gated beside them (`TestPriorReleaseShortNameRedefinitionStillReads`). Measured over the 77 committed examples, the reader reads every graph 0.14.1, 0.13.0, 0.12.1 and 0.11.0 wrote, as Turtle and as API JSON. |
| A graph that carries no `sysx:` property reads back, which is what another tool sends | Not met. Of the 909 corpus files of the interchange read-back gate, 207 read back to the same graph and 120 to a different one; 544 cannot be written without `sysx:`, 37 are refused for their syntax and 1 does not parse ([rdf-corpus-roundtrip.md](../project/rdf-corpus-roundtrip.md)). |
| A stored graph survives a change to the vocabulary | Done, as a rule and a gate: the vocabulary is frozen and read forever from release 0.11.0 on ([Vocabulary versions](#vocabulary-versions)). `TestVocabularyTermsAreFrozen` fails on a term the committed release graphs state that is not on the frozen list, and on a listed term no committed graph states any more; `TestPriorReleaseGraphsStillRead` fails when a covered release's graph stops reading. |
| Another implementation exchanges models through it | Partly measured. A Flexo MMS stack returns every element and standard property of the reference fixture and drops the `sysx:` ones (above); no other reader or writer has been measured. |

What a consumer can rely on today, label notwithstanding: the `sysml:` properties are the
standard metamodel's and are complete enough to carry the model wherever the gate above says
`stable`; every `sysx:` property is private to this project and safe for another tool to
discard, at the cost of the notation's own spelling and of the constructs the read-back gate
refuses; element ids are derived as [Element IRIs](#element-iris) describes; and a
conversion that cannot be done faithfully is refused by name rather than done in part.

## The RDF mapping

### Namespaces

| Prefix  | IRI                                            | Holds |
|---------|------------------------------------------------|-------|
| `sysml:` | `https://www.omg.org/spec/SysML#`             | Metaclasses and metamodel properties |
| `elmt:`  | `urn:sysmlv2:element:`                        | The elements of the converted model |
| `sysx:`  | `urn:opensysml:sysml:`                        | The few properties the metamodel does not define |
| `expr:`  | `urn:opensysml:expr:`                         | The expressions an element's positions hold, see [Expressions](#expressions), and the notes its lines hold, see [Notes](#notes) |
| `json:`  | `urn:sysmlv2:annotation:json:`                | One JSON literal per collection-valued property, see [Collections](#collections) |
| `rdf:`, `xsd:` | the standard RDF and XML Schema namespaces | `rdf:type`, literal datatypes |

The `sysml:` vocabulary and the `elmt:` element base match the ones the
[Flexo MMS SysML v2 service](https://github.com/Open-MBEE/flexo-mms-sysmlv2)
writes into its triplestore (`Namespaces.kt`). That service derives an
element's `@id` from the substring after the final `:`, and `requireValidId`
permits only `[a-zA-Z0-9_-]+`. OpenSysML's encoded element ids satisfy both, and
so do the `expr:` node ids. (A node's id used to contain a `.`, which that service
refused to read; the position is now joined with `_p` and encoded instead.)
The `json:` annotation base is that service's `ANNOTATION_JSON` (`Namespaces.kt`),
the one its reader takes a collection from ([Collections](#collections)). One
mismatch remains: the reader ignores predicates outside `sysml:` and
`urn:sysmlv2:annotation:json:`, so `sysx:` triples do not survive that path. See
[Status](#status-experimental).

OpenSysML's own additions live in a separate `sysx:` namespace so a consumer can
tell them apart from the standard vocabulary and ignore them if it wants only
standard SysML.

### Vocabulary versions

The vocabulary is frozen and read forever. It has no version number, and a graph
carries no version mark, because no later release may make an earlier graph mean
something else:

- **A term is never renamed, removed or given another meaning** once a release has
  written it. That holds for a metaclass, a property, a datatype and a namespace, in
  `sysml:`, `sysx:` and `json:` alike, and for the
  [API element form](#the-api-element-form), which is the same graph written as JSON
  under the same names.
- **A term may be added.** The reader that learns it keeps reading a graph that
  does not state it.
- **The writer may stop stating a term, or state a construct another way.** The
  reader keeps the earlier form: a change to what is written comes with a graph, as
  the earlier release wrote it, committed under `tests/export/testdata/releases/`
  and read by `TestPriorReleaseGraphsStillRead`.
- **A graph written by release 0.11.0 or a later one reads in every later
  release**, to the model it stated when it was written. Where the bundled library has
  grown since, a name the graph resolved then is written so that it still reaches the
  element the graph states, not the one the name would reach today.
- **What is refused stays refused by name.** The freeze does not widen the mapping:
  a construct it does not represent is still refused rather than converted in part
  ([Limitations](#limitations)).

The freeze starts at 0.11.0 because that is the earliest release whose graphs are
measured: its own binary wrote the committed fixtures and the 77 examples the
[status table](#what-stands-between-this-mapping-and-a-stable-one) counts. Two gates
hold the rule. `tests/export/testdata/releases/frozen-terms.txt` lists every term the
committed release graphs state and every term today's writer states for the same
models; `TestVocabularyTermsAreFrozen` fails when a graph states a term the list
lacks, so a rename shows up as a new term, and when a listed term is stated by no
committed graph any more, so a term the writer drops keeps a graph that gates its
reader. The list covers the terms those models reach, not the whole vocabulary; a
change that writes a term for the first time adds it.

A graph a release before 0.11.0 wrote with terms this one no longer reads is outside
the freeze. It is refused
rather than read without what those terms said: the pre-rename namespace
`urn:systemica:sysml:`, and the metadata properties `sysx:prefixMetadata` and
`sysml:annotates` that release 0.4.3 wrote for a `#` prefix and an `about`
target (now a `sysml:MetadataUsage` and `sysml:annotatedElement`, see
[What each element carries](#what-each-element-carries)), and the flags
`sysml:isSnapshot` and `sysml:isTimeslice` that release 0.5.1 wrote for a
portion (now `sysml:portionKind`). The error names the term; re-export the
model from its notation source.

### Element IRIs

An element's IRI is its qualified name, encoded as an id, appended to `elmt:`:

```
package Demo { part def Vehicle; }
```

```turtle
elmt:Demo         a sysml:Package ;
    sysml:qualifiedName "Demo" .
elmt:Demo__Vehicle a sysml:PartDefinition ;
    sysml:qualifiedName "Demo::Vehicle" ;
    sysml:elementId "Demo__Vehicle" ;
    sysml:owner elmt:Demo .
```

Qualified-name segments keep their bare spelling unless a name would read back
as a position — `@` followed by a canonical non-negative integer — or contains
`::` or begins with a literal `'`. Those names use unrestricted-name quotes,
so the named member `P::'@2'` remains distinct from the positional identity
`P::@2`. Names that need no quotes keep their existing IRI spelling.

The address and the qualified name are two properties. A named element whose
owners are all named states `sysml:qualifiedName`, the property the metamodel
derives (KerML §8.3.2.1), in the spelling the derivation gives it: each
segment is the name's `escapedName()` (§8.3.2.1.2), a basic name bare and any
other name in single quotes with its special characters escaped, so a part
named `two words` in `Observatory::Holder` reads
`Observatory::Holder::'two words'` and one named `it's` reads
`Observatory::Holder::'it\'s'`, as the SysML v2 API and the pilot
implementation write them. The address is what the mapping keys the element
by, and it quotes less: `Observatory::Holder::two words`. Where the two
spellings differ the address is stated beside the name as
`sysx:mappingQualifiedName`; where it is not stated, the address is the one
the qualified name spells, which is the qualified name itself for a model of
basic names and is recovered by reading the quotes and escapes otherwise. A
graph stripped of the `sysx:` vocabulary therefore still reads back.

```turtle
el:Observatory__Holder__two_20words a sysml:PartUsage ;
    sysml:declaredName "two words" ;
    sysml:qualifiedName "Observatory::Holder::'two words'" ;
    sysx:mappingQualifiedName "Observatory::Holder::two words" .
```

An unnamed element, or any element owned under one, has no qualified name in
the metamodel — the derivation needs a name and an owning namespace that has a
qualified name — so its address, with a positional segment (`P::@2`,
`P::@2::x`), is stated as `sysx:positionalName` instead, and
`sysml:qualifiedName` is absent, as the pilot implementation's API leaves it
null. The IRI encodes the address in every case, and a reader of this mapping
takes the address from `sysx:mappingQualifiedName`, from `sysml:qualifiedName`
or from `sysx:positionalName`, in that order. For example, `P::'@2'` encodes as
`P___27_402_27`. Inside the quotes of an address, `\` and `'` are
backslash-escaped.

The encoding (`rdf.EncodeElementID`) works over the UTF-8 bytes of the
address, with `_` as the escape character:

- the `::` separator becomes `__`
- a byte in `[A-Za-z0-9-]` stands for itself
- every other byte — a literal `_` included — becomes `_` plus two lowercase
  hex digits: `A_B::C` → `A_5fB__C`, `A::B_C` → `A__B_5fC`,
  `Importer::@0` → `Importer___400`, `Vehicle Mass` → `Vehicle_20Mass`

The id therefore always matches `[A-Za-z0-9_-]+`, distinct addresses
never collide, and `rdf.DecodeElementID` reverses the encoding exactly. The
IRI is **deterministic**: converting the same model twice yields the same
IRIs, and re-converting after an edit leaves the untouched elements at the same
addresses. The id is an address, not the copy of record for the name. The
address is carried by the predicates above, which is where reading a graph back
takes it from.

### Element identity

The encoded qualified name is only the **derived** id, the one an element gets
when nothing declares one. An `@IdentityMetadata::ElementId` annotation
declares the id explicitly, and then the element's IRI and `sysml:elementId`
carry the declared id instead, so a rename keeps the subject:

```
package Demo {
    @IdentityMetadata::ProjectRef { projectId = "proj-1"; }
    part def Vehicle {
        @IdentityMetadata::ElementId { id = "8f3a41d0"; }
    }
}
```

```turtle
elmt:8f3a41d0 a sysml:PartDefinition ;
    sysml:qualifiedName "Demo::Vehicle" ;
    sysml:elementId "8f3a41d0" ;
    sysx:declaredId "true"^^xsd:boolean .
```

The identity annotations are **consumed into identity** rather than exported as
metadata content, exactly as names are consumed into IRIs. `sysx:declaredId`
records that the id came from an annotation. That fact cannot be recovered from
the value itself, since a declared id may happen to equal the encoding of the
current qualified name, and dropping it would turn the next rename into a delete
plus a create. A membership's id derives from its member's effective id
(`8f3a41d0_om`), and an expression node's from its owner's, so both inherit the
id's stability.

A `@IdentityMetadata::ProjectRef` annotation on a scope root is written as
provenance triples on that root: `sysx:projectId`, `sysx:branch`, `sysx:org`.

#### Normative library identity

A named element of the KerML or SysML standard library has a third kind of id,
sitting between declared and derived: the **normative** id the OMG
specifications fix for it, which the pilot implementation and every conforming
API server carry. Converting a bundled library file (or a model that owns a
copy of one) writes that id, so `ScalarValues::Real` is the same subject here as
it is in the pilot's `sysml.library.xmi`:

```turtle
<urn:sysmlv2:element:40bb440c-5036-58e1-8675-5afccb8b8f1d> a sysml:LibraryPackage ;
    sysml:qualifiedName "ScalarValues" ;
    sysml:elementId "40bb440c-5036-58e1-8675-5afccb8b8f1d" ;
    sysml:isStandard "true"^^xsd:boolean ;
    sysml:ownedMembership elmt:ab72a695-5fe9-58a3-9d48-9e9a8711862d .
<urn:sysmlv2:element:14c0aa22-5489-59b5-b438-ded26e83ba31> a sysml:DataType ;
    sysml:qualifiedName "ScalarValues::Real" ;
    sysml:elementId "14c0aa22-5489-59b5-b438-ded26e83ba31" ;
    sysml:owningMembership elmt:ab72a695-5fe9-58a3-9d48-9e9a8711862d .
```

(A local name that starts with a digit is written as a full IRI rather than an
`elmt:` prefixed name, so a UUID reads either way depending on its first hex
digit.)

Derived ids are spelled this way by default because the qualified name they
encode lets a consumer address an element without resolving the graph. Passing
`-id uuid` to `-convert ttl` or `-convert api-json` mints name-based uuids
instead, as the library convention does: each root package gets
`uuid5(URL namespace, prefix + name)` with `https://www.omg.org/spec/SysML/` as
the prefix, and every subject the encoder derives under it gets
`uuid5(package id, the id it would carry by default)` — so an owning
membership's is `uuid5(package id, member id + "_om")` and an expression
node's composes its owner's derived id the way the encoded positions do. Ids a
declaration fixes (an `@ElementId` annotation, a library element's normative
UUID) are never re-derived; `sysml:elementId` literals carry whichever form the
subject carries, and the api-json reader classifies a node's namespace from the
membership that owns it, so either form reads back to the same notation.

The id is a version-5 UUID (`internal/semantic/identity`): the library
package's is `uuid5(URL namespace, prefix + name)` with the prefix
`https://www.omg.org/spec/KerML/` for the kernel libraries and
`https://www.omg.org/spec/SysML/` for the systems and domain libraries; a named
member's is `uuid5(package id, qualified name)` and its owning membership's is
`uuid5(package id, qualified name + "/owningMembership")`, both with the names
quoted the way the pilot quotes them. Which bundled files are which library
follows the stdlib tiers (`symbols.LibraryTier`), so a file OpenSysML adds under
`internal/workspace/libs/stdlib` that is not part of either specification keeps
derived ids. So does an unnamed, aliased or shadowed library element: nothing
is guessed.

A normative id is not a declared one. `sysx:declaredId` is not written for it,
and reading the graph back leaves it implied — no `@ElementId` annotation —
because the notation that comes back is a version of the bundled library file
(see below) and derives the same id again on its own. Notation the encoder does
not read as the library — a graph whose roots are not a library document's, or
whose source text is stale for some element — cannot imply the id, so the
reader writes it as an `@IdentityMetadata::ElementId` annotation instead and
the id survives a further hop through notation as a declared one. The reader
recognises a normative id only on the subject whose address is the
library element's (its effective name, which is also the name the writer gives
a member named by its naming feature); a user element that happens to carry a
library UUID without `sysx:declaredId` keeps it as a declared id, as any other
foreign id. An explicit `@IdentityMetadata::ElementId` stating a different id
still wins over the normative id when a library element carries one; an
annotation restating the norm's own id declares nothing, so the id stays
normative and `sysx:declaredId` is not written.

**OpenSysML's own libraries have fixed ids too.** The bundled extension
libraries (`OpenSysML Libraries/`: `DocumentQueries`, `MOSA`, `OOSEM`, …) are
not normative — no specification fixes ids for them — so this implementation
fixes them the same way, deterministic and the same on every run: a library
package's id is `uuid5(URL name space,
"https://github.com/Open-MBEE/OpenSysML-Extensions-Library/" + package name)`,
and every named element under it is `uuid5(package id, escaped qualified name)`,
as a normative id is under the OMG specification URL. A reference into one (an
`#consensusStandard` metadata usage, a `redefines caption`) therefore links by
id — `elmt:<uuid>` in Turtle, `{"@id": …}` in the element form — with the element
named by a library stub as below, instead of carrying the name as text. These
are **extension** ids, not normative ones: hover says `(extension, OpenSysML)`,
and they are not the ids the OMG pilot mints when it loads the same files as a
library directory (it hashes any library under the SysML specification URL), so
no specification makes two tools agree on them; only the derivation above is fixed.

**A converted model names the library elements it references.** A normative
id is a hash of a name, and cannot be turned back into one. So for each standard
library element the output references, the writer states the element under its
normative id, marked `sysml:isLibraryElement true` (KerML
`Element::isLibraryElement`, `Element_isLibraryElement` in the ontology), with:
- its `rdf:type` (`LibraryPackage` for a library package);
- `sysml:elementId`, `sysml:qualifiedName` and `sysml:declaredName`.

Nothing else is written about it: its owner, members and relationships stay in
the library, and the library itself is not exported. A library membership the
output references (the `importedMembership` of `import ScalarValues::Real;`) is
stated as a `sysml:OwningMembership` with its `sysml:memberElement`, marked the
same way.

The same naming covers the library members a type of the document inherits —
which the element form's completed `inheritedMembership`, `feature` and kindred
lists reference (§ Derived properties) — whether or not the model text names
them: each named member as above, under the membership it is owned by
(`sysml:FeatureMembership` for a feature); each unnamed one (a documentation
comment, an invariant, an unnamed connector) by `rdf:type`, `sysml:elementId`
and `sysx:libraryPath`, the positional path `Owner::qualifiedName/Metaclass[i]`
(`i` counting the owner's preceding owned elements of that metaclass, the form
the pilot's bridge keys unnamed elements by) that stands in for the qualified
name it lacks. The id of an unnamed member is this implementation's: a
version-5 UUID of that path under its owner's normative id
(`identity.AnonymousMemberOf`), since the standard publishes no rule for them.
The reader of the element form restates these from the ids its completed
properties reference and, in the compact form, from every `libraryReferences`
entry, each typed as the entry states; a member the model's own statements
reference resolves by its normative id, as before. A stub the encoder adds for
an inherited member states the metaclass the semantic model classifies it by
(a KerML `feature` as `sysml:Feature`); the stub of a member the model text
references directly keeps stating its declaration's, as it did.

Such an element has no owner in the graph, and the document's root namespace
does not take it (`LibraryReference`). The graph form — Turtle — keeps these
names. The API element form does not carry them: there an ownerless element is
a root of the model (the OMG API JSON shape, whose writer never emits library
elements), so a conformant reader would declare `datatype Real;` anew. A
library element the element form references is a bare `{"@id": …}` of its
normative id, which the reader resolves against the bundled library.

For clients that need to display those names without bundling the library,
`ConvertResponse.library_references` carries a separate table of `id`, `qualified_name`
and `type` (metaclass), advertised as `convert_library_references`. The
[compact API JSON document](api-json-compact.md) carries the same information in the
optional top-level `libraryReferences` table, with literal `@id`, `qualifiedName` (or
`libraryPath`, for an unnamed member) and `@type` keys. Only library elements referenced by the written output are included,
sorted by ID; no library declarations are added to the default element array.

The CLI writes that table as a JSON side file, without changing the model output:

```sh
sysml model.sysml -convert api-json -o model.json -library-references library-names.json
```

`-include-library-stubs` (or `ConvertRequest.include_library_stubs`, advertised as
`convert_library_stubs`) is a default-off compatibility option for legacy clients.
It restores the ownerless library stubs written before 0.11.0, with `@id`, `@type`,
`declaredName`, `elementId`, `isLibraryElement: true` and `qualifiedName`.
An OMG API reader treats these as roots, so prefer the separate table for new clients.

A library element whose id the bundled standard library does not have — the stub an older
element-form document names it by — keeps its stub without the option, in the default form and
with `-interchange` alike, unless the document's names go to a library-reference table
(`-library-references`, or the compact form's own): the stated `qualifiedName` is all a reader
can resolve it by, or refuse it for.
A stub stated with several `rdf:type`s is written with the most specific of them, as the notation
reader takes it, and refused where none specializes all the others.

An element of the array carries its owned structure. The seven derived lists that repeat a
Namespace's or Type's inherited and imported members — `membership`, `member`,
`inheritedMembership`, `importedMembership`, `featureMembership`, `feature` and
`inheritedFeature` — are written
only with `-inherited-members` (or `ConvertRequest.inherited_members`, advertised as
`convert_inherited_members`): they follow from `ownedMembership`, the specializations and the
imports, and repeating them on every element is most of a large model's document. A type annotated
with semantic metadata inherits through the `baseType` it implicitly specializes (SysML v2
§7.27.3) in these lists, though no specialization element is written for it. Element ids
and every other property are the same with or without them. The library members a model only
inherits are referenced by those lists alone, so without them the library-reference table and
a graph read back from the document name only the library elements the owned structure
references, and `-include-library-stubs` writes a stub for those alone.
Both CLI options require `-convert api-json` (or its `json` alias); the side file must
not name an input or the output, including through a symlink or hard link.
For a graph source, the table can name only references whose library metadata the graph carries.

Reading a graph back, such an element is a reference into the bundled library,
not a declaration, and it is not written. A qualified name other than the one
the library gives its id is refused rather than trusted. If the id is not in
the catalog, the reader tries the stated qualified name; without one, it uses
the stated declared name and an owner chain the graph itself states. A match
must have a compatible metaclass. A fallback match is written by its bundled
identity and reports a warning with both ids and the name used; an unmatched
stub is refused with its id and stated name. A `library package` that owns
content in the document is a declaration, even when it states
`sysml:isLibraryElement true`, and is written as notation rather than treated
as a reference stub. Repository sync never creates, changes or deletes one.

**What is a version of a library file.** A document is a version of a bundled
library file when every one of its roots is a top-level package that file
declares, under the same qualified name, and all of one file. On the graph side
the root must carry the package's normative id; in notation, where an
unannotated package can state no id, the root must either state the normative id
in an `@ElementId` annotation or be declared as the library declares it
(`standard library package Occurrences`, `library package …`), and the document
must be in the file's language: the text of `ScalarValues.kerml` under a `.sysml`
name was parsed as SysML, so it is the user's file. Both sides apply
the one test, `identity.Catalog.DocumentRootedAt` in
`internal/semantic/identity/library_version.go` (`libraryDocument` for graph roots,
`documentLibrary` for parsed roots in `internal/translate/export/library_names.go`
feed it). It is not a test of names, file names or UUIDs alone:
`package Actions { part def X; }` is a user package with encoded ids (`Actions`,
`Actions__X`) and none of the library's members, a user element carrying a
catalogued UUID under another qualified name keeps that id as declared, and a
graph rooted at a nested library element (`ScalarValues::Real`) is not the
document, even under its normative id.

Such a version is analyzed *in the bundled file's place*, whatever its bytes: the
encoder takes the bundled document out of the library index and indexes the
version where it stood, so the version's own declarations are what its names
resolve to (`portionOfLife subsets portionOf` in a respaced copy of
`Occurrences.kerml` reaches the copy's `portionOf`, not the bundled package
beside it), its elements carry their normative element ids and normative
owning-membership ids, and no `sysx:declaredId` is written for them. The reader
does the same with a graph whose roots are a library file's: it writes the
notation back in that file's grammar (KerML for a `.kerml` library) when the
roots record none, and with the graph's own declarations standing in for the
bundled ones when a name is checked to reach the element the graph links. That
is what lets a chain reach a feature the library only implies —
`aState.aTransition.accepter.acceptedMessage` in `Actions.sysml` reads
`accepter` off the `TransitionAction` every transition inherits — and lets a
KerML library read back without its source text at all. The target still has to
be the graph's exact element; a spelling that reaches anything else is refused
as before. Together these make the source-free round trip of every bundled
library file exact from the first hop: the Turtle of the rebuilt notation equals
the Turtle it was rebuilt from, source text aside, and the rebuilt notation
states no `@ElementId` (`library_graph_test.go:TestLibraryFilesComeBackFromTheGraphAlone`).

The editor workspace applies the same recognition. A version of a library file
open in a workspace (or on its disk) stands in for the bundled file: the
workspace takes the bundled document out of its library index and indexes the
version where it stood, so names resolve to the version's declarations, its
elements carry their normative ids — hover states `(normative, KerML)` as on the
bundled file — and the language server offers no minting action on them
(`internal/frontend/lsp/identity_test.go:TestWorkspaceCopyOfLibraryFileIsTheLibrary`).
Editing a root so it no longer qualifies (renaming the package, dropping its
`library` keyword, stating a foreign id) makes the document the user's again and
puts the bundled file back; closing a version whose on-disk text is the user's
does the same (`internal/workspace/model/library_version_test.go`).

A document holding **more than one project scope** qualifies each element's IRI
with its scope's provenance (`elmt:<encoded-org>.<encoded-project>:<id>`), so an
id repeated across scopes stays two subjects; two scopes whose elements would
still land on one IRI are refused rather than silently merged.

Reading a graph back keys the subjects on `sysml:elementId`; the qualified
name is a mutable label. A graph without `sysml:elementId` (from before the
property existed, or from another tool) falls back to the encoding of its
qualified name, which is what its IRIs carry. The notation writer re-materializes an
`@ElementId` annotation wherever the graph marks `sysx:declaredId` true **or**
the id differs from the encoding of the qualified name, and one `@ProjectRef`
per root carrying provenance. `sysx:declaredIdAbout` records that the
annotation was an `about`-form one, stated away from the element, whether or
not the element has a body. A member whose id was declared so is written back
so: its annotation is written beside it, at the head of the body it is a
member of (`metadata : IdentityMetadata::ElementId about n { id = "…"; }`), not
in its own body, so one declared without a body (`sysx:hasBody` false) keeps
none. That holds for a state's `entry`, `do` or `exit` action, a named
transition's own id and an unnamed redefinition, which `about` says by the
name it inherits, as for any other member; a named transition's
effect is said by the transition's name (`about t::e`), and of members
sharing a name only the first is said `about`, which names it alone: a later
one keeps its id in a body of its own, or is refused where it has none. Where
`sysx:declaredIdAbout` is absent, as in a graph written before the property
existed or for an id minted since, the annotation is written in the element's
body. Subjects are classified by their `rdf:type`,
never by parsing the id — a declared id may legitimately end in `_om` or embed
`_p` without being a membership or expression node. A subject stating several
classes is read as the one that is a subclass of all the others in the SysML
ontology (`sysml:OwningMembership, sysml:ResultExpressionMembership` is a
`ResultExpressionMembership`; `sysml:ActionDefinition, sysml:Function,
sysml:CalculationDefinition` a `CalculationDefinition`, in whichever order the
triples come); a set of classes with no such member is refused, naming the subject.

### What each element carries

- `rdf:type` — the SysML metaclass (`sysml:PartUsage`, `sysml:ActionDefinition`, …).
  Every definition and usage keyword the parser accepts has a metaclass; the
  tables in `internal/translate/export/kinds.go` are the source of truth, and the
  reverse direction is derived from them so the two cannot disagree. Every
  metaclass written is one the metamodel declares **concrete** (checked against
  the abstract classes of the pilot's `SysML.ecore` and `kerml.ecore`:
  `ConnectorAsUsage`, `ControlNode`, `Element`, `Expose`, `Import`,
  `InstantiationExpression`, `LoopActionUsage`, `Relationship`), since the
  SysML v2 API never returns an abstract one. So an import is a
  `sysml:NamespaceImport` (`import P::*`, `P::**`) or a `sysml:MembershipImport`
  (`import P::M`, `P::M::**`), a view's `expose` likewise a
  `sysml:NamespaceExpose` or a `sysml:MembershipExpose`, and a KerML
  `connector` is a `sysml:Connector`. Reading, the abstract `sysml:Import`
  earlier releases wrote is still accepted, told apart by its
  `sysx:isNamespaceImport` and `sysx:isExpose` flags or its imported property,
  as is `sysml:ConnectorAsUsage`; all are written back as the concrete class on
  the next hop.
- `sysml:declaredName`, `sysml:declaredShortName`, `sysml:qualifiedName` —
  on a requirement's `subject`, `assume constraint` and `require constraint`
  members as on any usage, so `subject <s> x : T;` comes back with its short name
- `sysml:name` — on a member named by its naming feature rather than by a
  declaration (KerML `Feature::effectiveName`): `part :>> engine;`,
  `perform a;`, `exhibit s;`, `include uc;`, `frame c;`, `require r;`,
  `assume r;`, a variant reference and a view's `render tree;` (SysML v2
  `RenderingUsage::namingFeature`) carry the name they answer to as
  `sysml:name` with no `sysml:declaredName`, and their `sysml:qualifiedName`
  uses it (`Views::V::tree`), as the symbol table and the SysML v2 API name
  them. A declared name is not restated as `sysml:name`
- `sysml:elementId` — the id the element's own IRI ends in, which is what the
  SysML v2 API addresses it by. Every element carries one, including the
  memberships below and the expression nodes of
  [Expressions](#expressions)
- Ownership, described under [Ownership](#ownership): `sysml:owner`, plus
  `sysml:owningMembership` and `sysml:owningRelationship`, or
  `sysml:owningRelatedElement` for an element a relationship owns
- `sysml:owningNamespace` — the containing namespace (absent on a root and on
  an element a relationship owns, whose owner is no namespace), kept alongside
  `sysml:owner` as the compact spelling earlier releases wrote
- `sysml:visibility`, `sysml:direction`
- `sysml:isUnique` `false` for `nonunique` (`Feature::isUnique`, true when
  absent), the one flag written false. The `sysml:isNonunique` earlier releases
  wrote, which the 20250201 metamodel no longer declares, still reads.
- `sysml:isComposite`, stated `true` or `false` on every feature and usage
  (`Feature::isComposite` is authored, not derived, so the OMG API JSON shape
  always carries it). A KerML feature is composite by its `composite` or
  `portion` prefix. A SysML usage is composite by what it is unless `ref`
  (`Usage::isReference` is derived as its negation, SysML.xtext
  `BasicUsagePrefix`): one of a compositional kind — not an attribute, a
  reference usage, an event occurrence, a `perform`, `exhibit` or `include`, a
  binding or succession written as a usage — with no direction, not an `end`,
  featured by a type that is not an attribute (a usage declared directly in a
  package, or a variant of a variation definition, has no featuring type), and
  a port only within a port definition or usage. Reading back, a usage stated
  non-composite where its kind is composite is written `ref`; an older graph
  stating no `isComposite` reads as before.
- Feature flags, written only when true in the graph, so an absent flag reads
  as false: `isAbstract`, `isVariation`, `isVariant`, `isReference`,
  `isDerived`, `isOrdered`, `isEnd`, `isConstant`, `isIndividual`, `isPortion`,
  `isConjugated`, `isAll`, `isAccept`, `isResult`, and `isEvent` for an `event`
  modifier on a usage whose metaclass is not itself `sysml:EventOccurrenceUsage`.
  The [API element form](#the-api-element-form) states every non-derived
  boolean of the metaclass, `true` or `false`, as the OMG API JSON shape does.
  `sysml:EnumerationDefinition` has no `abstract` or `variation` prefix, so
  neither flag adds a keyword to its declaration.
  A flag the two grammars spell differently is written back in the grammar of
  its root (`sysx:sourceLanguage`): `isConstant` as KerML's `const` or SysML's
  `constant`; `isPortion` as KerML's `portion`, in place of `composite` (a
  portion is composite, so `isPortion` without `isComposite` is refused), and
  on a SysML root as nothing of its own — there it is the fact `snapshot` or
  `timeslice` states (`OccurrenceUsage::portionKind` implies it), so it is
  written back by the portion kind and refused without one, SysML having no
  `portion` prefix and `composite` dropping the fact. The other flags are
  spelled alike in both grammars. `isIndividual` is written for a definition as
  for a usage (`OccurrenceDefinition::isIndividual`, SysML v2 §8.3.9.11): an
  `individual part def`, `individual item def`, `individual occurrence def`, …
  carries it and reads back with its `individual` modifier, and so does an
  `individual def`, whose kind keyword states the fact and is written back
  alone rather than doubled as a modifier. An `individual def` is typed
  `sysml:OccurrenceDefinition` and an `individual` usage `sysml:OccurrenceUsage`
  (SysML.xtext `IndividualDefinition returns SysML::OccurrenceDefinition`,
  `IndividualUsage returns SysML::OccurrenceUsage`): the metamodel declares no
  individual class, and the flag alone states the fact. A graph typed
  `sysml:IndividualDefinition` or `sysml:IndividualUsage` — the shape earlier
  releases wrote — still reads back as `individual def` / `individual`, and is
  written standardly on its next hop
- `sysml:portionKind`, `"snapshot"` or `"timeslice"`, for a usage declared as a
  portion (`snapshot :>> start`, `timeslice occurrence t`); the two are the
  metamodel's `OccurrenceUsage::portionKind`, so no flag spells them. Such a
  usage also carries `sysml:isPortion`, the fact its kind implies; a graph
  stating the kind alone reads back by its kind, and gains the flag when
  re-exported. Only an occurrence usage states either: `snapshot attribute stamp;` is an
  `AttributeUsage`, which has no `portionKind`, so its graph carries neither
  and it is rebuilt as `attribute stamp;` where no source text remains
- Declaration-head relationships, as element IRIs where the target resolves
  to an element with an identity — by name resolution, so a name reached through
  an import, an alias, an inherited member or a nested package qualification
  links to the same element its fully qualified spelling does, and a standard
  library element is linked by its [normative id](#normative-library-identity)
  (`attribute mass : MassValue` links
  `<urn:sysmlv2:element:9cd0e404-efee-50e5-a59b-681065bd188c>`, whether or not
  the library is in the graph) — and as plain literals only where the name
  resolves to nothing the model declares: `sysml:type`
  (the `:` clause), `specializes`, `subsets`, `redefines`, `references`,
  `crosses`, `disjointFrom`, `intersects`, `inverseOf`, `unions`, `chains`,
  `via`, `subject`, `annotatedElement` for an `about` clause, and
  what an import names: `importedNamespace` on a `NamespaceImport`, and on a
  `MembershipImport` `importedMembership`, which links the imported element's
  **owning membership** (the metamodel's range), a library member's by its
  normative membership id; an import written through an alias imports the
  alias Membership itself, the model's or a library's (KerML 8.2.3.4.2). The same rule links a succession's `sourceFeature` (an implied `first
  start then a` names the `start` the owner inherits from `Actions::Action`),
  a feature chain's `targetFeature`, a feature reference's `referent` and an
  invocation's `function`. A dotted name reaches these from the notation in one
  form only: the parser spells `q.p.f(1)` as an invocation whose receiver is the
  chain `q.p`, and the conversion writes it as KerML 8.2.5.8.3 does
  (`InstantiatedTypeMember` → `OwnedFeatureChainMember`) — an `OwningMembership`
  at the `function` slot owning a chain `Feature` with one `FeatureChaining` per
  link (`q`, `p`, `f`), the instantiated type; `sysml:function` is the
  `Function` typing the final link (`Expression::function`, KerML 8.3.4.7.3) —
  `f`'s calc def, or the library `Calculations::Calculation` an untyped calc
  usage implies — omitted only when that link does not resolve; the arguments
  alone as `in` parameters, no `operand` — and the reflective read owns the same
  Feature,
  chainings and ids. `p.a.b` is one `FeatureChainExpression` applied to `p`,
  whose `targetFeature` is a chain Feature of `a` and `b` it owns the same way
  (KerML 8.2.5.8.2); `p.a` targets `a` through a plain `Membership`, and
  `(p.a).b` is a chain expression applied to a chain expression
  (`TestDottedExpressionNamesOwnAChainFeature`). A
  receiver that is not a pure chain of names (`(a + b).f(1)`, `x[1].f()`) keeps
  its `operand` form. A literal carries the name itself,
  without the quotes an unrestricted name is written with; a target that is an
  expression rather than a name (a feature chain, say) is carried as the text it
  was written as, typed `sysx:Expression` to tell the two apart. These
  properties are written in one canonical order whatever order the clauses were
  spelled in — `type`, `specializes`, `subsets`, `redefines`, `references`,
  `crosses`, `disjointFrom`, `intersects`, `differences`, `inverseOf`, `unions`,
  `chains`, `via`, `annotatedElement`, `subject`, `featuringType`
  (`internal/translate/export/kinds.go` `relationshipOrder`, the same order the
  clauses are written back in) — with the targets of one property in the order
  they were written; so `attribute :>> num : Real;` and `attribute : Real
  redefines num;` give byte-identical Turtle, and a `.ttl` kept under version
  control does not churn with the spelling of a head. Reading a graph
  back, a literal that is neither — a number, a boolean, a language-tagged
  string, an empty or broken qualified name — is refused rather than written
  into the notation as it stands. A feature
  chain's `sysml:targetFeature` links the member the chain reaches in its
  operand's type, a redefinition the general's feature; written back, each is
  spelled by its own name where that reaches one feature among the operand's
  or the owner's generals, else qualified. A transition or `then` end in a
  state machine links the vertex it names anywhere in the machine, in a nested
  state or a sibling region; a loop's `while` or `until` condition links the
  actions the loop body declares. A body expression's parameter, a `for` loop's
  variable and a trigger's parameter are no elements of the graph: a reference
  to one stays its name, even where it shadows a feature of the same name.
  Reading a graph back, a link and a legacy literal spell the same reference:
  a literal is the name as written; an IRI of this graph is spelled by the
  shortest name that resolves to that element from where it is written, and a
  library IRI by the library element's shortest visible name (`Real` under
  `import ScalarValues::*`, else `ScalarValues::Real`) — so a short name
  (`#moe`) comes back as the element's name (`#MeasureOfEffectiveness`) once
  the source text is gone.
- A KerML relationship written keyword-first as a member of its own
  (`specialization Gen subtype A specializes B;`, `subset f subsets g;`,
  `inverse f of g;`, `featuring of f by T;`, `disjoint A from B;`) is an element
  typed by its metaclass, and its two ends are two properties whose order the
  metamodel fixes: `sysml:Specialization` with `specific` and `general`;
  `sysml:FeatureTyping` with `typedFeature` and `type`; `sysml:Subsetting` with
  `subsettingFeature` and `subsettedFeature`; `sysml:Redefinition` with
  `redefiningFeature` and `redefinedFeature`; `sysml:Conjugation` with
  `conjugatedType` and `originalType`; `sysml:FeatureInverting` with
  `invertingFeature` and `featureInverted`; `sysml:TypeFeaturing` with
  `featureOfType` and `featuringType`; `sysml:Disjoining` with `typeDisjoined`
  and `disjoiningType`. Each end is a link or a literal by the rule above, so a
  feature chain (`disjoint earlier.successors from later.predecessors;`) is
  carried as `sysx:Expression` text. `sysx:declaredKeyword` keeps the keyword
  the member was written with (`subtype` against `subclassifier`) and
  `sysx:declaredPrefix` the `specialization`, `inverting` or `disjoining` that
  introduces its name; the notation is written back from the two ends, so
  swapping them in the graph swaps them in the notation. This is distinct from
  the clause of a declaration (`class C specializes A disjoint from B;`), which
  is a property of `C` (`sysml:specializes`, `sysml:disjointFrom`) beside the
  relationship element `C` owns for it (`<C>_sc0`, `<C>_dj0`).
- `sysml:lowerBound`, `sysml:upperBound` — multiplicity, as expression nodes
  ([Expressions](#expressions))
- `sysml:value` — a feature's value, as an expression node, with
  `sysml:isDefault` and `sysml:isInitial` stating the `default` and `:=` of the
  operator it was written with (so `default = 1` does not come back as the
  binding `= 1`, which a redefinition may not override)
- `sysml:aliasedElement`, `sysml:client`, `sysml:supplier`, `sysml:body`,
  `sysml:language`, `sysml:locale`, `sysml:annotatedElement`
- A comment's or documentation's `sysml:body` is its `Comment::body`, the text
  KerML §8.2.3.3.2's body processing leaves — white space at either end kept — and
  a graph without source text writes it back as a comment that processes to the
  same string. A body holding `*/`, which no regular comment can state, or a
  carriage return is refused rather than written as something else. A `/* */`
  comment written where a member may appear — before a member, at the close of
  a body or at either end of a file — is a `sysml:Comment` with neither name nor
  `about`, owned by the namespace it is written in, as `comment /* */` is; one
  inside a declaration or an expression is trivia, not an element. A line note
  (`// ...`) is not an element, so it reaches the graph only in `sysx:sourceText`.
- A metadata annotation — `@Safety;`, `@Safety { level = 2; }`, `metadata m :
  Safety about a, b;` or the prefix `#Safety part def P;` — is a
  `sysml:MetadataUsage` owned by the element it is written in or ahead of,
  through an `OwningMembership` (never a `FeatureMembership`: the annotation is
  not a feature of what it annotates), a `subject` membership's included. A
  `dependency`'s prefix (`#Safety dependency a to b;`) is the one exception, as
  the grammar makes it (SysML-textual-bnf Dependency, PrefixMetadataAnnotation):
  the dependency owns a `sysml:Annotation` whose `sysml:annotatingElement` is the
  metadata usage and `sysml:annotatedElement` the dependency. It carries
  `sysml:type` for its metadata definition, one `sysml:annotatedElement` per
  `about` target, `sysx:hasBody`,
  and `sysx:declaredKeyword` `"@"` or `"#"` for the sigil it was written with
  (`metadata` is the absence of both). The body's members are its owned members
  like any other body's: a value binding (`level = 2;`) is a `sysml:ReferenceUsage`
  carrying `sysml:value` and no `sysml:declaredName`, owning one
  `sysml:redefines`/Redefinition of the metadata definition's feature — a
  `MetadataBodyUsage`'s name is the redefinition's target, not a declared name
  (SysML.xtext) — and flagged `sysx:isRedefinitionImplicit` so the bare form
  reads back; a name resolving to no feature of the metadata type keeps its
  `sysml:declaredName` and owns no redefinition, a stated redefinition
  (`:>> level = 3;`) carries `sysml:redefines`, a nested feature keeps its
  own kind, and `sysx:memberIndex`
  orders them. A `#` prefix is an owned member of the declaration it prefixes,
  indexed after the body's members so their indices are the same with or without
  it, and is written back at the head of that declaration rather than in its body,
  in the grammar's position: ahead of the kind keyword and of `assert`/`perform`
  (`#Safety assert not constraint c;`), after `subject`, `actor`, `stakeholder`,
  `objective`, `variant`, `assume`, `require` and `var` (`assume #Safety constraint c;`).
- The cross feature an end declares ahead of its kind keyword —
  `end [0..*] item x : A;`, `end x1 [1] typed by Sub1 item y : B;` — is a
  `sysml:Feature` (in SysML, a `sysml:ReferenceUsage`) owned by the end through
  an `OwningMembership`, indexed after the end's body members and prefix
  annotations, carrying its name, its `sysml:lowerBound`/`sysml:upperBound` and
  its specializations. Its bounds are never the end's:
  `end [0..*] item x : A[1];` states `[0..*]` on the cross feature and `[1]` on
  the end, and the decoder writes each back where it was declared. The head has
  no place for the cross feature's own body, so an id the cross feature must
  declare is written back as an `about` annotation in the end's body
  (`end x1 [1] item y : B { metadata : IdentityMetadata::ElementId about x1 { id = "…"; } }`),
  the one place the grammar offers, naming the cross feature by its name or,
  failing that, its short name; a graph that gives the cross feature a body of
  its own or members, or an id but no name to say, is reported as unsupported,
  naming it.

The `sysx:` properties:

| Property | Why it exists |
|----------|---------------|
| `sysx:positionalName` | The address of an element the metamodel derives no `qualifiedName` for: an unnamed element, or one owned under an unnamed element, is named by its position among its owner's members (`P::@2`, `P::@2::x`), and that address is what its IRI encodes. Stating it under `sysml:qualifiedName` would assert a qualified name the metamodel leaves null. |
| `sysx:mappingQualifiedName` | The address of a named element whose `sysml:qualifiedName` spells it differently. The metamodel's qualified name quotes every name that is not a basic name (`P::'two words'`, KerML §8.3.2.1.2), while the address this mapping encodes an IRI from and resolves references by quotes only a name that would otherwise read as a position or as several segments (`P::two words`). Stating the address under `sysml:qualifiedName` would assert a qualified name the metamodel does not derive. Absent where the qualified name already reads as the address. |
| `sysx:memberIndex` | Declaration order. The notation is sensitive to the order of members; an RDF graph is an unordered set, so the index is what lets a conversion back to notation reproduce the original sequence. |
| `sysx:hasBody` | Distinguishes `part def A;` from `part def A { }`, which are different source and would otherwise convert back identically. Also marks an expression body node, so `{}` rebuilds from structure. |
| `sysx:sourceText`, `sysx:sourceTail` | The element's lines as written, comments and blank lines included, which a conversion back to notation prefers while they still state what the graph states. An element with members carries the lines ahead of them as its text and those after them as its tail. See [Source text](#source-text). |
| `sysx:sourceDocument` | On each root element of a model converted from several documents, the name of the document it was written in, since one graph no longer keeps the documents apart |
| `sysx:sourceLine`, `sysx:sourceColumn`, `sysx:sourceEndLine`, `sysx:sourceEndColumn` | Where each declared element is written in its document: 1-based lines and columns (columns count bytes), the end exclusive, as a diagnostic's span gives them, trailing whitespace excluded. Layout like `sysx:sourceText`: reading the graph ignores them, and an element sharing a line with its owner, which has no `sysx:sourceText` of its own, still has them |
| `sysx:note` | The notes an element's own lines hold — `//` and `//* */` notes, and `/* */` comments where the grammar admits no `Comment` element — each a `sysx:Note` node addressed by position (`expr:P__x_pnote0`) carrying `sysx:noteText` as written, `sysx:noteToken` (the element's code tokens ahead of it) or `sysx:noteTrailing` (none follows it), `sysx:noteOwnLine` and, in the tail closing a body, `sysx:noteTail`; see [Notes](#notes). Layout, like the source text: a conversion back to notation puts each after the token it followed when the element is rebuilt. |
| `sysx:sourceLanguage` | On each root element, the grammar the file was written in — `sysml` or `kerml` — so the text is read back under the grammar it was written under, and a flag the two grammars spell differently (`const` against `constant`, see the feature flags above) is written in that grammar. Absent for a buffer with no model extension (standard input, a REPL session), which the parser reads as SysML with KerML's `all` prefix. See [Source text](#source-text). |
| `sysx:declaredKeyword` | The kind keyword as written, when it is one of the synonyms several keywords share (`datatype` and `attribute`, `function` and `calc`, KerML's `feature` and `attribute`, `snapshot` and `occurrence`), on a named declaration and on an anonymous one alike (`feature :>> x;`, `snapshot :>> start { … }`). The AST records one kind for all of them, so without this the notation would come back rewritten. Where the graph types the fact the keyword states — `sysml:portionKind` for `snapshot`/`timeslice`, the metaclass `sysml:EventOccurrenceUsage` for `event`, `sysml:AssertConstraintUsage` for `assert` — the typed fact is authoritative and this predicate only chooses between two spellings of it (`snapshot :>> start` against `snapshot occurrence :>> start`; `event m.start` against `event occurrence references m.start`; `assert c` against `assert constraint references c`); a keyword the typing contradicts (`snapshot` with `sysml:portionKind "timeslice"` or none, `event` on a `sysml:PartUsage`, `assert` on a `sysml:ConstraintUsage`) is refused rather than one of the two written. KerML's `feature` has no typed counterpart — an attribute usage is what the AST records for it and `sysx:sourceLanguage` does not decide between the two — so it is carried as this spelling alone. Also the keyword a constraint body's condition is stated with (`assert`, `assume`, or absent for a bare condition, which asserts implicitly), the `constraint` of an `assume`/`require` member that declares a constraint usage (so its `references C` is read as a specialization, where `require C` alone states the constraint the member refers to), and the sigil a metadata annotation was written with: `@` for a member (`@Safety;`), `#` for a prefix ahead of a declaration (`#Safety part def P;`), absent for the `metadata` keyword. |
| `sysx:declaredPrefix` | The keyword qualifying the kind keyword after it — the `assume` of `assume constraint c : C`. It says what the declaration is for, and the AST kind alone does not carry it. The `assert` of `assert constraint c : C` is not written here: that usage is a `sysml:AssertConstraintUsage`, and the metaclass states it; a graph stating both with another prefix is refused. |
| `sysx:endForm` | The notation an end-binding head writes its ends in — `to`, `nary`, `equals`, `firstThen`, `fromTo`, `flowTo`, `satisfy`, `then` — so the head is rebuilt from the graph rather than read back from its text. See [End-binding heads](#end-binding-heads). |
| `sysx:endVerb` | The verb a head writes ahead of its ends when its own keyword is the noun form (`connection c connect a to b`, `connector c from a to b`). Without it the verb would be missing or doubled. |
| `sysx:endReferencesKeyword` | On a named end, the ReferencesKeyword written between the name and the feature when it is the word `references` (`bind e1 references a = …`). Absent, the end is written with `::>`; a value other than the two spellings is refused. |
| `sysx:endElement` | On an indexed connector end (`connect s.y#(1) to k.u`, an OpenSysML extension), the expression node of the index the end selects one element of its feature with, encoded as any other expression. The end's `ReferenceSubsetting` reaches the whole feature as a standard end's does, so a reader of the standard vocabulary sees `s.y` connected; the index is what the decoder writes back as `#( … )`, and without it the end comes back attaching the whole feature. The connector's derived `sysml:relatedFeature`, `sysml:sourceFeature`, `sysml:targetFeature`, `sysml:source` and `sysml:target` keep naming the referenced feature, as metamodel reflection derives it; the selector is found from the ordered `sysml:connectorEnd` links, whose end elements carry `sysx:endElement`. The lower IR keeps the selector beside the port path routing addresses, and the analysis model form writes the end from its source extent, including quoted names and body indices. |
| `sysx:sourceMember`, `sysx:targetMember` | The member a succession sequences from or to where the notation names no end (`then b;`, or a `then` beside an unnamed member), or where the name the notation supplies for an end links no element (a `then` after `action redefines walk;` whose `walk` is inherited). The end is the element itself rather than only a name, so a same-named member elsewhere cannot be mistaken for it. |
| `sysx:condition` | The condition a condition member states, as its notation. |
| `sysx:resultExpression` | The expression an expression body (`{ in y : Real; y + x }`) ends in, after its parameters. The bare expression a calculation or case body computes is not an extension: it is the Expression its `sysml:ResultExpressionMembership` owns. See [Result expressions](#result-expressions). |
| `sysx:bodyParameter`, `sysx:bodyMember` | The `in` parameters an expression body declares, each a node carrying its name, type, bounds and value, and the other declarations it makes ahead of its result, each a node typed by its own metaclass and carrying what a member declaration carries. Both share one `sysx:memberIndex` sequence, the order they were written in. |
| `sysx:declaredId` | The element's id came from an explicit `@IdentityMetadata::ElementId` annotation, see [Element identity](#element-identity). |
| `sysx:declaredIdAbout` | That annotation was an `about`-form one (`metadata : IdentityMetadata::ElementId about n { … }`), which is written back beside the element and not in its body, so an element declared without a body keeps none; absent, the id is declared in the element's body. Provenance, as `sysx:declaredId` is: a repository sync neither diffs nor applies it. See [Element identity](#element-identity). |
| `sysx:projectId`, `sysx:branch`, `sysx:org` | The `@IdentityMetadata::ProjectRef` provenance of a scope root, see [Element identity](#element-identity). |
| `sysx:isRedefinitionImplicit` | A metadata body's bare `name = …` owns a Redefinition of the metadata definition's feature of that name (SysML.xtext `MetadataBodyUsage`): the name is no declared name but the redefinition's target, flagged implicit so the graph writes the bare form back rather than `:>> name` or a declared name. A body name resolving to no feature of the metadata type keeps its `sysml:declaredName` and owns none. |
| `sysx:isKindImplicit` | The declaration wrote no kind keyword (`in x : Real;`), which takes its kind from its owner. Without it the canonical keyword would come back written out, declaring what the author did not. A kind named in a comment in the head (`in /* attribute */ x : Real;`) is trivia, not a keyword the declaration wrote. |
| `sysx:isPayloadDeclared` | The flow declares its payload with no name (`of : Fuel`, `of [1] : Fuel`), where `of Fuel` only states the payload's type. Both own an unnamed PayloadFeature with one typing, and a producer may state the derived name `payload` for either, so the flag alone tells the writer to bring the `:` back. |
| `sysx:headClause` | On a Subsetting or ReferenceSubsetting of a target the head also relates under the other clause kind that materializes as the same class (`feature f subsets x specializes x;` owns two Subsettings of `x`): the keyword this element stands for, `specializes`, `subsets` or `references`, so the reader keeps the clauses apart — and in their written order — where the collapsed properties alone cannot tell them apart. Absent elsewhere. |
| the behavioral properties | `sysx:guard`, `sysx:expression`, `sysx:payload`, … — the parts of a behavioral node the vocabulary has no predicate for, listed under [Behavior](#behavior). |

In a model converted from several documents every document counts the positions of its roots from
zero, so an unnamed root — a comment, an import, an unnamed package — is addressed under a segment
naming its document: `@@a.sysml::@0`, and `@@a.sysml::@0::x` for a member of it. The segment is `@@`
and the document's name, with `%` written `%25` and `:` written `%3A`; no declared name or position
spells it. Both id forms derive the root's id from that address, and a single document keeps the bare
`@0`. Read back to notation, which is one document, each document's roots are written together, the
documents in order.

A KerML type declaration is typed by the metaclass its keyword builds (KerML.xtext
`Type`, `Classifier`, `DataType`, `Class`, `Structure`, `Association`,
`AssociationStructure`, `Behavior`, `Function`, `Predicate`, `Interaction`,
`Metaclass`), and reads back by the keyword that metaclass states where the graph
records no `sysx:declaredKeyword`: a `sysml:DataType` as `datatype`, a
`sysml:Function` as `function`, a `sysml:Class` as `class`. `classifier`, `class`,
`struct`, `assoc`, `behavior` and `predicate` share their metaclass with the `def`
form the notation also accepts (`class def X`), so that form records its keyword with
the `def` (`sysx:declaredKeyword "class def"`) and reads back with it, while the
def-less declaration records no `def` and reads back without one. A graph typed `sysml:ClassUsage`,
`sysml:StructureUsage`, `sysml:AssociationUsage`, `sysml:BehaviorUsage`,
`sysml:PredicateUsage` or `sysml:InteractionUsage` — names earlier releases wrote,
which the metamodel does not declare — still reads back as the declaration, and its
API JSON `@type` is the metaclass: the `Type` or `AssociationStructure` its recorded
keyword states for a `type` or an `assoc struct`, else the one the name meant.

A `return` parameter written without a kind keyword is a `ReferenceUsage`
owned through a `ReturnParameterMembership`. OpenSysML-authored graphs retain
`sysx:isKindImplicit` for this form. The API-JSON reader supplies that marker
for a toolkit `ReferenceUsage` result with no `sysx:declaredKeyword`, so it also
writes the return without a kind keyword.

For expressions and end-binding heads, the encoder still emits these `sysx:`
terms. They carry notation or ordering facts for which the metamodel has
no property; they are annotations, not replacements for the standard shape:

| Terms | Why the annotation remains |
|-------|----------------------------|
| `sourceText`, `sourceTail` | Preserve source spelling, trivia and closing text when present; both are optional annotations and the decoder does not need them for the structural expression or end shapes. |
| `argumentName` | Preserve a named argument's spelling; the metamodel has parameter ownership but no notation-level name on an argument occurrence. |
| `typeArgument`, `isConstructor` | Preserve constructor syntax and a type argument on expression nodes where the metamodel has no corresponding notation flags. |
| `isSequenceTail` | Mark the second argument of a `,` as the rest of one written sequence: `(a, b, c)` is the binary `,` of `a` and the `,` of `b` and `c` (KerML 8.2.5.8.2), and the mark tells it from the written `(a, (b, c))`. |
| `hasBody` | Distinguish an explicitly empty expression body from one with no body; the metamodel does not preserve that source distinction. |
| `resultExpression` | Identify the expression ending a body; the result expression's membership is structural, but the metamodel has no notation-level result marker for rebuilding the body form. |
| `bodyParameter`, `bodyMember` | Preserve expression-body parameter/member roles and their source placement, which are not represented by a single standard predicate in this mapping. |
| `memberIndex` | Preserve source order among expression-body parameters and members; RDF collections are unordered and the standard ownership graph does not carry this notation order. |
| `endForm` | Reconstruct the selected end-binding head form (`to`, `nary`, `equals`, `firstThen`, `fromTo`, `flowTo`, `satisfy` or `then`), which the standard end relationships do not identify. |
| `endVerb` | Preserve the noun-form head's explicit verb (`connect` or `from`), which the connector metaclass does not distinguish. |
| `endReferencesKeyword` | Preserve whether a named end used the `references` keyword rather than `::>`, a notation choice not represented by the end's standard reference relationship. |
| `sourceMember`, `targetMember` | Preserve the members named by positional `then` succession ends when no standard end name or resolvable element carries that notation. |

Every construct the metamodel has an element for is typed by that element,
so a consumer reading `sysml:` terms alone sees the abstract syntax the pilot
implementation serializes; the shapes below were each checked against the
pilot's XMI of the standard library (`scripts/download-pilot-library-xmi.sh`):

- `alias a for b;` is a `sysml:Membership` carrying `sysml:memberName` (and
  `sysml:memberShortName` for `alias <s> a for b;`) whose `memberElement` is
  `b` (KerML 1.0 § 8.3.2.4.3 `Membership::memberName`); `sysx:declaredKeyword "alias"`
  tells it from a `first x;` membership.
- `multiplicity m [1..*];` is a `sysml:MultiplicityRange` owned through an
  `OwningMembership` like any member, its bounds owned as for an inline bound
  (KerML 1.0 § 8.3.4.11.2 `MultiplicityRange`), `sysx:declaredKeyword "multiplicity"`.
- `first x;` is a `sysml:Membership` of the member the body starts at, and a
  `done;` written on its own a `sysml:Membership` of the library's
  `Actions::Action::done` (SysML.xtext `InitialNodeMember`; `first x then y` is the
  `SuccessionAsUsage` it sequences). `sysx:declaredKeyword` keeps the keyword.
  `then done;` declares no member of its own: it is one `SuccessionAsUsage`
  whose target end reference-subsets the library's `Actions::Action::done`
  (SysML.xtext `TargetSuccessionMember`) — the same end
  `succession first x then done;` states.
- An `if` branch is a `sysml:ActionUsage` the `IfActionUsage` owns through a
  `ParameterMembership`, after the `ParameterMembership` that owns its
  condition (SysML v2 1.0 § 8.3.17.10 `IfActionUsage::thenAction`/`elseAction`), with
  `sysx:branchKind` for the keyword.
- `filter <expr>;` is a `sysml:ElementFilterMembership`; an `assume`/`require`
  member a `sysml:RequirementConstraintMembership`; a constraint body's
  condition a `sysml:ConstraintUsage`.
- A state's `entry`/`do`/`exit` is a `sysml:StateSubactionMembership` and a
  transition's `do` a `sysml:TransitionFeatureMembership` of `kind "effect"`
  ([Behavior](#behavior)).

What remains typed in the `sysx:` namespace is notation the SysML v2 grammar
does not have, so no metaclass in the metamodel describes it; a consumer that
reads only `sysml:` terms (the sysml-toolkit among them) does not interpret
these, and the `nonstandard-notation` check reports the notation they come
from:

- `sysx:Pseudostate` — a state body's `choice`, `junction`, `fork`, `join`
  and `history` vertices, with `sysx:pseudostateKind`. The SysML v2 grammar
  has no pseudostate production, and the library's `States` package defines
  no state to specialize for one, so a `StateUsage` would misstate them.
- A graph from an older mapping that carries `sysx:DeferMember` or `sysx:deferredEvent` —
  the removed `defer sig;` state member — is refused with a diagnostic naming the standard
  deferred-signal encoding to model it with, rather than read with the member dropped.
- `sysx:ActionExecutionNode` — `action a { x + 1 }`, an action node
  performing an inline expression, which no SysML v2 production spells.

A type owns a `FlowUsage`, `SuccessionFlowUsage`, `FlowEnd`, `PayloadFeature`,
`TerminateActionUsage` or `ConstructorExpression`, `IndexExpression` or
`InstantiationExpression` through a `sysml:FeatureMembership`, listed in its
`sysml:ownedFeature`, as it owns any feature. Releases whose metamodel table
predated these metaclasses (version 202407) owned them through a plain
`sysml:OwningMembership`; in a SysML graph, which has no `member` keyword, that
shape still reads back as the same feature.

Reading, the metaclasses earlier releases wrote for the standard constructs
above — `sysx:Alias`, `sysx:FilterMember`, `sysx:MultiplicityDeclaration`,
`sysx:ConstraintMember`, `sysx:AssumeMember`, `sysx:RequireMember`,
`sysx:InitialNode`, `sysx:FinalNode`, `sysx:IfBranch` — are still accepted and
written back as the standard element on the next hop.

The qualified usages spell their qualifier from the metaclass alone, so a graph
that carries no `sysx:declaredKeyword`/`sysx:declaredPrefix` still writes the
keyword the grammar qualified it with (SysML.xtext `PerformActionUsage`,
`ExhibitStateUsage`, `IncludeUseCaseUsage`, `AssertConstraintUsage`,
`SatisfyRequirementUsage`):

| Metaclass | Named | Unnamed reference form |
|-----------|-------|------------------------|
| `sysml:PerformActionUsage` | `perform action pa : A` | `perform a1;`, `perform sub.sa :>> a2;` |
| `sysml:ExhibitStateUsage` | `exhibit state es : S` | `exhibit s1;`, `exhibit sub.ss :>> s2;` |
| `sysml:IncludeUseCaseUsage` | `include use case iu : U` | `include u1;` |
| `sysml:AssertConstraintUsage` | `assert constraint ac : C` | `assert c1;` |
| `sysml:SatisfyRequirementUsage` | `satisfy requirement sr : R` | `satisfy r1;` |
| `sysml:ReferenceUsage` (a variant's) | `variant part vp : P` (the usage it declares) | `variant e1;`, `variant P::e2;`, `variant q.k;` |

An inclusion is written as the metamodel states it (SysML.xtext
`IncludeUseCaseUsage`): `include u1;` owns a `sysml:ReferenceSubsetting` to the
use case it includes, and `include use case iu : U` includes itself, which its
metaclass says, so it owns no inclusion relationship beyond its typing. The
`sysml:includes` earlier releases wrote is still read.

An unnamed one reads its target from `sysml:references` (or `includes`/`subsets`
where another writer collapses it there) — a chain target comes back as the
`a.b` text its chain feature states. An unnamed `assert` that owns members or a
`not` stays the anonymous declaration `assert constraint references c1`, which
the reference form cannot say. A `sysx:declaredKeyword`/`sysx:declaredPrefix`
that contradicts the metaclass (`perform` on a plain `sysml:ActionUsage`) is
refused rather than one of the two written.

A variant's reference form is SysML.xtext `VariantReference`: an unnamed
`sysml:ReferenceUsage` its `VariantMembership` owns, with an owned
`sysml:ReferenceSubsetting` to the feature it names, or to the chain feature of
`q.k`. `variant e1;` answers to the name of the feature it references, so
the variant keeps its identity `P::V::e1`. It is written back bare when the
graph names it that way, and refused when `e1` does not reach that feature from
the variation. A qualified or chained one is anonymous, like `perform P::a;`, and is
written back by its reference in more than one segment, since a single name would
read back as `variant e1;`. A `variant x;` whose `x` resolves to nothing keeps
the name as a literal `sysml:references "x"`, as an unresolved reference
does, and stays a `ReferenceUsage`. An anonymous variant whose reference is
a single-name literal is refused. A variant written with a usage prefix
(`variant ref x;`) is no reference: it declares `x`, and is written back
with `variant` ahead of the prefix.

The rest of the membership-side metaclasses the notation implies are
standard: the mapping materializes each as the relationship element the OMG
metamodel defines for it, so a consumer reading elements rather than notation
sees the same relationships SysML.xtext produces.

| Notation | Elements minted |
|----------|-----------------|
| `part wheels : Wheel[4];` | the member, a `sysml:FeatureTyping` (`<S>_ft0`) whose `general`/`type` is `Wheel` and whose `specific`/`typedFeature` is the member, a `sysml:MultiplicityRange` (`<S>_mult`) carrying the `[4]` bound, and the member's `sysml:OwningMembership` (`<S>_om`) |
| `part v : Vehicle;` | the member, its `FeatureTyping` (`<S>_ft0`), its `OwningMembership` |
| `:>> mass`, `redefines mass` | a `sysml:Redefinition` (`<S>_rd<i>`) with `redefiningFeature`/`redefinedFeature` |
| `:> base`, `subsets base` | a `sysml:Subsetting`/`sysml:ReferenceSubsetting` (`<S>_ss<i>`/`<S>_rs<i>`) |
| `crosses a.q`, `=> a.q` on an end | a `sysml:CrossSubsetting` (`<S>_cs`, or `<S>_cs<i>` where a head states several) with `crossingFeature`/`crossedFeature`, owning the chain `Feature` of a chain target |
| `disjoint from A, B`, `inverse of f`, `featured by A, B` | one `sysml:Disjoining`/`sysml:FeatureInverting`/`sysml:TypeFeaturing` per target, in target order (`<S>_dj<i>`/`<S>_iv<i>`/`<S>_tf<i>`), with `typeDisjoined`/`disjoiningType`, `featureInverted`/`invertingFeature` and `featureOfType`/`featuringType`, owning the chain `Feature` of a chain target |
| `unions A, B`, `intersects A, B`, `differences A, B` | one `sysml:Unioning`/`sysml:Intersecting`/`sysml:Differencing` per operand, in operand order (`<S>_un<i>`/`<S>_is<i>`/`<S>_df<i>`), with `typeUnioned`/`unioningType` and their counterparts |
| `specializes Base`, `:>> Base` on a definition | a `sysml:Subclassification` (`<S>_sc<i>`) |
| `: A, A`, `specializes A, A`, and any other head clause naming a target again | one relationship element per name, as the notation states one per clause: the repeat is numbered after the kind's distinct targets (`part t : A, A, B` owns `<S>_ft0`, `<S>_ft2`, `<S>_ft1`, in that order), so an id never moves when a name is repeated; the collapsed property states the target once, and the names read back from the elements |
| `part p : ~P;` | a `sysml:ConjugatedPortDefinition` (`<S>_conjugated`) typed by `P`, and a `sysml:PortConjugation` (`<S>_pc`) joining it to `P`; the conjugate states no `declaredName` or `declaredShortName` — `~P` is its derived `name` (SysML v2.1 §8.3.12.2 `effectiveName`), addressing it as `P::'~P'`, while the conjugate of an unnamed `P` is addressed positionally as `<owner>::@conjugated`, so `port p`'s `FeatureTyping` reads `type: ~P` |
| `subject v : Vehicle;` in a requirement | a `sysml:SubjectMembership` owning `v`, with `sysml:subjectParameter` on the membership's owner |
| `require constraint { v.mass < 1500 [kg] }` | a `sysml:RequirementConstraintMembership` owning the `sysml:ConstraintUsage`, with `sysml:kind "requirement"`/`"assumption"` by keyword; the constraint carries `sysml:isVariable`/`sysml:mayTimeVary` as the model derives them (a feature of an Occurrence varies) |
| `objective { verify r; }` | the objective is a composite, undirected `sysml:RequirementUsage` its `sysml:ObjectiveMembership` (a FeatureMembership: `sysml:ownedObjectiveRequirement`, no parameter end) owns; the `verify` a `sysml:RequirementVerificationMembership` owning a `sysml:RequirementUsage` that references `r` (its `sysml:ReferenceSubsetting`), with `sysml:kind "requirement"` |
| `{ in y : Real; y + x }` | a `sysml:ResultExpressionMembership` owning the result expression |
| `filter <expr>;`, `import P::*[@T]` | a `sysml:ElementFilterMembership` carrying `sysml:condition` |
| an expression's `referent`/`targetFeature` link | the `sysml:Membership` the expression owns to the feature it names (`<S>_referent`, `_preferent`, `_targetFeature`), listed under `sysml:ownedRelationship` and `sysml:ownedMembership` where the notation places it: before the result parameter of a `FeatureReferenceExpression` (KerML 1.1 § 8.2.5.8.3 `FeatureReferenceMember`), between the operand and the result of a `FeatureChainExpression` (`FeatureChainMember`); `referent` and `targetFeature` are derived from it (§ 8.3.4.8.5, § 8.3.4.8.4). A body expression the reference owns (`cars->select { in c : V; c == c }`) is its member through the `FeatureMembership` that owns it, as in the pilot's XMI, so no second membership is minted for it |
| `f(1)`, `T(q = 1)`, `a + b`, `s.twice(2)`, `ts.q`, `ts[1]`, `ts->select { … }` | the `InvocationExpression`/`ConstructorExpression`/`OperatorExpression`/`FeatureChainExpression`/`IndexExpression`/`CollectExpression`/`SelectExpression`; per operand a `sysml:ParameterMembership` (`<S>_pin<i>_om`) owning a `sysml:Feature` with `direction "in"` (`<S>_pin<i>`) that owns a `sysml:FeatureValue` (`<S>_pa<i>_om`) whose `value` is the operand tree; a `sysml:ReturnParameterMembership` (`<S>_pout_om`) owning the `direction "out"` result `Feature` (`<S>_pout`); and for an invocation a `sysml:Membership` (`<S>_pfunction`) whose `memberElement` is the invoked function or constructed type — the pilot serializes `InstantiationExpression::instantiatedType` through that membership, not a `FeatureTyping` (KerML 1.0 § 8.3.4.8.8 `InvocationExpression`, § 8.3.4.6.4 `ParameterMembership`, § 8.3.4.7.8 `ReturnParameterMembership`, § 8.3.4.10.2 `FeatureValue`). `sysml:function`, `sysml:argument`, `sysml:parameter`, `sysml:input` and `sysml:result` are written beside as the derived properties they are ([Expressions](#expressions)) |
| `view v : VD { expose a; expose P::*; render r; filter @T; view sub : VD; }`, `viewpoint vp : VPD { frame concern c; }` | `sysml:ViewUsage`/`ViewDefinition`/`ViewpointUsage`/`ViewpointDefinition`/`RenderingUsage`/`RenderingDefinition`, a `sysml:MembershipExpose` or `sysml:NamespaceExpose` per `expose`, a `sysml:ViewRenderingMembership` owning the `RenderingUsage` a `render` names (through a `ReferenceSubsetting` of it), a `sysml:ElementFilterMembership` per `filter`, a `sysml:FramedConcernMembership` owning the `ConcernUsage` a `frame` names, and a nested view as a `ViewUsage` member (SysML v2 1.0 § 8.3.26 Views and Viewpoints) |
| the document itself, in the API element form | an unnamed `sysml:Namespace` (`<root>_ns`) owning each top-level element through an `OwningMembership` (`<root>_om`); see [The API element form](#the-api-element-form) |
| a `dependency`, keyword-first `specialization`/`subclassification`/`redefinition`/`subsetting`/`typing`/`disjoining`/`inverting`/`featuring`/`conjugation`, or `succession` declared in a body | the declared relationship, owned through an `OwningMembership` (`<S>_om`) like any other member — `Import` and `Membership`-family members excepted, which own directly |

Comments, documentation and textual representations convert as their own
elements (`sysml:Comment`, `sysml:Documentation`, `sysml:TextualRepresentation`)
carrying `sysml:body`.

### Source text

Every element carries the notation it was written as, so a conversion back to
notation can return the file rather than a canonical rendering of it. The text
is the element's **lines**, trivia included: the `//` and `/* */` comments and
blank lines ahead of a member belong to it, and a comment on its last line too.
An element with members carries the lines ahead of its first member as
`sysx:sourceText` and those after its last as `sysx:sourceTail`, since the
members carry their own; a `package P { … }` is written as its head, its
members in `sysx:memberIndex` order, and its `}`. A member written on its
owner's own lines — an accept's payload (`accept sig : Cmd;`), the branches of
an `if` — carries no text of its own: it is part of its owner's text, and an
edit to it rebuilds the owner whole rather than splicing one line. A succession
written as the `then` ahead of its target is likewise part of the target's
text: a succession added to or removed from the graph rebuilds that target.
Expression nodes carry `sysx:sourceText` too, as described under
[Expressions](#expressions).

The text is the notation **as the author wrote it**: the encoder slices the
file's own bytes, never a formatted copy, and the decoder writes them back
untouched, so any file converts to RDF and back **byte for byte** — tabs,
irregular indentation, blank lines inside a head, CRLF line endings, a string
literal or `doc` body spanning lines, all included. Roots written on one line
(`package A; /* note */ package B;`) each carry their slice of it, from their
first token up to the next root's, and what follows the last root (notes, blank
lines, a missing final newline) is that root's tail, since the document itself
has no subject. Tokens are never rewritten by either step, so a synonym (`:>`
for `specializes`, `datatype` for `attribute def`), an unusual member order, or
a reference written relative to another scope all come back as written. Layout
is never what the graph states: where the mapping records how a head was
written (`sysx:endForm`, `sysx:declaredKeyword`, a `then`) it compares the
head's tokens, so a head laid out over several lines, with a comment inside it
or a note after its `;` is recorded like one written on a line; and where the
graph carries a node's text as a structural value (a relationship target, a
trigger), the notes and comments its span runs on over are left out.

**The graph is authoritative.** The text is a rendering of the structural
triples, not a second copy of the model, and the decoder checks it before
trusting it: the candidate notation is converted back to RDF and compared with
the graph being read, source text aside. The candidate is read under the
grammar the roots record as `sysx:sourceLanguage`, since KerML text can read
clean as SysML and mean something else (`binding [1] a = b` names the binding
`a` there); a root recording no language was read as a buffer with no
extension, and its text is read as one again, `all` as a prefix rather than a
name. A graph whose roots record neither a language nor text (the `-interchange`
element form) is written as SysML and, where that notation does not parse, as
KerML: a nameless `feature chains a.b;` reads back as written. Roots recording different languages are not read at all, and the graph
is written canonically. `sysx:memberIndex` is set aside too:
the notation lists members in index order whatever the numbers, so a member
removed from the middle of a body leaves those after it standing as written,
their indices no longer running on from zero. Each triple the two disagree on is
charged to the nearest element whose text it falls under — or to the outermost
expression node written from its text — which is then written in canonical
notation instead, and the notation is built and checked again until the two
graphs agree. So a graph edited after it was written (a flag set, a value
changed, a member removed, an id or `ProjectRef` dropped) comes back stating
the edit, with the stale text replaced only where it was stale:

```sysml
// The rover, as modelled.
package Rover {
    /* Definitions come first. */
    part def Wheel :> Part; // a synonym the printer would spell out
    abstract part def Hub;

    part def Vehicle {
        doc /* what a vehicle is for */
        part wheels : Wheel[4]; // four of them
    }
}
```

Here `sysml:isAbstract` was added to `Hub` after the export: its line is
rebuilt from the graph — the note that was written above it put back from its
`sysx:Note` node, see [Notes](#notes) — and every other line is kept, the blank
line after it included, since that belongs to `Vehicle`. Rebuilt lines end the way most of the elements' text does, CRLF or
LF; an expression's text lies inside its element's and is not counted again.
The notes are compared in every field: the notes the element's text states are
derived from it exactly as they were minted, and a `sysx:Note` that differs
from the one so derived in its `sysx:noteText`, its `sysx:noteToken` or
`sysx:noteTrailing`, its `sysx:noteOwnLine` or its `sysx:noteTail` demotes the
text as an edited flag does, so a position edited alone is written back at once
with the element rebuilt around it.
Text that no longer parses, or whose disagreement cannot be placed on one
element, demotes every element to canonical notation rather than writing an
invalid or contradictory file; one that lands on notation already rebuilt is
the graph's own (a `declaredName` edited without its `qualifiedName`) and
demotes nothing further. Identity annotations follow the same rule:
text that still carries its `@IdentityMetadata::ElementId` or `ProjectRef` is
kept as written, and text that has lost one is rebuilt with the annotation the
graph states, exactly as a graph without text is written
([Element identity](#element-identity)).

**A graph without source text converts to canonical notation**, unchanged from
before: a graph from another tool, or one with `sysx:sourceText` stripped, is
written from its structural triples alone, with trivia gone and every keyword
spelled canonically. That path is what the round-trip tests exercise — see
[Limitations](#limitations) — and this one adds to it rather than replacing it.

Tests: `verbatim_test.go` (byte-for-byte return, the stripped graph's canonical
notation, an edited flag, an edited expression, an edited string, an edited
accept payload, a removed member, an added and a removed `then`, dropped
identity annotations, text that does not parse) and `export_test.go`
(`TestGoldenConversions` locks both notations for every fixture).


### Notes

A `//` note, a `//* */` note, or a `/* */` comment written where the grammar
admits no `Comment` element (inside a declaration head, inside an expression,
after a result expression) is no element of the model, and the pilot drops it.
This mapping keeps each one as a **note**: a `sysx:Note` node of the element
whose own lines hold it — the lines `sysx:sourceText` and `sysx:sourceTail`
carry, so a note inside an expression belongs to the declaration the expression
is in, and a comment on an element's last line to that element. The node is
addressed by its position, like an expression node (`expr:Rover__Hub_pnote0`,
the first note of `Rover::Hub`), so a provenance record or an SBVR reading of a
note can cite it; it has neither `elementId` nor owner, since it is no Element.
It carries:

- `sysx:noteText` — the text as written, delimiters included (`// four of them`,
  `/* one */`), so the kind of note is the text's;
- `sysx:noteToken` — how many of the element's own code tokens precede it: `0`
  for a note on the line(s) above the declaration, `4` for `/* one */` in
  `attribute x = 1 /* one */ + 2`; in the tail closing a body (`sysx:noteTail
  true`), `0` for one ahead of the `}`;
- `sysx:noteTrailing` — in place of the count, when no code token of the
  element's lines follows the note (`part def Hub; // note`, a note after the
  `}`): such a note follows the last token however many the rebuilt head has;
- `sysx:noteOwnLine` — whether it starts its line.

`sysx:note` lists an element's notes in order, those of the head before those of
the tail. In API JSON each note is an object of its own, `"@type": "sysx:Note"`,
and the element's `"sysx:note"` references it by `@id`. A sync against a SysML v2
API repository, which has no metaclass for a note, leaves the nodes out of the
comparison as it leaves every `sysx:` property, reporting them as not carried
under their class.

```turtle
elmt:Rover__Vehicle__x
    a sysml:AttributeUsage ;
    sysx:note expr:Rover__Vehicle__x_pnote0, expr:Rover__Vehicle__x_pnote1 .

expr:Rover__Vehicle__x_pnote0
    a sysx:Note ;
    sysx:noteText "/* one */" ;
    sysx:noteToken "4"^^xsd:integer ;        # after `attribute x = 1`
    sysx:noteOwnLine "false"^^xsd:boolean .
```

Notes are layout, as source text is: the decoder sets them aside when it checks
the text against the graph, and writes them back from the text while the text
stands. The notes an element is charged with follow its lines, so a member
sharing a line with its owner's head gets the notes after its own tokens there;
rebuilt on a line of its own, it is charged the same. When an element is rebuilt — its text demoted, stripped, or never
carried, as in a graph another tool wrote — each note is put back after the
token it followed, on its own line or inline as it was written; one past the
tokens the canonical head has (a synonym spelled out, a clause the canonical
form drops) follows the last of them, and none is dropped. Several notes after
one token, or ahead of the first, are written together in their order, and what the rebuilt line holds
past that token moves below them once. The graph is
authoritative here too: a note edited in the graph — in its text or in its
position, the token it follows, its line, head or tail — or added there demotes
the text that does not state it, and the element is rebuilt with the graph's
notes and no other — the text of an expression of its that holds a note the
graph does not state as written is rebuilt too, or the note would stay as that
text had it beside the graph's. While the text stands, a comment the graph does
not state is left to it, since it may be a body or another subject's note
written inside this text (a filter's, a `then`'s). Two notes at one token are
told apart by their order alone, so their texts swapped in the graph are an edit.
The `Comment` elements the grammar does admit — a bare `/* */` before a
member, at the close of a body, at either end of a file — are elements, not notes.

### Ownership

The notation states containment by nesting; the abstract syntax states it as a
membership element between the owner and the member, and that is what the SysML
v2 API's payloads carry. The mapping materializes those memberships.

A namespace owning an ordinary member mints one membership element:

```
package Demo { part def Vehicle { attribute mass; } }
```

```turtle
elmt:Demo
    a sysml:Package ;
    sysml:elementId "Demo" ;
    sysml:ownedMember elmt:Demo__Vehicle ;
    sysml:ownedMembership elmt:Demo__Vehicle_om ;
    sysml:ownedRelationship elmt:Demo__Vehicle_om .

elmt:Demo__Vehicle_om
    a sysml:OwningMembership ;
    sysml:elementId "Demo__Vehicle_om" ;
    sysml:memberElement elmt:Demo__Vehicle ;
    sysml:ownedMemberElement elmt:Demo__Vehicle ;
    sysml:ownedRelatedElement elmt:Demo__Vehicle ;
    sysml:owningRelatedElement elmt:Demo ;
    sysml:membershipOwningNamespace elmt:Demo ;
    sysml:source elmt:Demo ;
    sysml:target elmt:Demo__Vehicle ;
    sysml:relatedElement elmt:Demo, elmt:Demo__Vehicle ;
    sysml:memberName "Vehicle" .

elmt:Demo__Vehicle
    a sysml:PartDefinition ;
    sysml:elementId "Demo__Vehicle" ;
    sysml:owner elmt:Demo ;
    sysml:owningRelationship elmt:Demo__Vehicle_om ;
    sysml:owningMembership elmt:Demo__Vehicle_om .
```

A membership also states the Relationship ends KerML derives for it — `sysml:source` is
the owning namespace, `sysml:target` the member, `sysml:relatedElement` both in that order —
and the member's effective names as `sysml:memberName` / `sysml:memberShortName` (KerML
8.3.2.4.3; an unnamed feature is named by the one it redefines, KerML 8.3.3.3.4). Every membership shape carries them (`FeatureMembership`, `FeatureValue`,
`ParameterMembership`, `SubjectMembership`, …). Reading a graph back, they restate the
ownership edges above and are checked through them, not as references of their own.

- A membership's id is the member's id with `_om` appended, which no element id
  can be: an `_` in an element id starts either `__` for `::` or a hex escape.
  It is minted by `rdf.OwningMembershipID`, so it is deterministic and reverses
  to the member's qualified name. A member with a
  [normative id](#normative-library-identity) has a normative membership id
  too, and that is written instead.
- A **type owning a feature** — a usage or a state inside a definition — mints a
  `sysml:FeatureMembership` instead, and adds `sysml:ownedMemberFeature` and
  `sysml:owningType` on it and `sysml:ownedFeature` and
  `sysml:ownedFeatureMembership` on the owner. `FeatureMembership` specializes
  `OwningMembership`, so the `_om` id and the properties above still apply.
- A KerML **`member feature`** — `class C { member feature x; }`, the grammar's
  `TypeFeatureMember` — is a feature the type owns through a plain
  `sysml:OwningMembership`, not a `FeatureMembership`: it is a member of the type
  but not one of its features, so none of `ownedFeature`,
  `ownedFeatureMembership`, `ownedMemberFeature` or `owningType` is stated.
  Reading a graph back, a `Feature` a `Type` owns through a plain
  `OwningMembership` is written with the `member` prefix, after its visibility
  (`private member feature x;`), unless the membership is one KerML writes
  another way: a `VariantMembership`, a `ResultExpressionMembership`, a
  metadata annotation, an enumerated value, or the cross feature an end declares
  in its head (described with the metadata annotations above). SysML has no
  `member` keyword, so a SysML-language type
  that owns a feature through a plain `OwningMembership` is an
  `UnsupportedError` naming the feature: writing it as `attribute x;` would
  make it a feature of the type, a different model.
- A **relationship a namespace declares** — an import, a dependency, a state's
  entry membership — is owned directly, with `sysml:owningRelatedElement` on it
  and `sysml:ownedRelationship` on the owner, and no membership between. An
  import also states `sysml:importOwningNamespace` and `sysml:ownedImport`.
- **A relationship owned directly states no `sysml:owner`.** `Element::owner` is
  `owningRelationship.owningRelatedElement` (KerML 8.3.2.1, `deriveElementOwner`), so a
  membership, an import, a `FeatureTyping`, a specialization, a `FeatureValue`, an
  `Annotation` or a `FeatureChaining` that its related element owns has no
  `sysml:owningRelationship` and so no owner; `sysml:owningRelatedElement` names that
  element. The same holds in the API element form and for `owner` read reflectively or
  over gRPC. A graph written by an earlier release, which stated `sysml:owner` there
  too, still reads.
- An element a **relationship** owns — the action of an entry membership — states
  the relationship in `sysml:owner` and `sysml:owningMembership`, and the
  relationship states it in `sysml:memberElement`.
- **Visibility belongs to the membership.** `private part wheel;` writes
  `sysml:visibility "private"` on the membership, which is where the metamodel
  declares the property; a relationship that states its own visibility, such as
  an import, keeps it on itself.
- A membership is **not** a declaration of its own: it carries no
  `sysml:qualifiedName`, and reading a graph back traverses it as the ownership
  edge it stands for rather than writing it out. A membership the notation does
  name, such as a `sysml:StateSubactionMembership`, has a qualified name and is
  written back.
- **The compact shape still reads.** `sysml:owningNamespace` is still written,
  and a graph carrying only it — what earlier releases wrote — converts back
  unchanged. A membership that states neither of its ends is reported as
  unsupported naming `sysml:memberElement`, rather than dropping the member; so
  is one whose spellings of an end (`sysml:memberElement`,
  `sysml:ownedMemberElement`, `sysml:ownedMemberFeature`,
  `sysml:ownedResultExpression`, `sysml:ownedRelatedElement`) name different
  elements, one whose end is a literal rather than an element, and a second
  membership owning an element another already owns — rather than keeping one
  edge and dropping the rest. The element's side is held to the same rule: its
  `sysml:owningMembership`/`sysml:owningRelationship` must agree with each other
  and with the membership that claims it, and its `sysml:owner`,
  `sysml:owningNamespace` and `sysml:owningRelatedElement` with the namespace
  that membership puts it under.

Tests: `ownership_graph_test.go` (element ids, roots, membership wiring, the
tree coming back from the memberships with `sysx:sourceText` and
`sysml:owningNamespace` stripped, the compact shape, malformed memberships).

### Collections

A property with several values is stated twice: as one typed `sysml:` triple per
value, which is what RDF states, and as one literal on the same key in the
`json:` namespace holding the whole collection as a JSON array:

```
package Demo { part def A; part def B; part def C specializes A, B; }
```

```turtle
elmt:Demo
    sysml:ownedMember elmt:Demo__A, elmt:Demo__B, elmt:Demo__C ;
    json:ownedMember "[{\"@id\":\"Demo__A\"},{\"@id\":\"Demo__B\"},{\"@id\":\"Demo__C\"}]" .

elmt:Demo__C
    sysml:specializes elmt:Demo__A, elmt:Demo__B ;
    json:specializes "[{\"@id\":\"Demo__A\"},{\"@id\":\"Demo__B\"}]" .
```

The second spelling exists because of how the
[Flexo MMS SysML v2 service](https://github.com/Open-MBEE/flexo-mms-sysmlv2)
reads a graph. `ElementApi.extractModelElementToJson` indexes a subject's
outgoing triples by predicate; a `sysml:` predicate with more than one object is
an array to it, and it **skips** the typed triples and reads the property from
the literal at `urn:sysmlv2:annotation:json:<key>` instead, which must be
exactly one RDF literal, parsed as JSON. Its own commit path (`CommitApi.kt`)
stores a posted array both ways: one JSON annotation literal holding the array,
plus a typed triple per member — an IRI for a `{"@id": …}` member, a typed
literal for a primitive. The mapping writes what that path writes, so a graph
OpenSysML produces reads back through that service with its collections intact;
the live measurement is in `tools/referee/flexo/testdata/interop_expected.txt`.

The JSON shape is the commit path's:

- a **reference** is `{"@id": "<id>"}`, the id being the part of the IRI after
  the final `:`, for elements and expression nodes alike. In a [multi-scope
  document](#element-identity) a reference into another project scope keeps that
  scope's qualifier, `{"@id": "<encoded-org>.<encoded-project>:<id>"}` (an
  empty qualifier, `":<id>"`, naming the unscoped root), exactly as its typed
  triple does; so an id that both scopes carry still names one element, and the
  two spellings compare exactly. A single-scope graph, which is what the service
  holds, never spells a qualifier;
- a **primitive** is a JSON string, boolean or number: `xsd:boolean` as
  `true`/`false`, `xsd:integer`, `xsd:decimal`, `xsd:double` and `xsd:float` as
  numbers, every other literal as a string of its lexical form;
- the array is compact, without HTML escaping, and its **order is the triple
  order** of the graph, which the mapping writes deterministically (declaration
  order for members, source order for a head's targets), so the same model
  yields the same literal.

**Which properties carry it.** Every `sysml:` property a subject states more
than once, and only those; a single-valued property is unchanged. Which
properties that is follows from the mapping rather than from a list: the
ownership collections `ownedMember`, `ownedMembership`, `ownedRelationship`,
`ownedFeature`, `ownedFeatureMembership`, `ownedImport`, and on a relationship
element that itself owns members (an objective, a requirement's `satisfy`) the
`ownedRelatedElement`, `memberElement`, `ownedMemberElement` and
`ownedMemberFeature` it states per member; a head's
relationships when it names several targets — `type`, `specializes`, `subsets`,
`redefines`, `references`, `disjointFrom`, `intersects`, `unions`, `differences`,
`chains`; a dependency's `supplier`; and an expression node's `argument`
([Expressions](#expressions)). A relationship the head states by a name the
model does not resolve is a plain literal in the typed triples and a JSON string
in the annotation, so one collection can mix references and strings. Over the
corpora under `examples/` these are the keys that occur; a model that states
another property twice gets the annotation on that property too.

**Reading a graph back** accepts either spelling or both. A collection stated by
the annotation alone — what that service writes back for a graph it holds —
is materialized as typed triples in the annotation's order before decoding, a
`{"@id": …}` member resolving to the subject with that id in the scope the id
spells — the referring subject's own when it spells none — or, absent one,
standing as an element IRI that dangles as any other unresolved reference does;
a subject outside the element and expression namespaces is never the target,
whatever its local name.
An annotation that names a cross-scope target by its bare id disagrees with the
qualified typed triple and is refused as a conflict rather than retargeted to
the referrer's scope. An id that both an element and an expression node carry
(the two namespaces are disjoint, so an element may declare the id a node
derives) resolves in the referrer's own namespace — an element's members are
elements, an expression node's arguments are nodes — and a referrer in neither
namespace has such an id refused rather than one subject picked.
A string member reads as a plain literal, since the annotation carries no
datatype: a head target written as an expression comes back from the annotation
alone as a name, where the typed triple would have carried `sysx:Expression`.
A collection stated by typed triples alone — a graph an earlier release or
another tool wrote — reads as before. Where both are present they must agree as
multisets, typed triples carrying no order, and the annotation's order is the
one the decoder takes; two spellings that disagree are refused with an
`rdf.CollectionConflictError` naming the subject and the key, rather than one of
them being picked. An annotation that is not one literal, or not a JSON array
of references and primitives, is refused naming the subject and the key; so is
an array that repeats a member, since a graph holds each triple once and could
not give the repetition back.

The sync (`-sync-diff`, and the branch read and graph push under `-convert`)
compares and writes the typed triples and treats the annotation as
their restatement, reconciling it first; the service's commit path regenerates
it from the array the sync posts. Minting ids into a model rewrites the typed
triples and restates each annotation from them, so the two cannot drift: a
declared id that merely resembles a minted element's derived ids stays as it is.

Code: `rdf.AnnotateCollections` (encoder pass), `rdf.ReconcileCollections`
(decoder pass), `rdf.CollectionJSON`/`rdf.ParseCollectionJSON` (the shape).
Tests: `internal/translate/rdf/annotation_test.go`,
`tests/export/rdf_collections_test.go`,
`tests/reposync/diff_test.go`.

## Expressions

An expression-valued position — a feature value, a multiplicity bound, a guard,
a filter, a condition, a send payload, a loop's collection — states the
expression as a **tree of typed nodes** in the `expr:` namespace and gives the
tree the standard ownership shape. The expression root is held by an
`OwningMembership` whose `memberElement` is the root and, for a feature value,
whose metaclass is `FeatureValue` and whose `featureWithValue` names the
containing feature:

```sysml
package P {
    attribute a : Integer;
    attribute total : Integer = a * 2;
}
```

```turtle
elmt:P__total
    a sysml:AttributeUsage ;
    sysml:value expr:P__total_pvalue ;
    sysml:ownedMembership expr:P__total_pvalue_om ;
    sysml:ownedRelationship expr:P__total_pvalue_om .

expr:P__total_pvalue_om
    a sysml:FeatureValue ;
    sysml:featureWithValue elmt:P__total ;
    sysml:value expr:P__total_pvalue .

expr:P__total_pvalue
    a sysml:OperatorExpression ;
    sysml:elementId "P__total_pvalue" ;
    sysml:operator "*" ;
    sysml:parameter expr:P__total_pvalue_pin0, expr:P__total_pvalue_pin1 ;
    sysml:input expr:P__total_pvalue_pin0, expr:P__total_pvalue_pin1 ;
    sysml:ownedFeatureMembership
        expr:P__total_pvalue_pin0_om, expr:P__total_pvalue_pin1_om .

expr:P__total_pvalue_pin0
    a sysml:Feature ;
    sysml:direction "in" ;
    sysml:ownedMembership expr:P__total_pvalue_pa0_om .

expr:P__total_pvalue_pa0_om
    a sysml:FeatureValue ;
    sysml:featureWithValue expr:P__total_pvalue_pin0 ;
    sysml:value expr:P__total_pvalue_pa0 .

expr:P__total_pvalue_pa0
    a sysml:FeatureReferenceExpression ;
    sysml:referent elmt:P__a .
```

The rules the tree follows:

- **A node's IRI is built from its owner and its position**: `expr:<owner id>_p<slot>`,
  and a nested operand appends its own index (`_pa0`, `_pa1`). Two expressions of
  one element therefore never collide, and the IRIs are deterministic, like element
  IRIs. The `_p` marker and the encoding of the position keep a node's id inside
  `[A-Za-z0-9_-]+`, the alphabet the SysML v2 API's `requireValidId` accepts, and
  it can never be read as an element id or a membership id, because an element id
  never ends in a lone `_`.
- **A value root is owned structurally.** The containing feature keeps its
  direct `sysml:value` for compatibility and also owns an `OwningMembership`.
  A feature-valued root is reached through a typed `FeatureValue`, whose
  `sysml:value` names the root and whose `featureWithValue` names the feature.
  The decoder treats the direct route as canonical when both routes name the
  same root, and refuses conflicting roots.
- **Operands are owned structurally.** Each operand has an input `sysml:Feature`
  with direction `in`, a `ParameterMembership` in the expression's
  `ownedFeatureMembership`, and a `FeatureValue` membership whose `value` is
  the operand expression. An operator's operand membership states
  `sysml:visibility "private"`, an invocation's argument membership none (public),
  as the pilot writes them. A graph stating a name invoked with one
  `private` body argument and no receiver is written back `F({ in i; i })`, braces after a
  name being its declaration's body, and reads back with the public membership of an
  argument list. `sysml:parameter`/`sysml:input` identify the
  parameters, while the JSON annotation preserves their RDF order. An
  invocation also lists under `parameter` the invoked behavior's parameters no
  argument binds — `Time::DurationOf::clock` for `DurationOf(o)`, an `out`, a
  requirement's or case's subject — the `in` ones under `input` too, by the
  parameter's own identity (KerML 8.3.4.8.8: an invocation's parameters are
  its function's). The behavior is the overload the arguments select in the
  scope the name was read in (none when ambiguous), or the Function typing a
  receiver chain's final link; the decoder rebuilds the call from the owned
  operands alone.
- **Metaclasses are the standard ones** where the metamodel names them:
  `LiteralBoolean`, `LiteralInteger`, `LiteralRational`, `LiteralString`,
  `LiteralInfinity`, `NullExpression`, `FeatureReferenceExpression`,
  `FeatureChainExpression`, `OperatorExpression`, `InvocationExpression`,
  `CollectExpression`, `SelectExpression`, `ConstructorExpression`,
  `MetadataAccessExpression`, `Expression` for a body. `sysml:operator` names
  an operator expression. Legacy `sysml:argument` and `sysx:argumentIndex` are
  still accepted on import; new graphs use the standard parameter shape.
- **A `MetadataAccessExpression` owns a `sysml:Membership`** whose
  `sysml:memberElement` is the element whose metadata it reads (KerML.xtext
  `MetadataAccessExpression: ownedRelationship += ElementReferenceMember '.'
  'metadata'`); `sysml:referencedElement` restates it, as the metamodel derives
  it from that membership (KerML
  `validateMetadataAccessExpressionReferencedElement`). Reading back, the
  membership's member is the element read, and a graph stating only
  `referencedElement`, as earlier releases wrote, still reads; one whose two
  disagree is refused.
- **A literal's `sysml:value` is a typed literal** whose lexical form is the
  token the notation spells it with: `"2"^^xsd:integer`, `"1.5"^^xsd:decimal`,
  `"1.5E3"^^xsd:double` (an exponent is outside `xsd:decimal`'s lexical space),
  `"true"^^xsd:boolean`, and a string with its escapes resolved. The literal
  denotes exactly the Rational the token does: an exponent token no double holds
  is written as the `xsd:decimal` it denotes (`1E-1` is `"0.1"^^xsd:decimal`),
  and a JSON number in the API JSON form is read the same way. Read back, a
  value is spelled as that token again: a rational with no fractional digits
  (`"3"^^xsd:decimal`) gains them (`3.0`), an `xsd:double` or `xsd:float` whose
  binary value differs from its lexical form is spelled as the exact decimal of
  that binary value (`"0.1"^^xsd:float` is `0.100000001490116119384765625`), a
  boolean is `true` or `false`, a
  string is quoted and escaped; a value no token spells — a signed number, `INF`,
  `NaN` — is reported as unsupported, naming the node, since the notation states
  a sign as an operator applied to a literal.
- **A `LiteralString` carries its value**, the escapes of the notation read: a
  `"say \"hi\""` in the file is `sysml:value "say \"hi\""` in Turtle, and a
  value edited in the graph is written back as the literal that reads to it.
  Control characters are written with Turtle's own escapes (`\b`, `\f`, `\uXXXX`),
  so every triple stays a single line of valid Turtle.
- **A feature reference links to the element** it names (`sysml:referent`) when
  that element is in the graph, and carries its name as a literal when it
  resolves outside it, the same rule the declaration-head relationships follow.
  An invocation links the function it names the same way (`sysml:function`)
  and owns a `sysml:Membership` (`<S>_pfunction`) whose `memberElement` is that
  function — the pilot's serialization of `instantiatedType` — beside the
  feature chain it is applied to (`sysml:operand`, for `s.reading->twice()` or
  `s.signal.condition()`) and its arguments, named or positional, each owned
  as a `ParameterMembership` parameter with a `FeatureValue`; a constructor
  states `sysx:isConstructor` and the same membership names the type. The
  reader takes the derived `sysml:function`/`sysml:argument` and the owned
  structure as one statement: a graph carrying either alone reads, and one
  whose function membership names a different element than `sysml:function`,
  or whose parameters and `sysml:argument` disagree, is refused rather than
  read one way. A body the invocation's operand owns (`->select { … }`) is
  reached through its `FeatureMembership`, with no second membership. Written back, the
  function is spelled by the reference rule under [Limitations](#limitations),
  so an invocation whose function the graph neither links nor names, or that
  no spelling reaches from where it is written, is reported rather than
  misspelled.
- **A node carries `sysml:elementId`**, the id its own IRI ends in, so it can be
  read and queried by that id like an element. It is still not a model element:
  it has no `sysml:qualifiedName`, and reading a graph back never turns one
  into a declaration.
- **A graph from another tool is read from its structure** when it carries no
  `sysx:sourceText`: the supported shapes above are written back as notation, and
  a shape this mapping cannot write (a missing operator, an operand count an
  operator does not take, a literal with no value) is reported as unsupported,
  naming the node, never guessed.
- **Parentheses follow the parser's precedence table.** The tree records no
  parentheses, so the writer places them where the grammar needs them: an operand
  that binds more loosely than the operator around it is parenthesized
  (`size(ae) == (if isEmpty(af) ? 0 else 2) and …`, `(p ?? q) implies r`,
  `(a + b)[1]`, `(x as T).f`, `- (1 + 2) ** 2`, `not (p and q)`), one that binds as
  tightly or tighter is not (`a + b * c`, `if p ? x else - x`, `p hastype T or q`).
  An index encloses a sequence, so a multi-dimensional index is written bare
  (`cube#(2, 1, 2)`, `m[1, 2]`), never `cube#((2, 1, 2))`.
  A conditional, being the loosest form, is parenthesized wherever it is an
  operand or the condition of another conditional; as the operand of
  `**` the left side must bind tighter than exponentiation, so `(a ** b) ** c`
  keeps its parentheses while `a ** b ** c` groups to the right, as the parser
  reads it. Text kept from `sysx:sourceText` is placed the same way, so a
  foreign operand written into a kept expression is parenthesized when needed.
- **An expression body is structure too.** `{ in y : Real; y + x }` is a
  `sysml:Expression` node whose `sysx:bodyParameter`s are nodes of their own —
  each typed `sysml:ReferenceUsage` with `sysml:direction "in"`, its name, `ref`
  flag, `sysml:type`, bounds, `sysml:value` and any body of its own, owned
  through a `sysml:FeatureMembership` (the type body both notations give an
  expression body: KerML.xtext `FunctionBodyPart`, SysML.xtext `CalculationBody`;
  KerMLExpressions' `BodyParameterMember` is overridden) — and whose
  `sysx:resultExpression` is the tree of the expression after them, so a nested
  body (`{ in y : Real; f(x = { in z : Real; z + y }) }`) and an `in expr`
  parameter's body (`in expr keep : Boolean { in v : Real; v > x }`) rebuild from
  the graph alone. The node states `sysx:hasBody`, so an empty body (`{}`) is
  told apart from an expression with no structure at all and comes back as `{}`.
  Documentation opening a body (`{ doc /* … */ in y : Real; y }`)
  is a `sysml:Documentation` node with its `sysml:body`. Any other declaration a
  body makes ahead of its result (`{ in y : Real; private attribute k : Real = 2; y * k }`)
  is a `sysx:bodyMember` node of its own, typed by its metaclass and carrying
  what the same declaration carries as a namespace member — name, keyword,
  flags, visibility, typing and the other relationships, bounds, value, and a
  body of its own, whose declarations nest the same way. It is local to the
  expression: it has no `sysml:qualifiedName`, no owning namespace and no
  membership, and is reached only from the body that holds it. A declaration
  the body cannot hold — one with a `#M` or `@M` annotation of its own, an end
  with a cross feature, or one whose graph declares an id — is reported, naming
  it, as is a parameter with no `sysml:declaredName`. Parameters and
  declarations share one `sysx:memberIndex` sequence, so a parameter written
  after a declaration comes back after it.
- **Older graphs still read.** A position holding a plain literal
  (`sysml:value "1200.0"`), which is what releases before this wrote, is read as
  that notation, and a `sysx:bodyParameter` holding a bare name literal is read
  as that parameter.

Tests: `w6g4_rdf_expr_test.go` (structure, ordering, per-position identity,
legacy literals, foreign trees, unsupported shapes, round-trip exactness),
`result_expression_test.go` (expression bodies, their parameters and members).

### Set and tensor values

The mapping states a model, not an evaluation of it, and that holds for every
value kind: an `Array`, a vector, a vector quantity and a scalar quantity with a
unit are each written as the expression valuing the feature, never as the value
the runtime computes, and the conversion never reaches the runtime (the layering
test forbids `internal/translate/export` importing it). So a value the runtime
holds as a set (the `elements` of a `Collections::Set`, `UniqueCollection` or
`Map` — any unique, unordered collection) or as a tensor of any rank
(`Quantities::TensorQuantityValue` over a `TensorMeasurementReference` with
three, four or more `dimensions`) has **no literal form** in RDF, and needs
none. What the graph carries is the expression the feature is written with — the
`(3, 1, 2, 2, 3)` valuing `elements` as an `OperatorExpression` with
`operator ","` over `LiteralInteger` operands, the
`TensorCalculations::'['(…, cubeRef)` building the tensor as an
`InvocationExpression` whose second argument is a `FeatureReferenceExpression`,
the `cube#(2, 1, 2)` indexing it — as the typed tree above, under the feature's
`sysml:type` (the IRI of `Set`, `TensorMeasurementReference`, …). Evaluating the
model read back gives the same set — equal to one whose members were written in another
order, as the runtime already treats them — and the same tensor, shape and
components. No `xsd` datatype or `sysx:` vocabulary encodes an evaluated
collection or a tensor's shape: the `sysx:` predicates on these trees are exactly
those every other expression uses (the source-text triples). A graph that
wanted to state a set's members or a tensor's components states the expression
that yields them. The gRPC service is where evaluated
values travel (the `set` and `tensorQuantity` arms of [the wire contract](wire-contract.md)).

Tests: `set_tensor_rdf_test.go` — exactness with and without the source text
for `Set`, `UniqueCollection` and `Map` features and rank-3 and rank-4 tensors;
the graph's shapes are the standard expression classes and no set- or
tensor-specific term; removing a load-bearing structural predicate
(`sysml:operator`, `sysml:function`, `sysml:referent`) breaks the round trip,
and so does removing both operand routes (the `ParameterMembership` operands
and the legacy `sysml:argument`), while either route alone still carries it; and
the model read back evaluates to order-insensitive set equality and the same tensor shape and components as the original.

### Result expressions

A calculation, case, analysis or verification body may end in a bare expression,
the result it computes (`calc def Double { in x : Real; x * 2 }`). The abstract
syntax owns that expression through a `ResultExpressionMembership` whose
`ownedResultExpression` redefines `ownedMemberFeature` — the Expression *is* the
member — and so does the graph: the expression is an element of its own, typed
by its expression metaclass, placed by `sysx:memberIndex` like every other
member so a body whose result follows other declarations comes back in the same
order (a graph that states no index, as a standard one does, gets it last, where
the grammar has it), and owned through a membership typed `sysml:ResultExpressionMembership`
that states it as both `sysml:memberElement` and `sysml:ownedResultExpression`:

```turtle
elmt:P__Double___401
    a sysml:OperatorExpression ;
    sysx:positionalName "P::Double::@1" ;
    sysx:memberIndex "1"^^xsd:integer ;
    sysml:owningMembership elmt:P__Double___401_om ;
    sysml:operator "*" ;
    sysml:argument expr:P__Double___401_pa0, expr:P__Double___401_pa1 ;
    sysx:sourceText "    x * 2\n" .

elmt:P__Double___401_om
    a sysml:ResultExpressionMembership ;
    sysml:memberElement elmt:P__Double___401 ;
    sysml:ownedMemberFeature elmt:P__Double___401 ;
    sysml:ownedResultExpression elmt:P__Double___401 .
```

The expression has no name, so it is addressed by position, as the shorthand
relationships under [Limitations](#limitations) are. Being an element, its
`sysx:sourceText` is its lines as written, as under [Source text](#source-text),
rather than the bare notation an expression node carries. It is the same tree a
feature value is, so it converts back from the graph with no `sysx:sourceText`
at all, whether it is an operator, a literal, an invocation, a feature chain, a
conditional or an expression body. Any Expression a `ResultExpressionMembership`
owns is written back as its body's result, so a graph another tool wrote with no
`sysx:` term on it reads too. A result whose graph states no expression
structure is reported, naming the expression, rather than written as an empty
line.

Tests: `result_expression_test.go` (the membership, the place among other
members, the round trip with `sysx:sourceText` stripped, the trip from the
membership alone, the refusals) and the `result_expressions` and
`expression_body_members` fixtures under `testdata/convert/`.

## Behavior

An action or state body converts: each node in it has a metaclass and the
properties its notation is rebuilt from, so `notation → RDF → notation` returns
the body byte for byte (`behavior_test.go`). Where the OMG vocabulary names
the node, that name is used; the rest are `sysx:` terms, marked below.

| written | metaclass | carries |
|---|---|---|
| `first x;` in an action body | `sysml:Membership` with `sysx:declaredKeyword "first"` | `sysml:memberElement` and `sysml:sourceFeature` (the member the flow starts at — a reference, not a name it declares), `sysx:hasBody` and the members of its body. Read, a `sysx:InitialNode` from an older graph is the same member |
| `first x then y { … }` in an action body (the succession x → y, which marks no start) | `sysml:SuccessionAsUsage` with `sysx:declaredKeyword "first"` | its two ends, each a `ReferenceUsage` under an `EndFeatureMembership` whose `ReferenceSubsetting` references x or y (SysML-textual-bnf `SuccessionAsUsage`, `ConnectorEndMember`), listed by `sysml:connectorEnd`; `sysml:sourceFeature` (x, a reference) and `sysml:targetFeature` (y, the chain `Feature` its end owns for a chained `y.z`), which the ends derive; `sysx:guard`, `sysx:hasBody` and the members of its body. A guarded `first x if g then y` is a transition and owns no ends of its own: a `sysml:TransitionUsage`, as `succession first x if g then y` is (SysML.xtext `GuardedSuccession`, whose `succession` is optional). A transition in an action body is written back in that keyword-less spelling, unless the graph states `sysx:declaredKeyword "succession"` or the transition declares a name, which needs the keyword; `transition`, which an action body does not admit, is written only in a state body. A written target-end multiplicity (`then [m] y`) is carried on the target connector end. Reading back, the ends are what is written; a `sysml:sourceFeature` or `sysml:targetFeature` that is not the feature the ends reference at that position, or an end that declares a name or bounds other than the target end's, is refused, since the notation states each end once, as the bare feature it names |
| `done;` written on its own | `sysml:Membership` with `sysx:declaredKeyword "done"` | `sysml:memberElement`, the library's `Actions::Action::done`. Read, a `sysx:FinalNode` from an older graph is the same member |
| `then done;`, `[m] then done;`, `then [m] done;` | `sysml:SuccessionAsUsage` with `sysx:endForm "then"` | its target end's `ReferenceSubsetting` reaches the library's `Actions::Action::done` — `sysml:targetFeature` states the same — and no member is declared for the node. A source-end multiplicity (`[m] then`) is carried on the empty source connector end; a target-end crossing multiplicity (`then [m] done`) on the target connector end, as `succession first a then [m] done;` carries it. Read, an older graph's `done` Membership targeted through `sysx:targetMember` writes back as `then done;` |
| `action a;`, `action a { x + 1 }` | `sysx:ActionExecutionNode` | `sysml:references` or `sysx:expression` |
| `perform a;` | `sysml:PerformActionUsage` | `sysx:expression` (the action performed) |
| `assign x := 1;`, `action a assign x := 1;` | `sysml:AssignmentActionUsage` (a named node is the one element, carrying the name) | `sysx:target`, `sysx:assignedValue`, `sysx:assignmentOperator` when it is not `:=`. It owns through `sysml:ParameterMembership`s the target's `sysml:ReferenceUsage` (which nests the assigned feature's and the accessed feature's, each through a `sysml:FeatureMembership`) and, after the target, the value's `sysml:ReferenceUsage`, which owns the value through a `sysml:FeatureValue` (SysML.xtext `AssignmentTargetMember`, `NodeParameterMember`). The members of the body an assignment ends in (`assign x := 1 { … }`, SysML.xtext `AssignmentNode`) are the assignment's own, after its parameters, with `sysx:hasBody` saying a body was written; an unnamed assignment whose id is not the one its position implies states it there as `@IdentityMetadata::ElementId`. `sysx:target` is what the assignment owns for the feature written (SysML.xtext `FeatureChainMember`), as the pilot implementation exports it: a `sysml:Membership` whose `sysml:memberElement` is the feature (`x`), or, for several features, a `sysml:Feature` owned through a `sysml:OwningMembership` with one `sysml:FeatureChaining` per link. A chained target (`assign a.b.c := 1;`) also states `sysx:targetBase`: the expression the chain starts from (`a`), which the target's `sysml:ReferenceUsage` owns through a `sysml:FeatureValue` (SysML.xtext `TargetBinding`), while `sysx:target` names what follows it (the Membership to `b`, or the chain `b.c`); the base is not owned a second time under the target. A graph stating the value as `sysml:value` still reads |
| `send M(x) to p;`, `… via p;`, `action s send M(x) to p;` | `sysml:SendActionUsage` (a named node is the one element, carrying the name) | none: the payload, `via` sender and `to` receiver are `in` `sysml:ReferenceUsage` parameters the send owns through `sysml:ParameterMembership`s, in that order, each valued by its expression through a `sysml:FeatureValue`; the send names the values as `sysml:payloadArgument`, `sysml:senderArgument` and `sysml:receiverArgument` (SysML v2 §8.3.17.15). A `to` with no `via` leaves an empty sender parameter between the payload and the receiver, and `send via p` an empty payload parameter, as the pilot writes them. The members of the send's body follow the parameters, so an unnamed one is identified by a position after them. |
| `terminate;`, `terminate x;` | `sysml:TerminateActionUsage` | `sysx:expression` |
| `action stop terminate;`, `action stop terminate x;` (a declared terminate action usage) | `sysml:TerminateActionUsage` | the usage's own properties, `sysx:hasBody` among them — which is what tells a declaration from the statement above, since a statement never states it — and `sysx:expression` for the occurrence it names |
| `accept sig : Signal;`, `accept when c;` | `sysml:AcceptActionUsage` (SysML.xtext `AcceptNode`) | the payload is the action's `sysml:payloadParameter`, owned through a `sysml:ParameterMembership`, flagged `sysml:isAccept` and stated with `sysml:direction "inout"`, as the `Actions::AcceptAction::payload` it redefines is (SysML v2 §8.4.13.6); `via p` is the action's `sysml:receiverArgument`, the `sysml:FeatureReferenceExpression` to `p` a second parameter binds, as a transition's trigger has it (a graph stating `sysml:via` instead still reads); and `sysx:declaredKeyword "accept"` where the optional `action` was not written; an `after`, `at` or `when` event is the payload's value, a `sysml:TriggerInvocationExpression` whose `sysml:kind` is the keyword |
| `fork`, `join`, `merge`, `decide` | `sysml:ForkNode`, `JoinNode`, `MergeNode`, `DecisionNode` | `sysml:declaredName` |
| `succession first a then b;`, and a state body's keyword-less `first a then b;` (a succession between two vertices, no initial node) | `sysml:SuccessionAsUsage` | `sysml:sourceFeature`, `sysml:targetFeature`, `sysx:declaredKeyword`; the keyword-less spelling comes back as `succession first a then b;` from the graph alone, the same succession |
| `if g then b;`, `else b;` after a decision in an action body | `sysml:TransitionUsage` (SysML.xtext `GuardedTargetSuccession`, `DefaultTargetSuccession`) | its guard owned through a `sysml:TransitionFeatureMembership` of `sysml:kind "guard"` (none for `else`, which `sysx:isElse` marks), the `then` succession it owns as any transition does, `sysml:source` the decision ahead of it and `sysml:target`, and `sysx:transitionSyntax "target"`. A branch whose target is bound by position rather than named stays a `sysml:SuccessionAsUsage` with `sysx:guard`; graphs written with that form for every branch still read. Reading back, a branch the notation cannot state — one stating a source (`sysml:source` or `sysml:sourceFeature`) that is not the member before it, one stating a trigger, an effect or a body, or one with neither a guard nor `sysx:isElse`, which `then` alone would write as a succession — is refused rather than written as a different branch |
| `public succession S first a if g then b;` (a guarded succession, which is a transition) | `sysml:TransitionUsage` | as a transition, with `sysx:declaredKeyword "succession"` for the keyword written; `sysx:transitionSyntax` is derived from where the AST places the source, not from the words ahead of it, so a visibility or a name does not change it. Written back, a named form always writes `first` (`succession S first a …`, `transition T first a …`), since only a nameless `transition` may state a bare source |
| `while c { … }`, `loop { … } until c;` | `sysml:WhileLoopActionUsage` | `sysx:whileCondition`, `sysx:untilCondition`, each owned through a `sysml:ParameterMembership`, as is the body between them: a `sysml:ActionUsage` stating `sysx:isLoopBody`, which owns what the braces declare (SysML.xtext `ActionBodyParameterMember`). A body written as an action (`while c action a { … }`) is that `sysml:ActionUsage` itself, owned through the `sysml:ParameterMembership` and stating no `sysx:isLoopBody`. A `loop` owns an undeclared `sysml:ReferenceUsage` where the while condition would be (`EmptyParameterMember`). A graph whose loop owns the body's members itself still reads |
| `for x : T in c { … }` | `sysml:ForLoopActionUsage` | `sysml:loopVariable`, the `sysml:ReferenceUsage` the loop owns first through a `sysml:FeatureMembership`, carrying the variable's name and typing (a graph stating the name alone as `sysx:loopVariable` still reads); `sysx:collection`, the expression bound through a `sysml:FeatureValue` to the `sysml:ReferenceUsage` the loop owns through a `sysml:ParameterMembership` (`NodeParameterMember`); then the body, as a while loop's |
| `if c { … } else { … }` | `sysml:IfActionUsage`, owning through `sysml:ParameterMembership`s its condition and then a `sysml:ActionUsage` per branch | `sysx:condition`, and `sysx:branchKind` and `sysx:hasBody` on each branch; a `sysx:IfBranch` from an older graph reads as the same branch |
| `state s { … }`, `state s parallel { … }`, `entry; then s; state s;` | `sysml:StateUsage` | `sysml:declaredName`, `sysx:declaredKeyword`, `sysml:isParallel`, its members |
| `entry`/`do`/`exit`, `entry do { … }` (whatever separates the `do` from the body) | `sysml:StateSubactionMembership` | `sysml:kind` (`entry`, `do`, `exit`) beside `sysx:subactionKind`, `sysx:declaredKeyword`, the one action it performs, which a `perform a;` states as a `sysml:PerformActionUsage` and an empty `entry;` as an anonymous `sysml:ActionUsage` with no name and no body; a braced block `entry { … }` is an anonymous `sysml:ActionUsage` with `sysx:isKindImplicit` (no `action` keyword was written) whose `sysx:hasBody` is the braces. A graph from an older mapping that wrote a braced block as its statements under the membership, `sysx:hasBody` on the membership itself, is refused as unsupported: it holds no anonymous action to read the block back as |
| `choice`, `junction`, `fork`, `join`, `shallow`/`deep history` | `sysx:Pseudostate` | `sysx:pseudostateKind`, `sysx:declaredKeyword` |
| `transition [n] [first] s [accept t] [if g] [do e] then t;`, `… then t { … }` | `sysml:TransitionUsage` | `sysml:source`, `sysml:target`; ahead of everything else it owns, the `FeatureChainMember` naming the source of a `first` transition — a `sysml:Membership` whose member is the state, or for `first a.b` a `sysml:OwningMembership` owning the chain `sysml:Feature` — then an `EmptyParameterMember` (a `sysml:ParameterMembership` owning an undeclared `sysml:ReferenceUsage`, direction `in`), and a second one ahead of a trigger (SysML-textual-bnf `TransitionUsage`, `TargetTransitionUsage`); and the `then` succession it owns through a `sysml:OwningMembership` — a `sysml:SuccessionAsUsage` (SysML.xtext `TransitionSuccessionMember`) stated as `sysml:succession`, whose first end is the empty source end and whose second end's `ReferenceSubsetting` names the target, or for `then b.c` owns the chain it references, and which states `sysml:relatedFeature`, `sysml:relatedElement`, `sysml:sourceFeature`/`sysml:source` and `sysml:targetFeature`/`sysml:target` as the transition's source and target; the source member, parameters and succession are implied — never written back, a chained source or target written as its chain — and one that disagrees with the head's `sysml:source`/`sysml:target`, a chain by its last link, is refused — plus its trigger as metamodel structure (below), its guard from a `TransitionFeatureMembership` with `sysml:kind "guard"` and `sysml:transitionFeature` (checked against `sysx:guard` when both are stated), `sysml:transitionSyntax`, its effect and body as members: the effect is the node it is written as (a `sysml:PerformActionUsage` for `do action e`, a `sysml:AssignmentActionUsage` or `sysml:SendActionUsage` for `do action e assign x := 1` and `do action e send m to r`, named or not; SysML.xtext `EffectBehaviorUsage`), owned through a `sysml:TransitionFeatureMembership` with `sysml:kind "effect"` and `sysml:transitionFeature` (SysML v2 1.0 § 8.3.18.8), the transition stating it as `sysml:effectAction`, and the collapsed `sysx:effectMember`, `sysx:bodyMember` links are written beside; a graph carrying either form alone reads, and one whose `TransitionFeatureMembership` and `sysx:effectMember` name different members is refused. A `ParameterMembership` is never read as a transition effect. `sysx:hasEffect` is written on every transition written with `do` (its braced effect `do { … }` is an anonymous action as for a state's `entry { … }`, so an empty `do { }` survives as that action's `sysx:hasBody`; a bare `do` owns the empty `sysml:ActionUsage` it performs, SysML.xtext `EmptyActionUsage`) and `sysx:hasBody` for a trailing body; a graph with members linked by neither owns an effect alone, `sysx:hasBody` its braces. A graph from an older mapping that wrote a braced effect as its statements (`sysx:bracedEffect`, or `sysx:hasBody` on an unlinked effect) is refused as unsupported: it holds no anonymous action to read the block back as. The trigger is the transition's `sysml:triggerAction`, a `sysml:AcceptActionUsage` owned through a `sysml:TransitionFeatureMembership` with `sysml:kind "trigger"` and `sysml:transitionFeature` (formal/2026-03-02 § 8.3.17.9, SysML.xtext `TriggerActionMember`), as the pinned pilot builds it: its payload is a `sysml:ParameterMembership`-owned `sysml:payloadParameter` (`sysml:isAccept`, direction `in`), named as written and typed through a `sysml:FeatureTyping` (`accept Sig` is an unnamed payload typed `Sig`, `accept c : Cmd` a payload `c`); `via p` is the accept action's `sysml:receiverArgument`, the `sysml:FeatureReferenceExpression` to `p` a second parameter binds; `after d`, `at t` and `when c` are the payload's value and the accept action's `sysml:payloadArgument`, a `sysml:TriggerInvocationExpression` with `sysml:kind` `"after"`, `"at"` or `"when"` and its one argument (a `when` condition through a `sysml:FeatureReferenceExpression`, as the pilot writes it). `sysx:triggerKeyword "when"` is written beside that structure only for the change trigger spelled without `accept` (`transition first s1 when c then s2`), a notation choice. The OpenSysML-only `when <name>`, which names a signal the runtime injects rather than a Boolean condition, has no metamodel form and keeps the extension predicates `sysx:trigger` (the name) and `sysx:triggerKeyword "when"`. A graph an earlier mapping wrote, with the trigger as `sysx:trigger` text, `sysx:triggerKeyword` and the port as `sysml:via`, still reads; a `sysx:trigger` or `sysml:via` stated beside the structure must name the same payload, types and port (each name compared by the element it reaches from the transition through its enclosing namespaces or the standard library, so `T::Sig` and `Sig`, `T::'Stop Signal'` and `'Stop Signal'`, or a global `$::T::Sig` agree; a name only an import or inheritance brings into scope, such as `Real` under `import ScalarValues::*`, agrees when it ends the qualified name the other reaches), or the graph is refused rather than one of them dropped. Likewise a `sysml:triggerAction` naming an action other than the one the trigger membership owns, a `sysml:payloadParameter` naming another parameter than the one flagged `sysml:isAccept`, a `sysml:payloadArgument` other than the payload parameter's value, more than one valued receiver parameter, and a valued receiver parameter no `sysml:receiverArgument` names (or one it disagrees with) are refused |

The two `sysx:` node classes, `sysx:Pseudostate` and `sysx:ActionExecutionNode`,
are elements of the model — owned through an `OwningMembership`, the source or
target of transitions and successions — that the SysML v2 API has no metaclass
for. A sync against an API endpoint (`-sync-diff`, `-sync-apply`) refuses a model
stating one, naming the element, its class and the `sysml:` property that
references it, rather than sending an element the API refuses or leaving a
dangling reference; a `sysx:Note`, which only `sysx:note` references, is left out
and reported as not carried ([Notes](#notes)).

These action-body forms also apply recursively inside their own bodies; a
nested statement uses the same RDF mapping as a top-level body item. A
succession source multiplicity is carried on the source connector end, including
whether `[m]` preceded `then`; `sysx:sourceMultiplicityBeforeThen` preserves that
spelling when `sysx:sourceText` is absent. The crossing multiplicity a `then`
writes ahead of the target it references (`then [m] b;`, `then [m] b { … }`,
`[m] then [n] b;`) is carried on the target connector end, the same end
`succession first a then [m] b;` states; a guarded succession's written target end (`succession first a if g then [m] b;`, `first a if g then [m] b;`) is likewise carried on the target connector end of the succession it owns. These forms follow SysML.xtext:878, 887,
1607 ActionBodyParameter, 1442 AcceptNode, 1499 SendNode, 1535 AssignmentNode, 1596 IfNode,
1615 WhileLoopNode, 1624 ForLoopNode, 1641 TerminateNode, 1703 TargetSuccession,
1708 GuardedTargetSuccession, 1714 DefaultTargetSuccession and formal/2026-03-02. Every spelling round-trips in
`export_test.go:TestActionSuccessionSourceMultiplicityRoundTripsWithoutSourceText` and
`TestActionSuccessionTargetMultiplicityRoundTripsWithoutSourceText`.

A state's members are held in the AST in one bucket per kind (entry, do, exit,
substates); they are written back in the order they were
declared, taken from their source spans, so `do` before `entry` stays that way.

The conditions and expressions these nodes carry are expression trees, like
every other expression-valued position ([Expressions](#expressions)): they
convert back exactly *and* SPARQL can see inside them.

A succession that names neither of its ends (`then fork;`, `then monitorPedal;`
written after a preceding member) is no longer refused: it is carried by the
members it sequences, as `sysx:sourceMember` and `sysx:targetMember`
([End-binding heads](#end-binding-heads)). Nothing under `examples/` is refused
today; the per-file verdicts are in
[rdf-corpus-roundtrip.md](../project/rdf-corpus-roundtrip.md).

## Verbatim equation mapping annotations

A model can carry an equation that the engine has no expression form for — a
Modelica medium-state call, a stream value, or an event-regularising conditional
— as the String value of a metadata annotation on the element that states it.
The annotation is an ordinary user-defined metadata definition; the engine adds
no reserved vocabulary. A minimal definition and a constraint body that uses it
are:

```sysml
package ModelicaMapping {
    private import ScalarValues::*;
    metadata def EquationMapping {
        attribute body : String;
    }
}

package Steam {
    private import ScalarValues::*;
    private import ModelicaMapping::*;
    part def SteamGenerator {
        attribute state_a;
        attribute m_flow : Real = 2.0;
        port port_a;
        port port_b;
        constraint steamEquations {
            @EquationMapping { body = "Medium.temperature(state_a)"; }
            @EquationMapping { body = "inStream(port_a.h_outflow)"; }
            @EquationMapping { body = "noEvent(if abs(m_flow) > 1.0 then m_flow else 1.0)"; }
            m_flow > 0.0
        }
    }
}
```

The `body` binding is text. Its `Medium`, `inStream`, `noEvent` and `then` are
not resolved, typed or evaluated as SysML expressions, so the model analyses
cleanly even though none of those names is declared. They are the payload a
downstream generator consumes. The constraint's own condition (`m_flow > 0.0`)
is an ordinary expression and decides the constraint, exactly as a constraint
body with no annotations does.

Reading the equations back uses the ordinary metadata access expression:
`SteamGenerator::steamEquations.metadata#(1).body` evaluates to the String
`"Medium.temperature(state_a)"`, and the annotations are answered in the order
they were stated. An annotation that states no `body`, or a constraint body
whose only members are annotations, is not a condition: evaluating it fails with
the typed no-value error, never a vacuous verdict.

In the graph each binding is a `sysml:ReferenceUsage` whose `sysml:value` is a
literal holding the equation verbatim; in the API element form the same literal
is the `value` property of that element (`"value": "inStream(port_a.h_outflow)"`).
Neither writer rewrites the equation: quotes, backslashes, ampersands, angle
brackets, newlines and non-ASCII characters survive both formats and the
graph-to-notation reader. The API element form HTML-escapes `<`, `>` and `&` as
`\u003c`, `\u003e` and `\u0026`; the Turtle writer emits those three characters
as ordinary literal characters. Both decode to the same string.

What this surface does **not** do is give those three Modelica forms a SysML
expression spelling. The engine's conditional expression is
`if c ? a else b`, not Modelica's `if c then a else b`; there is no `inStream`
or `noEvent` builtin and no thermodynamic-state package call form. That route
would need new grammar, evaluation and export and is a known limitation,
recorded by a skipped test in `internal/translate/export/verbatim_equation_test.go`.
Generating a class body from these annotations, and the `omc` differential
against a hand-written golden, belong to the consuming generator, not to the
engine. The rationale and the acceptance mapping are recorded in
[constraint-body metadata equations](../project/constraint-body-metadata-equations.md).

## Limitations

These are the constructs the mapping does not fully represent. Each is a
documented limitation, not a silent one: converting an affected element from a
graph that lacks the source text reports an error naming the element rather than
guessing.

**An expression tree is not the metamodel's own expression model.** Feature
values, multiplicity bounds, filter and constraint conditions and guards are
expression trees ([Expressions](#expressions)), which makes them queryable, but
the nodes are not `Feature`s owned through `FeatureMembership`s the way the
abstract syntax models an expression. A conversion back to notation is written
from the text each node was written as where the graph carries it, and from the
tree where it does not. A consumer that wants the metamodel's own shape does not
get it from this mapping; the one membership it does materialize is the
`ResultExpressionMembership` of a [result expression](#result-expressions).

**Lexical comments survive the RDF hop only as source text.** `//` and `/* */`
trivia is attached to no element in the graph's structure; it comes back because
the lines carrying it are the `sysx:sourceText` of the member they precede
([Source text](#source-text)). A graph without that text — from another tool,
or stripped — drops it:

```sysml
// this line comes back with the source text, and is gone without it
package Demo {
    doc /* this is kept either way: doc is a declaration, not trivia */
    comment about Wheel /* kept for the same reason */
    part def Wheel;
}
```

The `comment` and `doc` keywords declare elements, so they convert both ways. An
element whose text is stale — its graph was edited after export — is rebuilt
canonically, and a comment on its lines goes with the text. Save straight to
`.sysml` when the comments must survive an edit; that path writes the source and
keeps everything.

**A library copy is recognised by its roots, not its contents.** Notation is
read as a version of a bundled library file when its roots pass the test under
[Normative library identity](#normative-library-identity); what those packages
contain is not compared with the bundled file. A copy whose root package drops
the library's `standard library` (or `library`) modifiers and states no
`@ElementId` is a user package with encoded ids, however alike its members, and
a copy that keeps the roots but has renamed or removed members carries the
normative ids of the members it still declares and derives ids for the rest as
a library file would. Nothing is compared below the roots, so nothing is refused
there either: converting such a copy is exact for what it declares.

**A reference is written in the spelling that resolves, where it is written, to
the element the graph names.** Every reference an element carries — a
specialization, subsetting, redefinition, reference-subsetting or typing target,
the root and members of a feature chain, an import, a succession, connection or
transition end, the requirement a `satisfy` names — is a link to that element,
not a name. Writing it back, the converter spells the link as the short name when
the resolver reads that name, from the writing scope, as the linked element, and
otherwise as the shortest qualified name it does read that way. So a redefining
attribute that bears its target's name inside a definition whose supertype also
redefines it writes `redefines Packets::'packet data field'`, since the short
name there would reach the inherited redefinition; a `part payload :> payload`
whose target is the package's `payload` writes `subsets Shadowing::payload`,
since `payload` inside the definition would be the subsetting part itself; and a
`: Packet` inside a definition that declares its own `Packet` writes
`: Shadowing::Packet` when the outer one is meant. The scope a spelling is read
in is the one the parser reads it in: a `featured by` or `crosses` target in a
feature's head is read in that feature's own scope first, where its type's
members are visible, so a `member feature` nested in an anonymous
`portion :>> startShot` that is featured by that portion writes `featured by
CC1::startShot`, since the short name in the feature's head would reach the
inherited `Occurrence::startShot` instead. A name shadowed at every
level falls back to the global form (`$::Shadowing::Packet`), and an element
that no spelling reaches from where it is written is reported rather than
written as a different element. What a spelling reaches can depend on how the
references beside it are spelled — an import's short name may read through a
sibling import only while that sibling is written qualified — so the chosen
spellings are checked again in the notation that actually writes them, and
lengthened until every one reads as the graph states. The fixture
`testdata/convert/shadowed_references.sysml` covers the three shadowings, and
`TestRoundTripIsLossless` writes every fixture back from the graph with its
`sysx:sourceText` removed and requires the graph the notation produces to be the
one it came from (`export_test.go:TestWrittenReferencesResolveWhereWritten`,
`TestPacketsRoundTripsStructurally`).

**A head comes back in one spelling.** The graph carries what a head declares,
not how it was spelled, so the notation written back is normalised where the
notation offers a choice and the model does not:

- A relationship written as a symbol or as its keyword (`:>` or `subsets`,
  `:>>` or `redefines`, `::>` or `references`) is the same relationship
  element, so no spelling is recorded and the writer uses one form. This differs
  from `sysx:declaredKeyword`, which is kept where the notation's synonyms name
  *different* declarations (`datatype` and `attribute`).
- The clauses of a head come back in the canonical order of [What each element
  carries](#what-each-element-carries) — typing first, then `specializes`,
  `subsets`, `redefines`, `references`, and so on — however they were written
  (`snapshot s :> context : Ctx` comes back as `snapshot s : Ctx subsets
  context`). The order of the clauses states nothing about the model, and the
  graph does not record it: the properties are the same set either way, and
  the writer emits them in the canonical order, so a spelling could only be
  restored from the source text, which is what `sysx:sourceText` is for.
- The modifiers of a usage are written in the grammar's order (`end #derive r1
  : R;`, `end ref cause : S[*];`), and a multiplicity goes with the typing
  clause it qualifies, or with the name when there is none (`composite
  frontWheel[2] redefines w`). The parser reads the same flags in either order
  and either position (`export_test.go:TestFixturesComeBackFromTheGraphAlone`).
- A `doc` or `comment` body is carried with the line endings it was written
  with, but the notation written back uses the document's own — a body written
  with CRLF comes back with LF. The text is otherwise verbatim.

A second conversion of the notation written back gives the same graph. The
optional `sysx:sourceText` annotation preserves source spelling and trivia, but
the decoder does not need it when the structural expression shape is present.

### Compatibility with earlier expression graphs

Graphs written by earlier releases still import. This includes the legacy
`sysml:argument` plus `sysx:argumentIndex` operand shape and expression roots
reached only through their positional properties. When both standard
`ParameterMembership` operands and legacy arguments are present, they are
compared by ordered identity and argument name; disagreement is refused.
Earlier releases also left the receiver of `x->f(a)` out of the parameters,
naming it by `sysml:operand` alone, spelled `new` as `sysx:isConstructor` on a
`sysml:InvocationExpression`, and owned a `return` parameter through a plain
`FeatureMembership` with `sysml:isResult`: each still reads. A receiver the
parameters do place, anywhere but first, and an `isResult` that contradicts a
`ParameterMembership`/`ReturnParameterMembership` are refused.
Likewise, when direct and typed `FeatureValue` value routes are both present,
equal roots are rendered once and conflicting roots are refused.

### End-binding heads

**A head that binds ends records the form it writes them in.** A `connect`,
`bind`, `flow`, `succession`, `transition`, `accept` or `satisfy` declaration is
carried as standard end structure, with the small `sysx:` annotations needed
for notation that the metamodel does not carry. `sysx:sourceText` is optional:
the decoder does not need it when the standard shape and the applicable
annotations are present.

```turtle
elmt:P__Car___402
    a sysml:ConnectionUsage ;
    sysx:endForm "to" ;
    sysml:connectorEnd expr:P__Car___402_pend0,
        expr:P__Car___402_pend1 ;
    sysml:ownedRelationship expr:P__Car___402_pend0_om,
        expr:P__Car___402_pend1_om ;
    sysml:ownedMembership expr:P__Car___402_pend0_om,
        expr:P__Car___402_pend1_om ;
    sysml:ownedFeatureMembership expr:P__Car___402_pend0_om,
        expr:P__Car___402_pend1_om ;
    sysml:ownedFeature expr:P__Car___402_pend0,
        expr:P__Car___402_pend1 ;
    sysml:relatedFeature elmt:P__Car__left, elmt:P__Car__right ;
    sysml:sourceFeature elmt:P__Car__left ;
    sysml:targetFeature elmt:P__Car__right .

expr:P__Car___402_pend0
    a sysml:ReferenceUsage ;
    sysml:elementId "P__Car___402_pend0" ;
    sysml:isEnd true ;
    sysml:ownedReferenceSubsetting expr:P__Car___402_pend0_prs ;
    sysml:owner elmt:P__Car___402 ;
    sysml:owningMembership expr:P__Car___402_pend0_om .

expr:P__Car___402_pend0_prs
    a sysml:ReferenceSubsetting ;
    sysml:referencingFeature expr:P__Car___402_pend0 ;
    sysml:referencedFeature elmt:P__Car__left ;
    sysml:relatedElement expr:P__Car___402_pend0, elmt:P__Car__left .

expr:P__Car___402_pend0_om
    a sysml:EndFeatureMembership ;
    sysml:memberElement expr:P__Car___402_pend0 ;
    sysml:owningRelatedElement elmt:P__Car___402 .
```

A `flow`'s end (and a `succession flow`'s) is a `sysml:FlowEnd` instead
(SysML.xtext FlowEnd), under the same `EndFeatureMembership`; the reader folds
it into the owning flow's `from … to …` head and never writes it as a separate
declaration. A declared name or content the head cannot represent is refused.
Its
`ReferenceSubsetting` names all but the last segment of the end as written —
the feature itself for `t.fuel`, a chain feature for `a.p.fuel`, nothing for a
lone name — and the end owns, through a `sysml:FeatureMembership`, a
`sysml:ReferenceUsage` (its FlowFeature) with `sysml:redefines` the last
segment: `a.p.fuel` subsets the chain `a.p` and redefines `fuel`. Read back,
the segments and the redefined feature are written as the one chain. The flow
states `relatedFeature`, `sourceFeature` and `targetFeature`, and the
`relatedElement`, `source` and `target` they redefine, as those referenced
features (`t`, the chain `a.p`) like any connector; a lone name states none.

A flow's `of` clause is a `sysml:PayloadFeature` the flow owns through a
`sysml:FeatureMembership` (SysML-textual-bnf FlowPayloadFeatureMember). `of p : T`
is that feature, named `p`, so `m.p` reaches it; `of T` and `of T[1]` state
only its `FeatureTyping` and multiplicity, and the feature takes the flow's next
position as its name (`…::@0` in a flow with no body members). Read back, the
feature is written after `of`, not in the flow's body: a type alone as `of T`, and
any other payload as the declaration it is, named or not, with its specializations
in the order it owns them, its multiplicity where it is placed, `ordered` and
`nonunique`, and its value (`of redefines payload : T`, `of p subsets q : T[1]`,
`of [1] redefines payload`). A payload stating no typing, no other specialization
and no value has no declaration to be written as and is refused. The 202407 metamodel
named the metaclass `ItemFeature`. A graph written before this states the payload as the
expression `sysx:payload` and still reads back with it; a flow stating both, or
a `PayloadFeature` owned by anything but a flow, is refused.

`sysml:connectorEnd` is ordered by its `json:connectorEnd` annotation. Each end
is a `ReferenceUsage` with `sysml:isEnd` — a `PortUsage` for an `interface`'s
end, whose grammar declares `InterfaceEnd returns SysML::PortUsage`
(SysML.xtext) against `ConnectorEnd returns ReferenceUsage` — an
`EndFeatureMembership`, and an
owned `ReferenceSubsetting` whose `sysml:referencedFeature` names the linked
feature (or a literal when the name is not resolved). A `message`'s ends are
the exception: `message m from a to b;` owns each end through a
`sysml:ParameterMembership` owning a `sysml:EventOccurrenceUsage`
(SysML.xtext `MessageEventMember`, `MessageEvent`), the same
`ReferenceSubsetting` naming the linked feature and the same chain feature for
a qualified target. A message states `sysx:declaredKeyword "message"`: `message m of M;`
and `abstract flow m of M;` are one abstract `sysml:FlowUsage` (SysML v2 § 8.2.2.16 `Message`,
`{ isAbstract = true }`), so where the head relates no events the keyword alone reads it back as
`message`, and a graph recording none reads back as `abstract flow`, the same element; the
metaclass of the ends is what reads the head back as `message` rather than `flow` when no
`sysx:declaredKeyword` is written, and the keyword on a flow owning a `sysml:FlowEnd` is refused, whichever
property states that ownership (`sysml:ownedFeature` is derived, KerML § 8.3.3.1.10). The
ends may be linked from the flow's own `sysml:ownedMembership`, or named only
by the memberships' side (`sysml:membershipOwningNamespace`); when both shapes
appear for one message, `sysx:memberIndex` on the memberships orders the ends,
or the flow's `sysml:sourceFeature`/`sysml:targetFeature` does, and a message
whose ends neither source can order is refused rather than reversed. Named ends carry `sysml:declaredName` and `sysml:name`; multiplicity
bounds are on the end. An indexed end (`s.y#(1)`) states its selector as
`sysx:endElement` on the end element the ordered `sysml:connectorEnd` links
reach, and keeps its `ReferenceSubsetting` to the whole port; the connector's
derived `sysml:sourceFeature`, `sysml:targetFeature`,
`sysml:relatedFeature`, `sysml:source` and `sysml:target` keep naming that
referenced port, as metamodel reflection derives them. A qualified
target such as `rover.telemetry` is an
owned `sysml:Feature` — a *chain feature* — that owns one `sysml:FeatureChaining`
relationship per link, in order, and keeps the derived `sysml:chainingFeature`
list beside it; the end's `ReferenceSubsetting` owns the chain as its
`sysml:ownedRelatedElement` (KerML `OwnedReferenceSubsetting`:
`ownedRelatedElement += OwnedFeatureChain`) and names it as its
`referencedFeature`:

```turtle
expr:P__Car___402_pend0
    a sysml:ReferenceUsage ;
    sysml:isEnd true ;
    sysml:declaredName "bead" ;
    sysml:name "bead" ;
    sysml:ownedReferenceSubsetting expr:P__Car___402_pend0_prs .

expr:P__Car___402_pend0_pchain
    a sysml:Feature ;
    sysml:chainingFeature elmt:P__rover, elmt:P__telemetry ;
    sysml:owningRelationship expr:P__Car___402_pend0_prs ;
    sysml:owner expr:P__Car___402_pend0 ;
    sysml:ownedRelationship expr:P__Car___402_pend0_pchain_pfc0,
        expr:P__Car___402_pend0_pchain_pfc1 .

expr:P__Car___402_pend0_pchain_pfc0
    a sysml:FeatureChaining ;
    sysml:chainingFeature elmt:P__rover ;
    sysml:featureChained expr:P__Car___402_pend0_pchain ;
    sysml:source expr:P__Car___402_pend0_pchain ;
    sysml:target elmt:P__rover ;
    sysml:relatedElement expr:P__Car___402_pend0_pchain, elmt:P__rover ;
    sysml:owningRelatedElement expr:P__Car___402_pend0_pchain .

expr:P__Car___402_pend0_pchain_pfc1
    a sysml:FeatureChaining ;
    sysml:chainingFeature elmt:P__telemetry ;
    sysml:featureChained expr:P__Car___402_pend0_pchain ;
    sysml:source expr:P__Car___402_pend0_pchain ;
    sysml:target elmt:P__telemetry ;
    sysml:relatedElement expr:P__Car___402_pend0_pchain, elmt:P__telemetry ;
    sysml:owningRelatedElement expr:P__Car___402_pend0_pchain .

expr:P__Car___402_pend0_prs
    a sysml:ReferenceSubsetting ;
    sysml:referencedFeature expr:P__Car___402_pend0_pchain ;
    sysml:ownedRelatedElement expr:P__Car___402_pend0_pchain .
```

The same chain feature carries a chain target a head relationship states
(`redefines a.b`, `:>> a.b`, `references a.b`, `crosses a.b`, `unions a.b`, `disjoint from a.b`): the chain's `sysml:chainingFeature`
property of the head names the chain element, and the materialized
`Redefinition`, `Subsetting`, `ReferenceSubsetting`, `CrossSubsetting`, `Unioning`, `Intersecting`, `Differencing`, `Disjoining`, `FeatureInverting` or `TypeFeaturing` owns it the same way
(KerML `OwnedRedefinition`/`OwnedSubsetting`/`OwnedReferenceSubsetting`/`OwnedCrossSubsetting`/`Unioning`). A chain
link that resolves to a graph element is written as its IRI, and one that does
not as `{"@ref": "<name>"}` in the JSON element form — a `sysx:Expression` typed
literal in Turtle — never a bare string; in a `FeatureChaining` the link is the
single-valued `sysml:chainingFeature`, in the derived list it is one entry.
Reading a graph back accepts three shapes of the same chain: the normative
`FeatureChaining` elements alone (which is what other tools write), the derived
`sysml:chainingFeature` list alone (what earlier releases of this one wrote),
and both together — where the ordered links disagree, the graph is refused
rather than read one way. A graph holds each triple once, so a repeated link
(`n.next.next`) appears once in the derived `sysml:chainingFeature` list, in
first-occurrence order; the ordered `FeatureChaining` elements carry the full
chain and are the list the reader takes. A declared feature's own `chains a.b`
clause makes that feature the chain: beside its `sysml:chains` it owns one
`FeatureChaining` element per link (`<feature>_pfc0`, …), and where the element
form states the clause by those alone (`-interchange`) the clause is read from
them. A chain reached in an expression
(`attribute x = a.b.c;`) is one `sysml:FeatureChainExpression` applied to `a`,
and its `b.c`, like the chain a `a.b()` invocation reaches, is a chain feature
an `sysml:OwningMembership` owns (KerML `OwnedFeatureChainMember`), the same
element an end's carries.

For a binary connector, `sysml:sourceFeature` and `sysml:targetFeature`
identify the two related features; `sysml:relatedFeature` remains the
collection-valued relation for every arity. A chained end is
the chain `Feature` its end owns in all three. An end whose name does resolve,
to a feature the graph links no element for, keeps its position: the feature
is left unstated and the other end stays the target. So does an end whose name
resolves to nothing: `connect missing to b;` states `b` as its `relatedFeature`,
`targetFeature` and `target` and no source, and `connect a to missing;` states `a`
as its `relatedFeature`, `sourceFeature` and `source` (KerML 1.1 §8.3.4.5.3 is
silent on such a name; keeping each resolved end at its position is this
mapping's reading). These two predicates are not
written for n-ary connectors. A flow's payload is its `PayloadFeature`, not an
additional connector end. Transitions use
`sysml:source` and `sysml:target`; `sourceFeature` and `targetFeature` remain
the legacy transition spelling accepted on import.

### Compatibility with earlier end graphs

Graphs written by earlier releases still import, including direct
`sysml:references` on an end, `sysx:relatedFeature` with `sysx:endIndex`,
`sysx:endRole` and `sysx:endName`, and transitions using
`sysml:sourceFeature`/`sysml:targetFeature`, and successions stating the
name of an end that links no element as a literal `sysml:sourceFeature` or
`sysml:targetFeature`, which is read by the position it was written at. When both a
`ReferenceSubsetting` and interim `sysml:references` are present, or when both
standard and legacy end shapes are present, the decoder refuses a graph whose
targets disagree. Non-name end targets
that cannot be represented as a linked feature remain `sysx:Expression` typed
literals, preserving the expression text rather than inventing an IRI.

An end written behind a multiplicity (`connect [1] a to [0..1] b`,
`bind [0..1] a = [0..1] b`) carries its bounds on that node as `sysml:lowerBound`
and `sysml:upperBound` expression nodes, the way a feature carries its own; the
decoder writes them back ahead of the end. A binding's two ends are two such
nodes like a succession's or a connector's — `bind a = b` relates `end0` for `a`
and `end1` for `b` — and neither is the connector's `sysml:value`: a binding
states no value and no `sysml:ownedReferenceSubsetting` of its own
(`export_test.go:TestBindingEndMultiplicitiesAreStatedAsStructure`,
`binding_connector_ends_test.go`). An end that
declares a name of its own and reference-subsets the feature it attaches to
(`connect bead ::> t.bead to …`, KerML `connector a ::> a.x to b;`,
`bind e1 ::> a = e2 references b;`) relates that
feature — the end's `ReferenceSubsetting` names `t.bead`, a chain feature when
the target is qualified, not `bead` —
and carries the name as `sysml:declaredName` and `sysml:name` on the same node, with
`sysx:endReferencesKeyword "references"` where the source spelled the word; the
decoder writes it back as `<name> ::> <feature>` unless that spelling is recorded
(`export_test.go:TestKerMLBinaryConnectorEndsCarryTheRoundTripWithoutSourceText`,
`binding_connector_ends_test.go:TestKerMLBindingConnectorEndsCarryTheRoundTripWithoutSourceText`).
A named end that relates no feature, or one the graph names twice, is refused as
that connector end rather than written (`TestBindingEndsWithoutANotationAreRefused`).
A KerML binary connector without `from` starts with its first end, so
`connector eng to t;` is an anonymous connector whose first end is `eng`, and a
named one writes `from` as its `sysx:endVerb`. The forms and what each writes:

| `sysx:endForm` | Notation | Head |
|----------------|----------|------|
| `to` | `<end0> to <end1, …>` | `connect a to b`, `allocate a to b`, `connector c from a to b` |
| `nary` | `(<end0>, <end1>, …)` | `connect (a, b, c)` |
| `equals` | `<end0> = <end1>` | `bind a = b`, `bind e1 ::> a = e2 references b`, `binding [1] of a = b`, `binding of e1 ::> a = e2 ::> b` |
| `firstThen` | `<end0> then <end1>` | `succession first a then b`, `succession [n] first a then b` |
| `fromTo` | `[of <payload>] from <end0> to <end1>` | `flow of P from a to b` |
| `flowTo` | `[of <payload>] <end0> to <end1>` | `flow a to b` |
| `satisfy` | `<requirement>` (the `sysml:references` end, written bare) | `satisfy R by v`, `verify R` |
| `then` | the source end is the nearest feature written before it that is not a connector or a transition (a `message` is none); a member that is not a feature is read past | `then b;`, `then part b;` |

A head whose own keyword is the noun form writes a verb ahead of its ends, and
that verb is `sysx:endVerb` (`connection c connect a to b`). Where the keyword
is a synonym for the kind (`allocate` for an allocation) it is carried as
`sysx:declaredKeyword`, as elsewhere. `verify R` in a requirement body keeps the
`satisfy` end form and the `verify` keyword, but is no satisfy: it is the
`sysml:RequirementUsage` a `sysml:RequirementVerificationMembership` owns, with
`sysml:kind "requirement"` (SysML-textual-bnf RequirementVerificationMember).

For `satisfy R by a.b`, the subject parameter's value is a
`FeatureReferenceExpression` whose `referent` is an owned chain `Feature`.
The chain is the `FeatureChainMember` in SysML.xtext's
`SatisfactionReferenceExpression` grammar, rather than expression text.

An anonymous connector's own multiplicity (`sysml:lowerBound`/`sysml:upperBound`
on the connector, as against on an end node) is its declaration, and is written
ahead of the ends: `succession [n] first a then b`, `binding [1] of a = b`. A
declaration is always followed by the end verb, since `binding [1] a = b` reads
the leading `[1]` as the first end's multiplicity in both notations: a `binding`
or `succession` that declares something but recorded no `sysx:endVerb` is written
with KerML `of`/`first` or SysML `bind`/`first`, which the second hop then records
as its verb. SysML's `bind` shorthand declares nothing, so a `bind` whose graph
states a multiplicity is written `binding [1] bind a = b`. The `all` modifier
(`sysml:isAll`) is not a declaration either: `succession all a then b` writes
its ends bare, as the library does, and only a recorded `sysx:endVerb` puts
`first` after `all`.

**The form is only recorded when rebuilding from it reproduces the head's tokens.**
The encoder writes the ends back from `sysx:endForm` and compares them with the
source, whitespace and comments aside, before recording it — a head written over
several lines, or with a note inside it, records its form like any other
(`export_test.go:TestEndFormsSurviveIrregularLayout`) — so a head this mapping
cannot rebuild carries no form and stays readable as text alone. Those are the heads that say
more than their ends: an end that redefines, an inline payload declaration
(`flow of x : P from a to b`), or a satisfy that declares a name of its own
(`satisfy s : R by v`). A payload declaration is still rebuilt from the graph
alone, from the `PayloadFeature` the flow owns.
Converting such an element from a graph that carries no `sysx:sourceText` is
reported, not guessed. A graph that relates ends but gives no form at all is
reported the same way (`export_test.go:TestEndsWithoutTheirFormAreReported`).

**The body of such a head is mapped like any other body.** `sysx:sourceText`
carries the head's own lines and `sysx:sourceTail` the closing ones, as for any
member with a body (see [Source text](#source-text)), and the members written in the
body (`interface seam connect w.outp to r.inp { attribute coupling : C = C::x; }`)
are elements of their own, owned through `sysml:ownedMember`,
`sysml:ownedFeature` and their membership with a `sysx:memberIndex`, with
`sysx:hasBody` stating that a body was written. The same holds for the body an
action's `first a then b { … }` or `then b { … }` carries. The decoder writes
the body from those members whether or not the graph carries the head's text.

Tests: `export_test.go:TestEndBindingHeadsComeBackFromTheGraphAlone`,
`TestEndBindingBodiesComeBackFromTheGraphAlone` and
`TestBehavioralHeadsComeBackFromTheGraphAlone` strip `sysx:sourceText` from the
graph, write the notation back from the mapping alone, and convert it again.
The second graph must equal the first up to the text triples, which is what
proves the second hop loses nothing. `TestBindingEndsAreStatedAsStructure` covers the ends themselves.

**A succession carries its two ends.** Every succession is one node naming
the members it sequences, whether it was written as its own member
(`succession first a then b;`) or attached to one (`then action b : B;`, which
the parser desugars to the same edge). Its ends are the two `sysml:ReferenceUsage`
elements an `sysml:EndFeatureMembership` each owns (SysML.xtext `TargetSuccession`):
the `then` form's first end is the *empty source end* — a `ReferenceUsage` with
`sysml:isEnd` and no `ReferenceSubsetting`, since the notation names no feature
for it — and the second reference-subsets the member the `then` sequences to,
so the order a model declares survives
the hop:

```turtle
elmt:P__Move___402
    a sysml:SuccessionAsUsage ;
    sysx:endForm "then" ;
    sysml:targetFeature elmt:P__Move__c ;
    sysx:sourceMember elmt:P__Move__a .
```

A `then` that names neither end writes `sysx:sourceMember` and
`sysx:targetMember` instead, pointing at the members it sequences, since the
notation gives them no name. That is what carries a `then` beside a member
the notation leaves unnamed (`then send Show(x) to screen;`, a state's
`entry; then s1;`), the shape the parser used to warn about
(`unnamed-succession-end`) and the encoder used to refuse. Both ends are
positions in one body, so writing them back is exact: the source end is the
member before the succession, and a target that *is* that preceding member is
the declaration the `then` was written ahead of.

The member a `then` sequences from is the one the parser gives it: the nearest
feature before it that is not a connector or a transition. A member that is not
a feature — a `doc`, a `comment`, a `rep`, an `import`, an `alias`, a nested
definition or `package`, a `multiplicity` declaration — declares
nothing a succession can run from, so a `then` written after one is read past it. A connector of any kind, named or not
(`connect p to q;`, `interface i connect …`, `allocate`, `bind`, `flow`,
`succession`), and a transition relate other members rather than declaring one,
so those are read past too, an action body's `first a then b;` among them: it is
`succession first a then b;` with its optional keyword left out (§7.13.5), where the one-ended
`first a;` marks an occurrence and is the source. An `attribute`, a `part`, an `action`, a
metadata usage or any other feature is the source. This is the pilot
implementation's rule (`UsageUtil.getPreviousFeature`, which walks back over
every owned member that is not a Feature). Skipping the non-feature members is
also the literal reading of SysML v2 §7.17.4, which describes the source as
"the nearest occurrence lexically previous to the `then`, skipping over any
intervening non-occurrence usages" — a `doc` or an import is not a usage at
all. The connector part of the rule follows the pilot where that text is
underdetermined: read literally it would sequence from a connection (an
occurrence usage) and read past an attribute (not one), the opposite of the
pilot on both counts, and §8.3.13.6 `SuccessionAsUsage` states no constraint for
the implied source (OMG issue SYSML21-171 records the omission). A flow that
connects no ends is no connector, and is the source: a `message`, whose `from`
and `to` name the events of the transfer, which it owns as parameters, rather
than end features (§7.16.2), and a `flow` stating neither end and declaring no `end` in its body, so `message m1
of M from p to q; then message m2 of M from q to p;` sequences from `m1`, as
the pilot's `UsageUtil.isMessage` has it. One part of the pilot's rule is not
followed: it resolves an `alias` of a feature to that feature, where this
implementation reads past the alias as §7.17.4 does. The writer folds a succession back into `then` by the same rule,
shared with the parser as `ast.IsSuccessionSource` (over `ast.UsageKind.IsEdge`
for the connector kinds and `ast.Usage.IsMessage` for the flows among them), so `action a; flow from a.x to b.x; then action b;`,
`action a; connect p to q; then action b;` and `action a; doc /* */ then action
b;` come back as written. The
source end is compared as the name the member answers to, which is what the
parser records: a `first a then b;` sequences from `a`, and a `perform walk;`
or `action redefines walk;` that declares no name of its own answers to `walk`
(KerML 7.3.4.5). A graph describing a position the notation cannot express —
sequencing from an earlier member, or from the connector, documentation or
definition the `then` is read past — is reported rather than written back
somewhere else (`export_test.go:TestUnnamedSuccessionEndComesBackFromTheGraph`,
`TestHalfNamedSuccessionInAGraphIsReported`,
`behavior_test.go:TestThenComesBackPastTheMembersTheParserSkips`,
`TestThenIsRefusedWhenTheGraphSequencesFromAnotherMember`,
`TestThenIsRefusedWhenTheGraphSequencesFromANonFeature`,
`TestThenSequencesFromAMessageBefore`). Reading the element form, which states
no source for a `then`, picks the source by the same rule (`normalizer.isMessage`;
`TestThenAfterAMessageThroughTheElementForm`). Turtle exported before this rule for
a `then` after a message records the member before the message as the source, a
position the notation no longer states, so it is refused: export the model again.

Every body that can carry a succession (definition, usage, action, state,
including a parallel state's regions, calculation and requirement) reads these
forms back as the same node, and on the fixtures a second conversion writes the
same Turtle byte for byte (`export_test.go:TestSuccessionRoundTripsInEveryBody`).
That is a statement about the fixtures, not the mapping: over the example corpus
the second hop reproduces the graph for all 365 files, but from
the source text they carry, which the corpus gate does not strip
([rdf-corpus-roundtrip.md](../project/rdf-corpus-roundtrip.md)). An end
whose name needs quotes (`first a then 'drive vehicle';`) is a reference to the
element like any other; the writer quotes the name as the notation requires.

**Conditions convert as their notation.** The members that express
a condition are carried, each as the `sysx:` metaclass named above with its
condition as `sysx:condition`: a constraint body's conditions (`assert`,
`assume`, a bare condition, and the `not` of `assert not …` as
`sysml:isNegated`), a nested `assert constraint [name] { … }`, a requirement's
`assume`/`require` members in both forms (the constraint they name, or a
`constraint` they declare, with or without a body) together with the declaration
of the constraint usage they own — `sysml:declaredName`, its specializations, `sysml:lowerBound`/`upperBound`
and `sysml:value` with its `default`/`:=` operator (`require #Goal constraint braked [1] = true;`) — and
`subject s : X;` as the `sysml:SubjectMembership` it declares. The `assert` prefixing a named usage
(`assert constraint c : C`) is carried as `sysx:declaredPrefix`. A member that
names its constraint — bare or qualified (`assume c;`, `require P::c;`,
`assert c;`) or by a feature chain (`require q.k;`) — is the reference form
(SysML.xtext `RequirementConstraintUsage`, `AssertConstraintUsage`): the
constraint usage owns a `sysml:ReferenceSubsetting` to the feature, or to the
chain feature of `q.k`, and states no `sysx:condition`. A graph that states one
inline is still read. The conditions
themselves are notation, with the limits stated above. The keyword-less condition
that closes a body is written bare, as a [result expression](#result-expressions)
is, because a name alone before a `;` (`ready;`) declares a kind-less feature rather
than referring to one — so `require constraint { ready }`, `assert constraint { not x }`
and `inv { a and b }` come back from the graph alone with the reference their
`sysml:FeatureReferenceExpression` states; a condition others follow keeps its `;`
(`condition_references` fixture, `condition_references_test.go`). An `assume`/`require`
member's `sysx:declaredKeyword`, when present, is `constraint`; any other value
is reported rather than the member written in a form the keyword did not state.
A member is written in one of these forms, so a graph stating an inline
`sysx:condition` together with facts of another form — a `constraint` keyword,
a body, a `sysml:references`, a name, specializations, a multiplicity or a
value — is reported rather than the condition written and the rest dropped.

The nodes in an action or state body are mapped under
[Behavior](#behavior), together with the shapes still refused there.

**A synonym keyword on a declaration with no name of its own is carried like a
named one.** `feature :>> x;`, `composite :>> e = v;`, `snapshot :>> start { … }`,
`timeslice :>> portionOfLife { … }`, `event m.start;`, `event occurrence e;`,
`assert constraint { … }`, `assert c { … }` and `assert not c;` all come back from
the graph alone: the portion, the event and the assertion are typed
(`sysml:portionKind`, `sysml:EventOccurrenceUsage`, `sysml:AssertConstraintUsage`
with `sysml:isNegated`), the occurrence or constraint an `event m.start` or
`assert c` names is its `sysml:references`, and KerML's `feature` is
`sysx:declaredKeyword` — see [What each element carries](#what-each-element-carries)
for how the decoder chooses the spelling. Reading back, the head is spelled from
the typed facts: `snapshot`/`timeslice` from the portion kind, `event` from the
metaclass or `sysml:isEvent`, `assert` from the metaclass with `not` from
`sysml:isNegated`, each as the kind keyword itself where `sysx:declaredKeyword`
says it was written so and as a modifier ahead of `occurrence`/`constraint`
otherwise. What is still refused is a keyword that takes a reference in place
of a name — `perform`, `exhibit`, a state's `entry`/`do`/`exit`, `event`,
`assert` — in a shape the notation cannot state. With neither a
`sysml:declaredName` nor a `sysml:references` the graph has nothing to put in
either of the keyword's two places, `perform a` and `perform action a`. With a
`sysml:declaredName` under `perform`, `exhibit`, `entry`/`do`/`exit` or `event`
the name has no place at all: `event e;` names the `e` it refers to, and the
declaration is spelled `event occurrence e;`, which the graph does not state.
Under `assert` a name is read only where a typing, specialization, `references`
clause or value follows it (`assert safe : Safe;`, which the parser reads as a
declaration), so a named assertion that nothing but a body or a multiplicity
follows — `assert c { … }`, `assert c[1]` — is refused rather than written as a
reference to a different constraint. The parser never produces these shapes
(`perform;` declares a feature named `perform`), so only a graph from another
tool, or one edited by hand, states them; the decoder's refusal names the
keyword and the fact at odds.

**A metadata annotation is carried structurally**, as described under [What
each element carries](#what-each-element-carries): its type, its `about`
targets, the sigil it was written with and its body's members as owned members
with their `sysml:value` expression trees, so `@Safety { level = 2; }` and
`#Safety part def Car;` come back from the graph alone. Four shapes are reported
rather than written, and only a graph from another tool can state them: a
metadata usage whose one `sysml:type` is a subject of another metaclass (a
`sysml:PartDefinition`, say — a literal type names an element the graph does not
define, so it is written as it is), a `#`
prefix carrying a name, an `about` clause or a body (the grammar's
`PrefixMetadataUsage` is the type alone, so the parser never produces one), a
`#` prefix owned by an element whose head has no prefix position (a state's
`entry` action, say), and a `#` prefix on a head kept as `sysx:sourceText`
(`#Safety connect x to y;`) whose text does not write it. `@Safety part def Car;` is not a prefix in the grammar —
`@` introduces a member of its own, so the parser reports the missing `;` or
`{` after `@Safety` — and it is refused at the parser, before conversion.

**A name declared twice in one namespace is not an element's identity.** The
first member with the name keeps the qualified name, as the language's own
naming rule fixes it, and each later one is identified by its position among
the owner's members — `Demo::Dup` then `Demo::@2` for two `part def Dup` at
positions 0 and 2 — the same address a member declared unnamed takes, stated
as `sysx:positionalName`. A member
declared unnamed but named by its naming feature (`part :>> engine;`,
`perform a;`) is `Demo::car::engine`, not `Demo::car::@0`, and a later member
deriving a name already taken is positioned like a later duplicate. Both
duplicates are `sysml:declaredName "Dup"`, each its own element with its own membership, and
the name resolution pass still reports the duplicate as a warning; SysML has
no reopening of a declaration within a namespace, so merge the declarations
into one (or rename) rather than rely on the position. A member named `'@2'`
has the distinct qualified name `Demo::'@2'`, while the later duplicate is
`Demo::@2`; quoting keeps the name and position from identifying the same
element.

A shorthand relationship declares no name of its own: the `result` in `bind result = x;`
and the `x` in `first x;` name the end the statement relates. Those elements are
therefore addressed by position (`sysx:memberIndex`) and the name is carried as a
reference. Without that they would collide with the member they name and the model
would be refused as a duplicate.

**Unsupported on the RDF input side**, each reported as an error naming the line or element:

- blank nodes and `[ ... ]` — every element must have a stable IRI
- RDF collections `( ... )` — order is carried by `sysx:memberIndex`
- an element with no `rdf:type`, or a metaclass outside the mapping, or several
  `rdf:type`s none of which is a subclass of all the others
- a reference whose IRI names no subject of the graph and whose id no subject
  carries as `sysml:elementId`; a dangling id is reported as such, never left
  as a silently unresolvable name
- a referenced element that states no address (`sysml:qualifiedName`,
  `sysx:mappingQualifiedName` or `sysx:positionalName`); the name is read from
  those properties, never recovered from the IRI, so a graph with foreign ids
  (UUIDs, say) converts exactly as long as it carries the names
- an element whose `sysml:owningNamespace` is not in the graph
- ownership that forms a cycle, leaving an element no root owns; printing walks
  down from the roots, so this would otherwise write an empty document
- Turtle syntax errors, reported with a line number
- literal shorthands (bare numbers and booleans); literals must be quoted,
  with an `xsd:` datatype where one applies
- a literal whose datatype its property does not take, or with a language tag.
  Every metamodel property the mapping reads as text is a `String`, so a name
  is a plain or `xsd:string` literal; `"3"^^xsd:integer` or `"x"@en` stated as
  one is a different term, not the name `3` or `x`, and is reported naming the
  literal and the subject that states it. The other properties take the
  datatypes the ontology gives them, so a plain string is refused there too:
  `xsd:boolean` for the flags and `sysx:hasBody`; `xsd:integer` or `xsd:int`
  for the `sysx:` indexes and the bounds; and for the `sysml:value` of a
  literal expression, by its class, `xsd:integer` or `xsd:int`
  (`LiteralInteger`), `xsd:decimal`, `owl:real`, `xsd:double` or `xsd:float`
  (`LiteralRational`), `xsd:boolean` (`LiteralBoolean`) or a string
  (`LiteralString`). A `sysx:Expression` literal is taken only where the
  mapping writes notation — a relationship target — never as a name
- a literal whose text is outside its datatype's lexical space
  (`"false"^^xsd:int`, `"yes"^^xsd:boolean`, `"1e3"^^xsd:decimal`): it is no
  term of that datatype, so it is reported rather than read as the text it
  spells, as is an `xsd:int` outside its 32-bit value space. `owl:real`, which
  names no lexical forms of its own, takes a finite `xsd:double`'s
- a current `sysx:memberIndex` that is negative or too large for the platform's
  `int`: it is a position the writer orders by, and one it cannot hold would
  otherwise be read as 0 and move the member to the front. The older
  `sysx:argumentIndex`, `sysx:endIndex`, `sysx:endRole` and `sysx:endName`
  terms are legacy-only and are no longer written; current `connectorEnd` and
  `ownedFeatureMembership` order comes from their `json:` collection
  annotations
- a subject stating a single-valued property twice with different objects —
  a body with two `sysx:resultExpression`s, an element with two
  `sysx:memberIndex`es, two `sysx:isNamespaceImport` flags or a
  `sysml:isDefault` stated both true and false: only one could be written, so
  the graph is refused naming both rather than the first being kept. Every
  `sysx:` property is single-valued but the members and parameters of a body,
  `sysx:deferredEvent` and `sysx:prefixMetadata`; the legacy
  `sysx:relatedFeature` end collection is no longer written; of
  the `sysml:` properties, the boolean `is…` flags and `sysml:portionKind`
  are. A triple stated twice is one triple to the graph, so only differing
  objects are a conflict
- a `sysml:isDefault` or `sysml:isInitial`, whether true or false, on a subject
  with no `sysml:value`: the flags spell the operator a feature value is
  written with (`default =`, `:=`), so without a value there is nothing to
  write them on

A graph that uses none of OpenSysML's `sysx:` properties (one produced by
another tool) converts as far as the mapping allows and errors on the first
element it cannot place, rather than emitting a model with elements missing.

## The API element form

An explicitly named API element-form `.json` file is converted to SysML notation before it is
loaded or validated. Diagnostic positions refer to that converted notation, not to positions in
the JSON document.

`sysml -convert api-json` (`%save model.json`, the service's `Convert` to or from
`api-json` or `json`) writes the graph above in the form the OMG SysML v2 API &
Services specification serves from its `/elements` endpoints: a JSON array of
element objects, one per graph subject in graph order, each with the metaclass as
`@type`, the element id as `@id`, and the metamodel's properties as keys. It is
not a second mapping. The Turtle path and this one build one graph (`ToRDF`) and
read back into one graph (`ToSysML`), so everything the sections above say about
metaclasses, identity, expressions, collections and limitations holds here
unchanged, and `ttl` ↔ `api-json` converts through the graph without touching
notation.

```json
[
  {
    "@type": "PartDefinition",
    "@id": "Vehicles__Wheel",
    "qualifiedName": "Vehicles::Wheel",
    "elementId": "Vehicles__Wheel",
    "sysx:memberIndex": 0,
    "owningNamespace": { "@id": "Vehicles" },
    "owner": { "@id": "Vehicles" },
    "owningRelationship": { "@id": "Vehicles__Wheel_om" },
    "owningMembership": { "@id": "Vehicles__Wheel_om" },
    "declaredName": "Wheel",
    "sysx:hasBody": true,
    "isAbstract": false,
    "isSufficient": false,
    "isImpliedIncluded": false,
    "isIndividual": false,
    "isVariation": false,
    "ownedMember": [
      { "@id": "Vehicles__Wheel__diameter" },
      { "@id": "Vehicles__Wheel__mass" }
    ],
    "sysx:sourceText": "    part def Wheel {\n",
    "sysx:sourceTail": "    }\n"
  }
]
```

**Booleans.** Every non-derived boolean attribute of the element's metaclass is
stated, `true` or `false` (the OMG API JSON shape: the pilot implementation's
writer serializes every non-derived structural feature whatever its value). The
graph states a flag only when true (`isComposite` and a `LiteralBoolean`'s
`value` aside), so the writer completes the absent ones with the value the graph
implies — the metaclass default from the ontology table (`isUnique` true, every
other flag false), or the flag another spelling of the graph carries:
`isVariable` from `sysx:declaredPrefix "var"`, `isSufficient` from `sysml:isAll`.
The graph itself states `isSufficient` on a connection, interface or allocation definition,
which is sufficient without a keyword (SysML v2.1 §8.3.13.3, `validateConnectionDefinitionIsSufficient`).
Derived booleans (`isReference`, `isLibraryElement`, `mayTimeVary`, …) are not
completed here; they are written as the graph states them or as their `derive*`
constraint defines them (below) — nor is a boolean whose
redefinition in the metaclass is derived (`isVariable` on a usage, redefined by
the derived `Usage::mayTimeVary`; the pilot implementation computes it there). The root element objects of
the document (the root `Namespace`, or the unowned roots when it is transparent)
carry `"sysx:statedDefaults": true`, the writer's provenance marker. Reading a
document that carries it, a non-derived boolean at the value the graph implies
is the writer's completion and states no triple, so the graph read back is the
graph written, triple for triple; `isComposite` and a `LiteralBoolean`'s `value`
are always read, as the graph always states them. A graph that itself states a
boolean at the implied value (`sysml:isAbstract false` written by hand) keeps
it: the element lists such members in `"sysx:explicitDefaults": [...]`, and the
reader takes them as the statements they are. Both keys are reserved for these
markers — a `sysx:statedDefaults` or `sysx:explicitDefaults` predicate in the
graph is never written as a fact. In the graph, `sysx:statedDefaults true` on any
element is the same provenance marker: it says the graph is this mapping's (see
the external element form, below).

**Derived properties.** The graph states a derived property only where the
notation's mapping has a reason to (`owner`, `owningNamespace`, a membership's
ends and names, an expression's `function` and `argument`); the OMG API JSON
shape states every derived property of the metaclass. The writer completes the
ones the metamodel evaluator (`internal/semantic/metamodel`) derives from the
graph and the library, each as its `derive*` constraint of KerML 1.1 §8.3 or
SysML 2.1 §8.4 defines it — `Element::isLibraryElement`, the element's `name`,
`shortName`, `owningMembership`, `owningNamespace` and `ownedElement`
(8.3.2.1.2), a membership's `memberElementId` and an owning membership's
`ownedMemberElementId`, `ownedMemberName` and `ownedMemberShortName`
(8.3.2.4.3, 8.3.2.4.8), a namespace's owned memberships, members and imports
(8.3.2.4.5), a type's `isConjugated`, `multiplicity` and owned specializations,
feature memberships, features and conjugator (8.3.3.1.10), a feature's
`owningType`, `owningFeatureMembership`, `featureTarget`, `featuringType`,
`type` and owned typings, subsettings, redefinitions, chainings (8.3.3.3.4), a
step's `behavior` and an expression's `function` and `result` (8.3.4.6.3,
8.3.4.7.3), a multiplicity range's `bound` (8.3.4.11.2), and in SysML a usage's
`isReference` (`not isComposite`, 8.3.6.4, so a composite usage states `false`), a usage's
and definition's owning, defining and nested/owned usage collections, the
requirement, case, state, send/accept and flow properties their §8.4
constraints derive — and lists the keys it completed on the element in
`"sysx:completedProperties": [...]`; a property the graph states is written as
stated and not listed. A feature's `featuringType` reads the standalone
`featuring` declarations of the written documents too: a featuring type a
document that is not written declares is written by its id, after the feature's
own `featured by` types, and a declaration in a document that is not written
adds nothing, as a comment `about` the element in one adds none. A nested
feature keeps its owning type after such a type, stated inline or standalone;
a featuring type whose name does not resolve is left out, as its TypeFeaturing
leaves it out, and the owning type is still written. A
standard-library element is not written with a model, so the model's
`featuring` of a library feature is written as its TypeFeaturing alone;
`GetElementProperties` answers the library feature from its library document's
form and adds the types the model's `featuring` declarations give it
(KerML 8.3.3.3.4). A membership's and an import's `visibility` the graph
leaves at the metamodel default is completed at it (`public`, 8.3.2.4.3;
`private`, 8.3.2.4.2) and listed the same way. The inherited-member family
(`inheritedMembership`, `feature`, `featureMembership`, `inheritedFeature`,
`directedFeature`, `input`, `output`, a type's `membership` and `member`, a
usage's or definition's `usage` and `directedUsage`) is completed from the
semantic model's inheritance table, which supplies the non-private memberships
of the general types the graph does not describe — the explicit and implied
library bases — with redefined features removed (8.3.3.1.10). An element whose
implied bases the metaclass alone does not determine (an expression, its result
feature, a multiplicity range, a nested usage's implied subsettings) inherits
only what the graph states for it. Reading, a listed property is
the writer's completion and states no triple, so the graph read back is the
graph written; a property no list names — in a document another writer
produced, or one this list was stripped from — is the statement it looks like. The compact form's `omit_derived` leaves the completed
properties out with the other derived ones, and the list with them. The key is
reserved like the two above: a `sysx:completedProperties` predicate in the
graph is never written as a fact. A graph that is already an external writer's
element form (one stating `isImpliedIncluded` and `sysx:statedDefaults` nowhere)
is written as it is: nothing is completed and no marker is set, so the document
reads back through the external path exactly as before. A document without the marker
reads as before: every stated boolean is a triple, and a document that omits its
false flags (an older export, a compact form) reads as it always did. The marker
is also what tells this mapping's documents from an external writer's element form,
which states `Element::isImpliedIncluded` on its elements and carries no marker
(see the toolkit's own JSON, below). The test does not rest on what this mapping
leaves unstated: an element of a marked document that states `isImpliedIncluded`
as a triple (`true`, or a listed explicit default) is read with
`sysx:statedDefaults true` beside it, so the graph, and the Turtle written from
it, stay this mapping's.

How each part of the graph is spelled:

| Graph | Element form |
|-------|--------------|
| `rdf:type sysml:PartDefinition` | `"@type": "PartDefinition"`; a metaclass of this project's own (`sysx:Pseudostate`, …) keeps its prefix, `"@type": "sysx:Pseudostate"` |
| The subject's IRI | `"@id"`: the id after the final `:` of an `elmt:` or `expr:` IRI, with its project qualifier where the IRI has one (`Interop:Vehicles__Wheel`) — the same spelling the collection annotations use |
| A `sysml:` property | the bare property name as key, in triple order |
| A `sysx:` property | `"sysx:<name>"` as key |
| The `urn:sysmlv2:annotation:json:` annotation of a collection | nothing of its own — it decides that the property it annotates is an array |
| An IRI object | `{"@id": <id>}`, the id spelled from the subject as above |
| An `xsd:boolean`, `xsd:integer`, `xsd:decimal`/`xsd:double` literal | a JSON boolean or number; a real whose lexical form JSON cannot spell is given the digits it needs (`.1` → `0.1`, `5.` → `5.0`), and `INF` or `NaN` is refused; a literal in another datatype (`xsd:float`, `xsd:int`, `owl:real`, a `xsd:double` without an exponent) is refused, since the form carries no datatype and the reader would restore a different one |
| A plain literal (and, on the properties that carry it, expression text) | a JSON string; a literal in any other datatype is refused |
| A name literal on an object property | `{"@ref": <name>}` — sysml-toolkit's spelling of a target the writer could not resolve, read back as the same name literal |
| A `sysml:` property the metamodel declares multi-valued (unbounded upper) | an array of however many values the graph states, in the order the annotation records or in triple order when no annotation states it |
| A `sysml:` property stated more than once with no annotation, that the metamodel declares single-valued | refused, since the graph does not say which order the values have |
| A `sysx:` property stated more than once | an array, in triple order |

Reading is the inverse, and refuses rather than guesses: the document is one
element object or an array of them; every object carries a non-empty `@id` and a
`@type`, no `@id` occurs twice, no `@` key other than those two is accepted, no key
or `@type` is in a prefix other than the bare `sysml:` names and `sysx:`, an object
value is a reference `{"@id": …}` or a `{"@ref": <name>}` — sysml-toolkit's
spelling of a target it could not resolve, which reads as the name literal the
mapping writes for a name-valued reference — and an array holds no array and no
`null`. A `null` value states no triple. A stated boolean that is only the
writer's completion (below) states no triple either. An array on a `sysml:` property becomes
the repeated triples and the collection annotation the Turtle path would have
written, so the graph read from the JSON form is the graph the Turtle form parses
to, triple for triple. An `@id` is resolved within the subject's project scope, or
by the `<qualifier>:<id>` it spells; an id in the expression grammar
([Expressions](#expressions)) whose parent is a document element, carrying no
`qualifiedName`, is an `expr:` node when its metaclass is one the mapping mints
directly under a declaration — an expression class, the end feature of a
connector, or a reference subsetting — or when its parent is itself an `expr:`
node or an expression-class element. A membership id
(`_om`) follows the node it owns, and any other element spelled that way is an
ordinary element. The form carries no namespace of its own, so this is a reading
of the id.

### The root namespace

The pilot implementation serializes every document as an unnamed top-level
`Namespace` with no `owningRelationship`, whose `OwningMembership`s own the
document's top-level packages (the head of any `.kermlx`). The element form
writes the same: an unnamed `sysml:Namespace` first in the array, one
`OwningMembership` per top-level element, and each top-level element's
`owningRelationship`, `owningMembership`, `owningNamespace` and `owner`
pointing back at them. A model converted from several documents is several
texts, each a `RootNamespace` of its own in the grammar, so it gets one such
namespace per document (by `sysx:sourceDocument`), all first in the array, in
the order the documents were given. The ids are derived, never declared, so they are the
same on every run: in the `qualified` form the namespace is the first
top-level element's id with `_ns` appended and each membership the member's
id with `_om`, the suffix every other owning membership uses; in the `uuid`
form both are UUIDv5 names in the same namespace the top-level element's
uuid is minted in, so a document's ids are stable across the two forms and
across re-exports. Encoded names cannot spell either suffix, but a document
read from another writer may already use any id, so a suffix is repeated
(`P_ns_ns`, `P_om_om`) until it names a subject the graph does not hold; the
choice depends only on the graph, so it too is the same on every run.

The Turtle form does not carry the wrapper. Turtle is this mapping's own
notation round-trip carrier, and its root subjects are the document's own
packages; adding a subject the notation has no spelling for would change
every `.ttl` golden and the corpus ratchet for no reader that wants it. The
identity gate over the pilot library (`tests/identity`) pins the ids of
named library elements, which the wrapper does not touch. The reader treats
the wrapper as transparent in both directions: an unnamed, unowned
`Namespace` whose only content is `OwningMembership`s of top-level elements
is stripped before the graph converts to notation, whether the toolkit or
this mapping wrote it, so notation → `api-json` → notation is byte-identical.
A root namespace that carries a name, an owner or members of its own is an
ordinary element and is kept.

Two readings are decided by the graph rather than the JSON, and are worth knowing:

- **Multi-valued properties are arrays; single-valued ones are objects or
  scalars.** The element form's property shape follows the metamodel's upper
  multiplicity (`SysML.ecore` `upperBound="-1"` in the generated
  `internal/translate/rdf/ontology` table): `ownedMember` with one value is
  `[{"@id": …}]`, `owningRelationship` is `{"@id": …}`. The `json:`
  annotation still fixes member order where the graph states it. The reader
  accepts both shapes and records the annotation only for two members or more,
  so a one-member array reads back to the same graph Turtle produces. What the
  SysML v2 API's own commit path serves back for
  the elements this form posts is measured, not assumed: the opt-in
  `TestFlexoInterop` harness posts them as `DataVersion` payloads and reports the
  elements and properties the service returns beside those the Turtle graph-load
  path returns (the same set on the reference fixture, the `sysx:` properties
  excepted, which the service drops on both paths).
- **A string on a reference-valued property is a name or an expression.** The
  encoder writes an unresolved target as its name (`"type": "Real"`) and a
  computed one as expression text; JSON has one string for both. On the
  properties the encoder writes expression text on (`type`, `general`,
  `memberElement`, the connector ends and their subsetting) a string that does not
  parse as a name is expression text; on every other property it is a name.

Interchange with sysml-toolkit (the Open-MBEE Rust toolkit) runs both ways.
The mapping materializes the same relationship elements the toolkit emits
(`FeatureTyping`, `Subclassification`, `Redefinition`, `Subsetting`,
`ReferenceSubsetting`, `MultiplicityRange`,
`ConjugatedPortDefinition`/`PortConjugation`, the `ParameterMembership`,
`FeatureValue` and `ReturnParameterMembership` structure of every expression,
the `Membership` an expression referent is carried by — the table above) and
writes the same unnamed root `Namespace` with its `OwningMembership` (see
[The root namespace](#the-root-namespace)), so the toolkit's lifter reads this
form's output back to the notation it came from. A conjugate has
no `declaredName` and no `declaredShortName`: `~P` is the `name` its
`effectiveName()` derives from a named original (SysML v2.1 §8.3.12.2), and the
conjugate of an unnamed one is addressed as `<owner>::@conjugated`. The
per-`@type` element
counts of the two still differ where the toolkit's own JSON is sparser than
the metamodel: it writes no `ReturnParameterMembership` for an expression
whose result is unused, and
writes a `sysml:CaseDefinition` where an `analysis def` is an
`AnalysisCaseDefinition`. What the toolkit does not
read are the `sysx:` extension metaclasses listed above, and one place where
its lifter is narrower than the metamodel and this mapping keeps the spec's
shape: the toolkit names a referent only by qualified name, so a referent
that is an anonymous owned element prints as that element's id with a
`cannot name reference target` warning. That is a body argument
(`cars->select { in c; c.mass > m }`), which is, as in the pilot's XMI, a
`FeatureReferenceExpression` whose referent is the anonymous `Expression` it
owns through a `FeatureMembership`; and a connector end written as a chain
(`connect lv.payload to cm.dock`), whose end feature subsets the unnamed
`Feature` owning the `FeatureChaining`s (KerML 1.0 § 8.3.3.3.5
`FeatureChaining`), so the toolkit prints `end ref ::> <id>` instead of the chain.
Two shapes this mapping writes are sparser than the toolkit's lifter needs:
`entry;` is the `StateSubactionMembership` alone, with no empty `ActionUsage`
under it, and a `then` succession carries its positional source as
`sysx:sourceMember` rather than as an end feature with an implied
`ReferenceSubsetting`, so the toolkit prints the state without its `entry;`
and the succession without a source.

The toolkit's own JSON — `convert --to compact-json` or `--to full-json` —
reads into the same graph through `ReadAPIJSON` and converts to notation like
any graph this mapping holds:

- **Both forms decode identically.** `full-json` states every property of an
  element the compact form collapses onto its owner (`type` on a usage for
  the `FeatureTyping` element, `isImpliedIncluded`, the membership ends), so
  the reader derives the collapsed spelling back. A document is read this
  way when its elements state `isImpliedIncluded` and it carries no
  `sysx:statedDefaults` marker, neither on a root element object of the
  document nor as a triple of the graph: that is an external writer's element
  form, and the marker, not the absence of the flag, is what this mapping's
  own graph is known by. Then: a `sysml:FeatureTyping`
  stating nothing the collapsed `type` edge does not already say contributes
  its ends and is then elementless, an `isImpliedIncluded` element drops the
  stated defaults (`isEnd`, `isReference`, `mayTimeVary`, …) its owner's
  spelling never writes, and the resulting graph is the graph a compact
  document produces — compact and full of one model convert to byte-identical
  notation.
- **A name that resolves to nothing is kept, not dropped.** The interchange form
  has no place for a name: a reference is an `{"@id": …}`. Where the notation
  names an element the model does not hold, the relationship refers to the id
  that name mints (`unresolved:`-derived) and owns a `TextualRepresentation`
  whose `language` is `x-sysmlv2-unresolved-reference` and whose `body` is the
  name as written. This holds for the member an alias or an expression names,
  a feature chain's segment, the type of a `FeatureTyping`, the general type
  of a `Specialization` or `Subclassification`, the feature a `Subsetting`,
  `Redefinition` or `ReferenceSubsetting` names, the namespace or
  membership an import or an `expose` names, the type a `Disjoining`,
  `Unioning`, `Intersecting`, `Differencing`, `Conjugation` or
  `TypeFeaturing` names, each client and supplier of a `Dependency`, the
  conjugate a `ConjugatedPortTyping` names (carried as the `~P` written for
  it), and both ends of a relationship written keyword-first
  (`subtype A specializes B;`). A relationship stating several such names owns
  one `TextualRepresentation` for each. The reader writes the name back, so
  `feature urls : URL;` and `import Missing::*;` read back as written.
  The property an expression derives from such a member (`referent`,
  `targetFeature`, `function`, `referencedElement`, `instantiatedType`)
  refers to the same minted id as the member, not to a library element that
  happens to share the name. A `ConstructorExpression`'s member is the type it
  instantiates; the `function` stated beside it is derived from that type and
  is not read as the callee.
- **A derived property the model does not determine is left out.** The
  interchange form states every derived property of an element, an empty one
  as `[]` or `null`. Where the value hangs on a name that resolves to nothing
  (`part p : Missing;`, `part q :> p, Gone;`) there is no value to derive, and
  the property is absent rather than written as if derived, although the
  normative schema requires it: `type` and the `definition` properties of
  such a usage, and of the usages that subset, redefine or reference it. The
  schema gate counts the models that name an element they do not declare
  apart from the others (`unresolvedModels` in its baselines).
- **No implied type is written.** `Feature::type` is the types of the
  feature's typings and of the features it subsets, redefines or references
  (KerML 8.3.3.3.4 `deriveFeatureType`), read from the relationships the form
  holds. Without `-include-implied` it holds no implied one
  (`isImpliedIncluded` is `false` on every element, KerML 8.3.2.1.2), so
  `part v;` states `"type": []` and so does `part u :> v;`, a redefinition
  of `v`, a reference to it, and the ends of `first a then b;` between two
  untyped actions; the `Parts::Part` an implied subsetting of `Parts::parts`
  would add (SysML 8.4.7.2) is stated only with `-include-implied`.
- **The root `Namespace` is transparent.** The toolkit wraps the document in
  a root `Namespace` and one `OwningMembership`; the reader strips both, so a
  `package P { … }` comes back without a synthetic wrapper.
- **A `{"@ref": <name>}` target is the unresolved name it spells**, matching
  the name literal this form writes for the same case, and the dangling IRI a
  full document uses for the same target (`unresolved:`-derived, recoverable
  from the reference's `x-sysmlv2-unresolved-reference` textual annotation)
  reads as the same name.
- **A succession from a nameless or derived member is written by position.**
  The toolkit resolves the source end of `entry; then idle;` to the empty
  `ActionUsage` the `entry` membership owns, which no `first` clause could
  name; a source that is the member written before the succession — or the
  action a nameless `entry;`/`do;`/`exit;` membership owns — comes back as
  `then idle;` beside it (SysML v2 1.0 § 7.17.4), the way a source the
  toolkit leaves unresolved already does. An end the toolkit reaches only
  through an implied `ReferenceSubsetting` (`isImplied`) was never written,
  so `then done;` after a named action stays `then done;` rather than
  `succession first a then done;`, and a `then` whose target the toolkit
  likewise derived is attached to the declaration beside it (`then action
  step2;`), while a written target beside its declaration stays `then idle;
  state idle;`.
- **Ends the notation alone cannot place are refused.** Where a member's two
  collapsed ends disagree, or an element names no owner it can sit under,
  `-convert sysml` fails rather than guesses a position.
- **uuid ids are derived, not declared.** A document whose `@id`s are the
  `-id uuid` form's name-based uuids reads back to the same notation, the ids
  implied as in the default form; only an id that does not match the
  derivation stays a declared `@ElementId` annotation.

The per-file ratchet over `examples/` runs for this form too:
`TestExamplesSweep` in `tests/corpus` (verdicts in `roundtrip_test.go`) converts each
model notation → `api-json` → notation → `api-json` and pins the verdict in
`testdata/api_json_roundtrip_expected.txt`
([rdf-corpus-roundtrip.md](../project/rdf-corpus-roundtrip.md)). Its verdicts
are the Turtle gate's for every file but two, whose `.1` reals JSON respells as
`0.1` (`graph-diff`).

### Implied relationships

By default the output holds the relationships a model writes. The semantic
constraints of KerML 8.4 and SysML 8.4 imply more (the specialization of
`Parts::Part` by every part definition, the binding connector of a feature
value), and KerML 8.3.2.1 lets a model include them as elements:
`Relationship::isImplied` is true of each, and `Element::isImpliedIncluded` says
of an element that its implied relationships are present. `sysml -convert ttl
-include-implied` (and `api-json`; `convert.Options.IncludeImplied` in process)
writes a model in the notation that way:

- every implied specialization (Subclassification, FeatureTyping, Subsetting,
  ReferenceSubsetting, CrossSubsetting), Redefinition and TypeFeaturing is an
  element owned by the element it is implied of, after its written
  relationships, stating `isImplied true`;
- an implied binding connector, its two ends, the chains the ends reference and
  the memberships that own them are elements too, each relationship among them
  (the memberships, the ends' ReferenceSubsettings, a chain's FeatureChainings)
  stating `isImplied true`;
- every element of the model states `isImpliedIncluded true`, and in Turtle
  `sysx:statedDefaults true` beside it, so the graph reads as this mapping's and
  not as an external writer's element form (§ The API element form).

The relationships are the ones name resolution, inheritance, the derived
properties and reflection already use (`Model.ImpliedRelationships`,
`Model.ImpliedMemberships`); nothing is computed for the output alone. A set is
never partial: an implied relationship of an element the output does not write
fails the conversion, naming the element's position. That happens where
reflection holds an element the default output has no form for: seen at some
filter conditions (`[@T]`, `filter @T and …`), bare action parameters (`in a;`)
and successions to control nodes (`first a then join1;`).
An `@ElementId` or `@ProjectRef` annotation is written as an id or a project
scope and not as an element, so nothing is included for it; in a graph of more
than one project scope an included element carries the scope qualifier of the
element it belongs to.

An included element's id extends the id of the element it belongs to:
`_impliedspecialization<n>`, `_impliedtyping<n>`, `_impliedsubsetting<n>`,
`_impliedreference<n>`, `_impliedcrossing<n>`, `_impliedredefinition<n>`,
`_impliedfeaturing<n>` and `_impliedchaining<n>` for the n-th implied
relationship of that kind, `_heldbinding<n>`, `_heldend<n>`, `_heldchain<n>`,
`_heldtarget<n>` and `_heldsnapshots<n>` for an element held for one, and the
usual `_om` for its owning membership. With `-id uuid` the id is the UUIDv5 of
that extended name under the owner's namespace, like every other minted id. A
written element keeps the id it has without the option. For

```sysml
package P {
    part def A;
    part a : A;
}
```

the Turtle gains, among the elements for `a`:

```turtle
elmt:P__A
    sysml:ownedRelationship elmt:P__A_impliedspecialization0 ;
    sysml:ownedSpecialization elmt:P__A_impliedspecialization0 ;
    sysml:ownedSubclassification elmt:P__A_impliedspecialization0 ;
    sysml:isImpliedIncluded "true"^^xsd:boolean ;
    sysx:statedDefaults "true"^^xsd:boolean .

elmt:P__A_impliedspecialization0
    a sysml:Subclassification ;
    sysml:elementId "P__A_impliedspecialization0" ;
    sysml:isImplied "true"^^xsd:boolean ;
    sysml:isImpliedIncluded "true"^^xsd:boolean ;
    sysml:owningRelatedElement elmt:P__A ;
    sysml:subclassifier elmt:P__A ;
    sysml:superclassifier <urn:sysmlv2:element:0774a545-39e3-5bc1-9607-63beabc6bf65> ;
    sysx:statedDefaults "true"^^xsd:boolean .
```

(`0774a545-…` is `Parts::Part`), and the API element form the same two elements
with `"isImplied": true` and `"isImpliedIncluded": true`.

Reading such output back, Turtle or API JSON, gives the model as written: the
textual notation has no form for an implied relationship, and one written as
`:>` would read back as authored, so the implied relationships and the elements
held for them are left out and a notice says so. `-convert sysml
-include-implied` gives the same notice. Converting the result again with the
option reproduces the included output. Converting to the notation a graph in
which an element owns a relationship stating `isImplied` without stating
`isImpliedIncluded` is refused (`validateElementIsImpliedIncluded`, KerML
8.3.2.1.2); a conversion between Turtle and API JSON does not check it and
writes such a graph as it stands.

#### The inclusion record

Nothing in an included relationship says why it is there, and the metamodel has
no property for it. With `-o` naming a file, the run therefore writes a second
file beside it, `<output>.prov.ttl` (`convert.Options.InclusionRecord` in
process): a [PROV-O](https://www.w3.org/TR/prov-o/) document in Turtle that
describes the run and is bound to the output by digest. Its terms beyond PROV-O
and Dublin Core are `osprov:` (`urn:opensysml:provenance:`).

| Subject | States |
|---------|--------|
| the run (`prov:Activity`, `osprov:ImpliedInclusion`), one per record | `prov:used` the written model, the standard library and the two specifications; `prov:wasAssociatedWith` the tool |
| the tool (`prov:SoftwareAgent`) | `rdfs:label`, `osprov:version` |
| the written model (`osprov:WrittenModel`) | `osprov:digest`; `prov:wasDerivedFrom` each source document (`osprov:SourceDocument`: `rdfs:label` its name, `osprov:digest` of its bytes) |
| the standard library (`osprov:StandardLibrary`) | `osprov:version`, the digest of the bundled library set |
| KerML and SysML (`osprov:Specification`) | `rdfs:label`, `osprov:version`, `osprov:pilotTag` (the pilot release the constraint tables were read at) |
| the output (`osprov:IncludingExport`) | `osprov:digest` of its bytes, `osprov:format` (`ttl` or `api-json`), `prov:wasGeneratedBy` the run, `prov:wasDerivedFrom` the written model |
| the relationship set (`prov:Collection`, `osprov:ImpliedRelationshipSet`) | `osprov:digest`, `prov:wasGeneratedBy` the run, `prov:wasDerivedFrom` the written model, `prov:hadMember` each included relationship |
| each included relationship, under the IRI the output reads back with | `dcterms:identifier` (its `elementId`), `osprov:semanticConstraint` (the `check…` constraint of KerML 8.4 or SysML 8.4 that requires it) or `osprov:specificationClause` (the clause that requires it, where the specification names no constraint), exactly one of the two, `osprov:specification`, `osprov:constrainedElement` (the written element the constraint is stated of) |

Every implied relationship has an entry, and so does every relationship among
the elements held for one (a membership, the reference subsetting of a connector
end), under the constraint that requires the relationship it is held for. A
relationship neither a constraint nor a clause accounts for fails the conversion
instead of being recorded without a reason.

One relationship is required by prose alone. The source end of a `then`
succession refers to the occurrence usage before it through an implied
`ReferenceSubsetting`, which SysML requires in 7.17.4 (Succession Shorthands)
and names no constraint for; its entry states that clause, of the succession.
The same reference under a `TransitionUsage` is recorded under
`checkTransitionUsageSuccessionSourceSpecialization`, of the transition. A
record whose entry states neither a constraint nor a clause, or both, does not
parse or verify.

The digests are `sha256:` and hexadecimal. That of the output is over its bytes.
The other two are over the statements the output reads back as, each as a
canonical N-Triples line, sorted: the written model is what remains when the
included relationships, the elements held for them and the inclusion markers
are left out (the same statements the reader keeps), and the relationship set is
the rest. A reader can therefore tell a re-serialized output (the output digest
differs, the other two hold) from one whose model or whose included set changed.
`export.ParseInclusionRecord` reads a record and `InclusionRecord.Verify` checks
an output against it, naming the part that differs. The record carries no
timestamp and no signature: the same model, library and tool write the same
record. What a reader does with a record that no longer matches is under
[Reading an included export](#reading-an-included-export). Output to stdout or to something that is not a file has nothing to write
the record beside; a notice says the record was not written.

The record and the `-library-references` table are staged while the output is
and put in place once the output is: a run that cannot write one of them writes
no output, and a run that cannot write its output leaves both as they were. A
later conversion to the same `-o` file that includes no implied relationship
removes the record the earlier one left beside it and says so, since the record
would describe an output that is no longer there. It keeps the record where the
new output still passes `InclusionRecord.VerifyModel`: an included Turtle
output converted to Turtle again is the same model. The digests of the written
model and of the relationship set are the identity of what a record describes;
the digest of the output's bytes, which `Verify` checks as well, is advisory,
and reading does not check it, so a kept record may state a bytes digest
the output written again no longer has. A file of that name that
does not parse as an inclusion record is left alone, and one larger than 64 MiB
refuses the conversion rather than being read, or being written over by a
conversion that includes implied relationships; a link of that name counts as
the file it leads to, for the size and for what a conversion that includes them
writes over. A record or a table that is a
writable file in a directory taking no new file is written in place once the
output is, as the output itself is there. `-stdlib -include-implied` writes the
library's record beside its `-o` file the same way.

#### Reading an included export

`sysml -convert` of a Turtle or API JSON file that includes implied
relationships reads the record beside it, `<input>.prov.ttl`
(`convert.Options.Inclusion` in process), and accepts the input without a word
where the record vouches for it (`InclusionRecord.Current`):

| The record states | The input is accepted when |
|-------------------|----------------------------|
| `osprov:format` | it is the form the input is read as |
| the digest of the written model, the digest of the relationship set, and its members | the input reads back as the same statements (`VerifyModel`) |
| the standard library's version | it is the bundled library's |
| the pilot release, and each entry's specification version | they are the ones this build reads its constraint tables at |
| the tool and its version | they are the tool reading |

The digest of the output's bytes is not checked, so a re-serialized export
keeps its record. The record of an input reached through a link is beside the
file the link leads to, where writing put it. An input with no record (a file
with none beside it, or standard input), a record that cannot be read (no
permission, larger than 64 MiB) or does not parse, or one that fails a row
above is unverified; none of these touches an input that includes no implied
relationship. By default the model is then analyzed again: the input is converted
to the notation, which leaves the included relationships out, the notation is
converted back with them included, in the id form the written model reads back
in, and the statements inclusion added are compared with the input's, element
by element: those of each added element and those a written element makes of
one (the owner's `ownedRelationship`, its `isImpliedIncluded`). A warning names
why the input is unverified and says either that the model implies the same
relationships or which elements differ: one the model implies statements of and
the input makes none, one the input includes statements of and the model implies
none, one both state differently. The first 20 are listed and the rest counted.
The output is written from the input as it stands either way; the comparison
reports and does not repair. A model that cannot be analyzed again, because it
does not convert to the notation, is reported as not compared, and the
conversion goes on.

`-refuse-unverified-implied` refuses an unverified input instead, before
anything is written. It applies to a Turtle or API JSON input file or standard
input, and is refused for a notation input and for a repository branch, which
has no file to keep a record beside. An input that includes no implied
relationship is read as before with or without the option. An export another
writer made is checked the same way: any element stating `isImpliedIncluded`
true, or relationship stating `isImplied` true, makes the input one that
includes them, with or without this mapping's `sysx:statedDefaults` marker, and
with no record it is analyzed again or refused. The service, the REPL and the
MCP tools ask for no check.

`-interchange` refuses the option, and a graph written with it (Turtle or API
JSON converted again). Its document leaves out the `sysx:` keys, the
marker of this mapping among them, so it would read back as an external writer's
element form with the implied relationships kept as authored. How such a
document is to be read is a later step.

Two things to know about agreement with reflection. In the default output,
reflection answers derived values that rest on implied relationships (a part
usage's `type` through its implied subsetting) while the output leaves the
completion out; KerML and SysML §8.3.1 allow the difference: "the computed
values of derived properties may depend on whether implied relationships are
included in the model or not". With the option on, reflection and the output
are meant to agree in full, and that agreement is measured
(`OPENSYSML_STRUCTURE_DIFFERENTIAL_INCLUDE_IMPLIED=1 go test ./internal/translate/export -run TestSymbolStructureMatchesGraphStructure`)
but not yet gated: differences remain. The option applies to a model in the
notation; the service and the client libraries do not take it yet.

## The ontology profile

`sysml -convert ttl -rdf-profile ontology` writes the same graph in the convention of the
SysML v2 OWL ontology ([Open-MBEE/sysmlv2-rdf-ontology](https://github.com/Open-MBEE/sysmlv2-rdf-ontology)).
The ontology uses the namespace this mapping does and names each metaclass as this mapping does;
it differs in the properties, each of which it qualifies by the metaclass that declares it. One
graph cannot hold both conventions, so the profile is a second output selected by the flag, and
the default, `-rdf-profile flexo`, is the mapping the rest of this page describes.

| Default profile | Ontology profile | When |
|---|---|---|
| `sysml:declaredName` | `sysml:Element_declaredName` | The metamodel declares the property on the subject's metaclass or an ancestor of it, and the object is of the property's kind (an element for an object property, a literal for a datatype property). |
| `sysml:type` on a `Feature` | `sysml:Feature_type` | One of the 58 names more than one metaclass declares: the subject's metaclass picks the declaration, the most specific one that applies. |
| `sysml:type` on a `FeatureTyping` | `sysml:FeatureTyping_type` | The same name on another metaclass. |
| `sysml:specializes` | `sysx:flexo_specializes` | The ontology has no property for the statement: no metaclass declares the name, the subject's metaclass is outside the property's domain, the object is a name written as a literal where the property ranges over elements, or the subject's class is one of this mapping's own (`sysx:Note`). |

Every statement of the default graph is in the profile once; only predicates change. `rdf:type`
and the statements already in the `sysx:` namespace are written as they are. A moved statement
keeps its unqualified name behind the `flexo_` prefix, which no other `sysx:` term carries, so it
never takes the name of an existing term (`sysx:target` already means an assignment's target). The
prefix and the terms under it are additions to the vocabulary and, like the rest of it, are never
renamed or removed.

The profile states nothing the ontology disagrees with: every `sysml:` predicate in it is a
property IRI of the ontology, on a subject within its domain, with an object of its kind
(`TestGoldenGraphsInOntologyProfile`). It is not a complete instance graph of the ontology. The
statements under `sysx:` are outside it, and they are the places this mapping collapses a
relationship or membership element into the element it concerns or writes a name where the
metamodel has an element, the same inventory `tests/export/testdata/ontology-known-violations.txt`
keeps for the default profile.

The profile is written and not read. A Turtle input in it is refused, as is `-rdf-profile ontology`
with `-include-implied` (the record of included relationships is checked against the output as it
reads back) and with `-o` naming a repository branch (a branch holds the graph in the profile it
is read back in). A Turtle file or a branch in the default profile converts to the ontology
profile as a model does. The flag names a Turtle output's properties, so it is refused on any
other target, `-rdf-profile flexo` included.

One limit comes from the ontology: it declares the `value` of a `LiteralInteger` with the range
`xsd:int`, and an integer above 2147483647 is written as `xsd:integer` in either profile. No gate
checks a literal's datatype against a declared range, so such a graph is outside that range
unreported.

### Ontology modules

`make ontology-modules` writes the ontology itself as one Turtle module per package of the
normative KerML and SysML metamodel (`KerML/Root/Elements.ttl`, `SysML/Systems/Requirements.ttl`,
…) into `build/ontology-modules/`, with a layer ontology per containing package that imports its
children, `owl:imports` computed from the terms each module uses, a `catalog.tsv` from term to
declaring module and a `catalog-v001.xml` that resolves every import to its file. Every triple of
the source ontology is in exactly one module. The modules are generated from
`Open-MBEE/sysmlv2-rdf-ontology` at the commit `scripts/download-ontology-sources.sh` pins and from
the OMG XMI of the same metamodel version; they are a rendering of that repository's ontology, so
they are written on demand and not committed here.

Each module is an ontology named under `https://www.openmbee.org/sysmlv2-rdf-ontology/modules/`
by its path: `KerML/Root/Elements.ttl` is
`https://www.openmbee.org/sysmlv2-rdf-ontology/modules/KerML/Root/Elements`, and that IRI is what
another module's `owl:imports` and an importing ontology name. The base is on Open-MBEE's domain
because the cut into modules is Open-MBEE's, not OMG's; the terms inside keep their
`https://www.omg.org/spec/SysML#` IRIs. The base is permanent once a module is published, since a
changed base breaks every import of one.

The modules have three sources, staged by `scripts/download-ontology-sources.sh`, which holds the
pins; none is committed here.

| Source | From | Pin | Terms |
|---|---|---|---|
| `SysML.owl` | `Open-MBEE/sysmlv2-rdf-ontology`, `sysml2/owl/www.omg.org/spec/SysML.owl` | commit `9a7a7d93c3e26226ea40f49ce3f58026e33c8c99` | Apache-2.0, that repository's `LICENSE` |
| `KerML.xmi` | `https://www.omg.org/spec/KerML/20250201/KerML.xmi` | SHA-256 `45b18775afe2b2fcdc70e24f37c6d2f344defcc3f38a02075a193354e2d7b466` | OMG specification licence |
| `SysML.xmi` | `https://www.omg.org/spec/SysML/20250201/SysML.xmi` | SHA-256 `caa65d54f56798bf7582d173f7567e1eea37a49c45984f8bd7df145011cf8c6f` | OMG specification licence |

The XMI files state no terms of their own. The KerML and SysML specifications they are the
machine-readable part of license their use "to create and distribute software and special purpose
specifications that are based upon this specification", and do not license modified copies of the
specification. So the generator takes only the package names from the XMI, which decide the
module a term is in and that module's path; it copies no text from them, the package comments
included. Every class, property, axiom and comment in a module is a triple of `SysML.owl`.

The modules repeat the source ontology's `owl:imports` of `http://www.eclipse.org/emf/2002/Ecore`,
which `SysML.owl` itself states. That address serves an HTML page and not an ontology, so the
import does not resolve; the generated XML catalog leaves it out, and a tool that follows every
import has to be told to skip it.

## Metaclass hierarchy graph

A converted model states one `rdf:type` per element, its concrete metaclass
(`sysml:PartUsage`), and nothing about what that metaclass specializes. The
generalizations are a property of the metamodel, so they are published once,
as an RDF vocabulary graph a store loads beside its models:

```bash
sysml -metaclass-graph                          # Turtle to stdout; no model is read
sysml -metaclass-graph -o sysml-metaclasses.ttl
sysml -metamodel-table -o metamodel.json         # the whole table as JSON: classes and enumerations with their qualified names, properties
```

The graph is written from the metamodel table of
`internal/translate/rdf/ontology` (`MetaclassGraph`), itself generated from the
pinned pilot `SysML.ecore`, and is committed beside the table as
`internal/translate/rdf/ontology/sysml-metaclasses.ttl`; `make metaclass-graph`
regenerates it and `make metaclass-graph-check` fails when the committed file
differs from what the table yields. For each metaclass it states:

```turtle
sysml:PartUsage
    a rdfs:Class ;
    rdfs:label "PartUsage" ;
    rdfs:subClassOf sysml:ItemUsage .

sysml:ControlNode
    a rdfs:Class ;
    rdfs:label "ControlNode" ;
    rdfs:subClassOf sysml:ActionUsage ;
    sysx:abstract "true"^^xsd:boolean .
```

- The subject is the metaclass IRI `rdf:type` names on a converted element, so
  the graph joins a model without translation.
- One `rdfs:subClassOf` per general metaclass the pilot declares; the
  transitive closure is left to the query (`rdfs:subClassOf*`), not materialized.
- `sysx:abstract true` on the metaclasses the pilot's Ecore declares abstract
  (eight of them, `ConnectorAsUsage` and `ControlNode` among them; KerML's
  abstract types such as `Element` and `Feature` are not declared abstract
  there and carry no mark).

With the graph loaded, a store that holds one `rdf:type` per element answers a
query for every usage, feature or element, which the type triple alone cannot:

```sparql
SELECT ?e WHERE { ?e rdf:type/rdfs:subClassOf* sysml:Feature }
```

finds every `PartUsage`, since `PartUsage ⊂ ItemUsage ⊂ OccurrenceUsage ⊂ Usage
⊂ Feature`. Without it the same query matches only elements typed `sysml:Feature`
exactly, which a converted model never contains.

## Where the code lives

| Package | Role |
|---------|------|
| `internal/translate/rdf` | Triple/graph model, Turtle writer, Turtle parser |
| `internal/translate/rdf/ontology` | The metamodel table generated from the pinned pilot `SysML.ecore`, and `MetaclassGraph` with its committed Turtle `sysml-metaclasses.ttl` |
| `internal/translate/export` | `ToRDF` (AST → graph), `ToSysML` (graph → notation), `WriteAPIJSON`/`ReadAPIJSON` (graph ↔ the API element form) |
| `internal/translate/convert` | The `Convert` entry point: format names, notation parsing, the SysML v1 migration |
| `tests/corpus/roundtrip_test.go` | The per-file round-trip ratchets over every model under `examples/`, with their baselines in `testdata/corpus_roundtrip_expected.txt` (Turtle) and `testdata/api_json_roundtrip_expected.txt` (the API element form) ([rdf-corpus-roundtrip.md](../project/rdf-corpus-roundtrip.md)) |
| `internal/frontend/repl` | `%save` |
| `cmd/sysml` | `-convert`, `-from`, `-o`, `-metaclass-graph`, `-metamodel-table` |

The RDF layer is hand-written against the Turtle grammar rather than pulled in
as a dependency: the subset needed here is small, and the parser rejects what it
does not support instead of accepting it and dropping data.
