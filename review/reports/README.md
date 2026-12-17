# Interchange and document rendering (RDF/XMI/migration/codegen and Markdown/HTML/PDF) — report index

| Area | Report | Reproducers |
|------|--------|-------------|
| `translate` | [`translate.md`](translate.md) | `review/repros/translate/` |
| `doc` | [`doc.md`](doc.md) | `review/repros/doc/` |

Reviewed tree: `0d9714d770`. Language bindings excluded.

## Key findings in this group

- Codegen injection from legal unrestricted SysML names in generated C/Go; Turtle language-tag/prefix/IRI injection.
- Migration/FMI text escaping and image-URL host escape, truncated API listings, unbounded archive streams, non-finite geometry.
- Markdown code-fence swallowing from leading `~~~`; exact Rational comparison through `float64`.
- Unbounded converter output and missing cancellation/process-group handling; dropped view notices; query value-translation gaps.
