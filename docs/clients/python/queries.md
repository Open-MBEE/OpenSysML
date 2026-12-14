# Queries and documents

The standard query API expresses a query with `scope`, `select` and `where`.
`Model.query` accepts either a standard payload or keyword arguments:

```python
result = model.query({
    "@type": "Query",
    "where": {
        "@type": "PrimitiveConstraint",
        "operator": "=",
        "property": "@type",
        "value": ["PartUsage"],
    },
})

result = model.query(
    scope=["Demo::vehicle"],
    select=["name", "qualifiedName"],
    where={"operator": "=", "property": "@type", "value": ["PartUsage"]},
)
```

Each result is a `QueryElement` with the element's qualified name, metamodel
type and selected properties. A property that an element does not have is
absent, not empty. The `scope` covers named elements and their nested contents;
an empty scope covers the loaded model. This standard query surface has no
graph traversal or transitive-closure operator.

A payload the standard does not describe raises `QueryError` before it is sent.
A property the service does not provide raises `InvalidRequestError` naming
available properties. A service without the `query` capability raises
`MissingCapabilityError`, as does one without `query_order_by` when the query
has an `orderBy`.

## Native document queries

`run_document_query` runs a `calc def` specializing
`DocumentQueries::Query`; `render_document` renders a `part def` specializing
`DocumentQueries::Document`.

```python
result = model.run_document_query("Observatory::SubsystemTable")
result.columns
for row in result.rows:
    print(row.element.id, row.cells)

result = model.run_document_query(
    "Observatory::HeavierThan",
    bindings={"threshold": 10.0},
)

markdown = model.render_document("Observatory::SubsystemReport")
html = model.render_document("Observatory::SubsystemReport", form="html")
```

Bindings may be element references, strings, integers, floats,
`fractions.Fraction` values, booleans or lists of those values. Other binding types raise `DocumentQueryError` before a
request is made. Results use those Python types, `ElementRef` for model
elements, and `opensysml.INFINITY` for unbounded multiplicities.

`render_document` takes no bindings because its queries receive parameters from
the document model. It returns Markdown by default or standalone HTML with
`form="html"`; PDF rendering remains available through the CLI and its
converter toolchain. The service must advertise `document_query`,
`render_document`, and `render_document_html` for their corresponding calls.

### Reading many values in one call

`inline_query` runs a query expression that the model does not declare. A
`Project` over the elements of interest reads many values in one request,
where `eval` takes one request per value. Given this model:

```sysml
package Observatory {
    private import ScalarValues::*;
    metadata def Info { attribute code : Integer; }
    part def Drive { attribute power : Real default 2.0; }
    part def Subsystem {
        attribute mass : Real;
        attribute count : Integer default 1;
        attribute total : Real = mass * count;
    }
    part telescope {
        part mirror : Subsystem { attribute :>> mass = 10.0; @Info { code = 7; } }
        part mount : Subsystem {
            attribute :>> mass = 15.0;
            attribute :>> count = 2;
            part drive : Drive { attribute :>> power = 3.5; }
        }
        part cable;
    }
}
```

one query reads six values of each part of the telescope:

```python
result = model.run_document_query(inline_query="""
    Project(
        source = WhereType(
            source = Descendants(source = Observatory::telescope, maxDepth = 1),
            type = "PartUsage"),
        properties = ("name", "mass", "total", "drive.power", "Info::code"),
        tolerate = true,
        columns = (Column(name = "massLbs",
            expression = (Observatory::Subsystem::mass ?? 0.0) * 2.2))
    )
""")
for row in result.rows:
    print(row.element.id, row.cells)
```

```text
Observatory::telescope::mirror (('mirror',), (10.0,), (10.0,), (), (7,), (22.0,))
Observatory::telescope::mount (('mount',), (15.0,), (30.0,), (3.5,), (), (33.0,))
Observatory::telescope::cable (('cable',), (), (), (), (), (0.0,))
```

Each cell is a sequence of values, empty where the element has none. A dotted
property (`"drive.power"`) reads a feature of a nested member, `"Info::code"`
reads what a metadata annotation binds, a `Column` computes a value per row,
and `tolerate = true` leaves the cell empty for an element that lacks a
feature (`cable`) instead of failing the query. A derived value is evaluated
as seen from the row's element, through its redefinitions: `mount`'s `total`
is `30.0`, the value `model.eval("total", subject="Observatory::telescope::mount")`
answers. The [Query Cookbook](../../manual/query-cookbook.md#projection)
describes what a projection reads, its
[derived values](../../manual/query-cookbook.md#derived-values) and its
[computed columns](../../manual/query-cookbook.md#computed-columns). The
service must advertise `inline_document_query`.

## The answer as a view

`as_view=True` on `query` and `run_document_query` also answers the selection
as a `QVTSView::QueryResult` view: SysML text that exposes each selected element and
states the query, its source, the outcome and the provenance. A query that ends
in a path or model error still raises, with the view of that outcome as the
error's `result_view`.

```python
result = model.run_document_query("Observatory::SubsystemTable", as_view=True)
print(result.result_view)

selected = model.query(oslc='sysml:name="mount"', as_view=True)
print(selected.result_view)

rendered = model.render_view("Answers::subsystems", form="markdown")
rendered.header      # query, source, outcome, provenance
rendered.document    # the view as a Markdown document
```

`render_view` renders such a view, loaded beside its model, as a table of the
exposed elements under the four attributes; `form` is `"markdown"`, `"html"` or
`"asciidoc"`. The service must advertise `query_result_view`.

For the full supported property and query surface, see the
[Go API reference](../../reference/api.md) and
[Python API reference](../../reference/python-api.md).
