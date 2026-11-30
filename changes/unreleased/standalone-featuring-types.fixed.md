- A featuring type stated by a declaration of its own, `featuring g by T;` or
  `featuring tf of g by T;`, is now one of the feature's featuring types, as the
  `featured by T` clause on the feature is (KerML 8.3.3.3.4). A feature of a type that
  does not conform to `T` and subsets or redefines `g` is now reported, as
  `subsetting-featuring-types` or `redefinition-no-inherited`; such models were accepted.
  A reference to `g` in an expression and a connector end naming it are still judged by
  the inline clause alone, as the pilot implementation judges them.
  The reflective reads agree: `GetElementProperties` and the api-json element form answer
  `featuringType` with the declared type too, which the pilot's export leaves out.
