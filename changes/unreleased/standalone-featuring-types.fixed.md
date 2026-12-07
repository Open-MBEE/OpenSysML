- A featuring type stated by a declaration of its own, `featuring g by T;` or
  `featuring tf of g by T;`, is now one of the feature's featuring types, as the
  `featured by T` clause on the feature is (KerML 8.3.3.3.4). A feature of a type that
  does not conform to `T` and subsets or redefines `g` is now reported, as
  `subsetting-featuring-types` or `redefinition-no-inherited`; such models were accepted.
  A reference to `g` in an expression and a connector end naming it are reported too, as
  `feature-reference-featuring-types` and `connector-type-featuring`: a connector end is a
  ReferenceSubsetting and a reference's result subsets its referent, so KerML 8.3.3.3.10
  covers both. The pilot implementation accepts all four where the declaration is its own.
  The owning type of a feature stays one of its featuring types beside the declared ones, for
  the clause and the declaration alike, and a feature is accessible only from a type that
  conforms to all of them: a reference or connector end in a type that conforms to the
  declared type but not to the owning type is now reported, as the pilot implementation
  reports it for the clause. A feature that itself gains `T` by a `featuring` declaration
  can now reference a feature that `T` alone features.
  A feature no type owns that chains another keeps that feature's featuring types, with or
  without featuring types of its own: a reference or connector end naming a package-level
  `feature c chains A::a.b;` from outside `A` is now reported, as the pilot implementation
  reports it. `Base::Anything` named as a featuring type no longer makes a feature
  inaccessible from a package-level reference; a connector featured by it and by its owning
  type still reaches none of that type's features.
  A feature that subsets such a chain from outside `A` is reported too, as
  `subsetting-featuring-types`, and so is one that subsets a standard-library feature from a
  type that does not conform to the type a model's `featuring` declaration gives that feature.
  A variable feature keeps its owning type's restriction beside
  the featuring types it declares, `Base::Anything` included: a reference to it or a connector
  end naming it from a type that does not conform to the owning type is now reported, as the
  pilot implementation reports it. Within its owning type and the types specializing it a
  variable feature stays accessible whatever featuring type it declares, as `isFeaturedWithin`
  states for `isVariable`; the pilot implementation reports the reference between two variable
  features that declare the same featuring type. A multiplicity featured by a classifier its feature lacks is
  now reported as `multiplicity-featuring-type` when the feature names `Base::Anything`.
  The reflective reads agree: `GetElementProperties` and the api-json element form answer
  `featuringType` with the declared type too, which the pilot's export leaves out.
  When only some documents are written, a `featuring` declaration naming a feature or a
  type of an unwritten document no longer empties `featuringType` of the written features:
  the type is written by its id, and a declaration in an unwritten document adds nothing.
  `GetElementProperties` reports the featuring types a model's `featuring` declarations
  give a standard-library feature.
  At the prompt, `%eval` of a library element's metaobject (`x meta T`, `x.metadata`) reads the
  session's declarations about it, such a `featuring` or an `about` annotation included.
  A nested feature featured by a type of an unwritten document, or by a name that does not
  resolve, is written with its owning type too, for the inline clause and the declaration alike.
  Every read now answers `featuringType` in one order, the declared types first and the
  owning type after; `%eval` and the metadata reads answered the owning type first.
  A feature a type holds through `member` is no longer featured by that type on
  `GetElementProperties`, `%eval` and the metadata reads, as the api-json element form already
  answered: it has no `FeatureMembership`, so its `owningType` is empty too.
