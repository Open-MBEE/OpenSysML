# Semantic review reproducers

Each test here is a minimal reproducer for a finding in `review/reports/semantic.md` and is
expected to **fail** on the reviewed tree. Run them all from the repository root:

```bash
go test ./review/repros/semantic -v
```

Expected result on the reviewed tree: eight tests run, all eight fail, and the package reports
`FAIL github.com/Open-MBEE/OpenSysML/review/repros/semantic`.

| Finding | Reproducer test | Expected failure summary |
|---|---|---|
| 1 query/metamodel type parity | `TestQueryMetamodelTypeOfExpressionElement` (`query_expression_type_test.go`) | `@type of LiteralInteger expression = ""; Model.MetaclassOf says "LiteralInteger"` |
| 1 query/metamodel type parity | `TestQueryMetamodelTypeOfAssertConstraintUsage` (`query_assert_constraint_type_test.go`) | `@type of asserted constraint = "ConstraintUsage"; Model.MetaclassOf says "AssertConstraintUsage"` |
| 2 KerML highlighting | `TestHighlightTokensUseDocumentKind` (`highlight_kerml_test.go`) | `highlight.Tokens classified KerML name "while" as keyword` |
| 3 quantity Object loss | `TestQuantityCloneKeepsObject` (`quantity_clone_test.go`) | `Quantity.Clone() dropped Object: got 0, want 42` |
| 4 unit-term ordering | `TestUnitTermProductIsCommutativeForSameNamedBaseUnits` (`unit_term_order_test.go`) | `u_A*u_B is not commensurable with u_B*u_A` |
| 5 suggest scan/table parity | `TestSuggestQualifiedScanAndTableAgreePastScanLimit` (`suggest_qualified_test.go`) | `suggest.Qualified=... differs from Table.Qualified=...` |
| 6 unknown-kind metadata metaclass | `TestMetadataFeatureMetaclassUsesDeclaredKerMLForUnknownKindDoc` (`metadata_unknown_kind_test.go`) | `extensionless KerML buffer violation = "", false; explicit .kerml = "MetadataFeature", true` |
| 6 recorded-kind metamodel completeness | `TestMetamodelCompletenessUsesRecordedDocumentKind` (`metamodel_document_kind_test.go`) | `completeMembers treated the KerML class as complete even though its kind base Occurrences::Occurrence is absent` |

Run one reproducer at a time with, for example:

```bash
go test ./review/repros/semantic -run TestQuantityCloneKeepsObject -v
```

Two tests load the bundled standard library directly from
`internal/workspace/libs/stdlib` using the same file-walk pattern as existing query/pass tests;
they need no external data.
