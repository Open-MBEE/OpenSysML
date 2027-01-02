"""Model class wrapping parsed SysML model."""

import difflib

from opensysml.runs import Recording, RunsResult, SelfCheckResult
from opensysml.importcompare import Comparison, DiagramImportResult, ImportResult
from opensysml.capabilities import CAPABILITY_QUERY
from opensysml.symbol import Symbol
from opensysml.conversion import (
    FORMAT_API_JSON, FORMAT_SYSML, FORMAT_TURTLE, format_of_path,
)
from opensysml.diagnostic import Diagnostic
from opensysml.check import CheckResult
from opensysml.document import Graphs, RenderedView
from opensysml.edit import Editor
from opensysml.element_operations import merged_arguments
from opensysml.errors import ModelError, ServiceError, SymbolNotFoundError
from opensysml.proto import sysml_pb2
from opensysml.query import TYPE_PRIMITIVE_CONSTRAINT

#: Severity the service reports for a diagnostic that makes a model unusable.
_SEVERITY_ERROR = "error"

#: Query properties: an element's id, its effective name (what ``Symbol.name``
#: reports) and the id of the element owning it.
_PROPERTY_ID = "@id"
_PROPERTY_NAME = "name"
_PROPERTY_OWNER = "owner"


class Model:
    """Represents a parsed SysML model.
    
    Attributes:
        hash (str): Model content hash (for cache lookups)
        root (Symbol): Root symbol of the model; of a model parsed from
            several documents, the first document's
        roots (tuple[Symbol]): Root symbol of each document, in document order
        documents (tuple[str]): Name of each document as diagnostics report it
        diagnostics (list[Diagnostic]): Parse diagnostics (errors/warnings)
    """
    
    def __init__(self, pb_response, client, source_path=None, documents=None):
        """Initialize Model from a parse response.
        
        Args:
            pb_response: sysml_pb2.ParseFileResponse for a model of one
                document, or sysml_pb2.ParseSourcesResponse for one of several
            client: Client instance for symbol navigation
            source_path (str, optional): Path the model was loaded from
            documents (Sequence[str], optional): Names of the documents a model
                of several was parsed from, in document order, as diagnostics
                report them; a model of one document is named by source_path
        """
        self._pb = pb_response
        self._client = client
        self._source_path = source_path
        self._hash = pb_response.model_hash
        if isinstance(pb_response, sysml_pb2.ParseSourcesResponse):
            pb_roots = list(pb_response.roots)
            self._affected = tuple(pb_response.affected)
        else:
            pb_roots = [pb_response.root]
            self._affected = ()
        if not pb_roots:
            raise ServiceError("the service answered the parse with no root symbol")
        self._roots = tuple(Symbol(pb_root, client, self._hash) for pb_root in pb_roots)
        self._root = self._roots[0]
        if documents is not None:
            self._documents = tuple(documents)
        else:
            self._documents = (source_path,) if source_path else ()
        self._diagnostics = [
            Diagnostic(pb_diag) for pb_diag in pb_response.diagnostics
        ]
    
    @property
    def hash(self):
        """Get model content hash."""
        return self._hash
    
    @property
    def connection(self):
        """Get the connection this model was loaded over."""
        return self._client
    
    @property
    def root(self):
        """Get root symbol.

        A model parsed from several documents has one root per document; this
        is the first document's. :attr:`roots` has them all.
        """
        return self._root

    @property
    def roots(self):
        """Root symbol of each document, in document order.

        A model loaded from one file or one string has one; a model of several
        documents (:meth:`Connection.parse_sources`) has one per document.
        """
        return self._roots

    @property
    def documents(self):
        """Name of each document, in document order, as diagnostics report it.

        A model of several documents names each by the path or name it was
        given; a model loaded from a file names that path; a model loaded from
        inline content has no name and this is empty.
        """
        return self._documents

    @property
    def affected(self):
        """Names of the documents whose results may differ from the base model's.

        Filled when :meth:`Connection.parse_sources` was given a
        ``base_model_hash``: the documents, in document order and named as in
        :attr:`documents`, whose analysis, diagnostics or conversion may differ
        from that model's, so a caller keeps what it computed for the others.
        Every document when the service could not compare the two; empty for a
        parse without a base.
        """
        return self._affected
    
    @property
    def diagnostics(self):
        """Get list of diagnostics."""
        return self._diagnostics

    def refresh_diagnostics(self, disable_lint=(), enable_lint=()):
        """Ask the service for this model's diagnostics now, under a lint selection.

        ``diagnostics`` is what the parse answered under the default selection;
        this asks again, leaving out the lints ``disable_lint`` names and
        keeping the opt-in ones ``enable_lint`` names, as
        ``sysml -disable-lint``/``-enable-lint`` select them.

        Args:
            disable_lint (Iterable[str]): Lint codes to leave out
            enable_lint (Iterable[str]): Opt-in lint codes to keep

        Returns:
            list[Diagnostic]: The diagnostics under that selection

        Raises:
            InvalidRequestError: If a code names no lint
            ModelNotFoundError: If the service no longer holds this model
        """
        return self.connection.diagnostics(
            self._hash, disable_lint=disable_lint, enable_lint=enable_lint
        )

    @property
    def errors(self):
        """The error-severity diagnostics, which are what makes a model unusable.

        Returns:
            list[Diagnostic]: Diagnostics of severity 'error', in report order
        """
        return [
            d for d in self._diagnostics
            if (d.severity or "").lower() == _SEVERITY_ERROR
        ]

    @property
    def ok(self):
        """Whether the service parsed and analysed this model without errors.

        A model with errors is still returned and still navigable — that is how
        a tool reports every problem at once — but its symbols may be missing or
        unresolved, so lookups on it fail later. Test this, or load with
        ``strict=True``, before treating a model as the model that was written.

        Returns:
            bool: True when no diagnostic has error severity
        """
        return not self.errors

    def raise_for_errors(self):
        """Raise :class:`~opensysml.errors.ModelError` unless :attr:`ok`.

        Returns:
            Model: self, so a call can be chained onto a load

        Raises:
            ModelError: If the model has error diagnostics. It carries them as
                ``diagnostics`` and this model as ``model``.
        """
        errors = self.errors
        if not errors:
            return self
        where = self._source_path or "the model"
        summary = "; ".join(str(d) for d in errors[:3])
        if len(errors) > 3:
            summary += f"; ... and {len(errors) - 3} more"
        raise ModelError(
            f"{where} has {len(errors)} error(s): {summary}",
            diagnostics=errors,
            model=self,
        )
    
    @property
    def source_path(self):
        """Path this model was loaded from, or None if it was loaded inline."""
        return self._source_path

    def convert(self, to_format, tolerate_syntax_errors=False, id_form='',
                include_library_stubs=False, compact=False, omit_derived=False,
                keep_derived=(), include_check_diagnostics=False,
                inherited_members=False, projection=None):
        """Write this model out in one of the formats OpenSysML writes.

        Converts the source this model was parsed from, not the file as it
        stands now, so what is written is the model that was inspected: notation
        keeps its comments and lexemes, re-indented, while Turtle carries what
        the model declares. See ``docs/reference/rdf-mapping.md``.

        The service holds that source in its model cache, which is bounded, so a
        model loaded long ago and many models back may have been evicted; load it
        again, or convert its path through :meth:`Connection.convert`.

        Args:
            to_format (str): 'sysml', 'kerml', 'text', 'ttl', 'turtle', 'rdf',
                'api-json' or 'json'
            tolerate_syntax_errors (bool): Write notation back out even when the
                parser could not read all of it
            id_form (str, optional): How derived ids are spelled in a graph,
                :data:`~opensysml.conversion.ID_FORM_QUALIFIED` (the default)
                or :data:`~opensysml.conversion.ID_FORM_UUID`
            include_library_stubs (bool): For api-json, restore the ownerless
                library stubs written before 0.11.0
            inherited_members (bool): For api-json, also write the derived
                lists that repeat each Namespace's and Type's inherited and
                imported members; by default an element carries its owned
                structure. Needs the ``convert_inherited_members`` capability.
            compact (bool): For api-json, write the compact document
                (``api-json-compact/1``) in place of the element array. Needs
                the ``convert_compact`` capability.
            omit_derived (bool): With ``compact``, leave out every derived
                property of the metamodel.
            keep_derived (Sequence[str]): With ``omit_derived``, the derived
                properties still written, named as the element array names
                them (``qualifiedName``).
            include_check_diagnostics (bool): Report the semantic check's
                diagnostics in the result's ``diagnostics`` alongside the
                output, each with its own severity. Needs the
                ``convert_check_diagnostics`` capability.
            projection (Projection, optional): For api-json, write only the
                elements named by qualified name, metaclass or annotation
                type; needs the ``convert_projection`` capability.

        Returns:
            Conversion: The converted model; ``str()`` of it is the text

        Warns:
            ExperimentalFeatureWarning: If the format is RDF, whose mapping is
                experimental — see ``docs/reference/rdf-mapping.md``

        Raises:
            ConversionError: If the model could not be written in that format
            InvalidRequestError: If a format or id_form is unknown, id_form is
                given for a notation target, omit_derived or keep_derived
                without compact, keep_derived without omit_derived or naming
                a property that is not derived, or compact for other than
                api-json
            MissingCapabilityError: If the service cannot convert, or cannot
                write library stubs, the compact form or the check's
                diagnostics and they were asked for
            ModelNotFoundError: If the service no longer holds this model
        """
        return self.connection.convert(
            to_format,
            model_hash=self._hash,
            # A model came from ParseFile, which reads notation and nothing else.
            from_format=FORMAT_SYSML,
            tolerate_syntax_errors=tolerate_syntax_errors,
            id_form=id_form,
            include_library_stubs=include_library_stubs,
            inherited_members=inherited_members,
            compact=compact,
            omit_derived=omit_derived,
            keep_derived=keep_derived,
            include_check_diagnostics=include_check_diagnostics,
            projection=projection,
        )

    def to_sysml(self, tolerate_syntax_errors=False):
        """Write this model out as SysML textual notation.

        Returns:
            Conversion: The notation; ``str()`` of it is the text
        """
        return self.convert(FORMAT_SYSML, tolerate_syntax_errors=tolerate_syntax_errors)

    def to_turtle(self):
        """Write this model out as an RDF graph in Turtle syntax.

        The RDF mapping is experimental: it covers model structure and the
        behavior its bodies state, refuses what it cannot write back, and warns
        with :class:`ExperimentalFeatureWarning`.

        Returns:
            Conversion: The Turtle; ``str()`` of it is the text
        """
        return self.convert(FORMAT_TURTLE)

    def to_api_json(self, compact=False, omit_derived=False, keep_derived=(),
                    include_check_diagnostics=False):
        """Write this model out in the OMG API's JSON element form.

        It is the same experimental RDF mapping as Turtle, spelled as the
        element objects the SysML v2 API serves.

        Args:
            compact (bool): Write the compact document (``api-json-compact/1``)
                in place of the element array. Needs the ``convert_compact``
                capability.
            omit_derived (bool): With ``compact``, leave out every derived
                property of the metamodel.
            keep_derived (Sequence[str]): With ``omit_derived``, the derived
                properties still written.
            include_check_diagnostics (bool): Report the semantic check's
                diagnostics in the result's ``diagnostics``. Needs the
                ``convert_check_diagnostics`` capability.

        Returns:
            Conversion: The JSON; ``str()`` of it is the text

        Raises:
            InvalidRequestError: If omit_derived or keep_derived is given
                without compact, or keep_derived without omit_derived
            MissingCapabilityError: If the service cannot write the compact
                form or the check's diagnostics and they were asked for
        """
        return self.convert(
            FORMAT_API_JSON,
            compact=compact,
            omit_derived=omit_derived,
            keep_derived=keep_derived,
            include_check_diagnostics=include_check_diagnostics,
        )

    def save(self, path, to_format=None, tolerate_syntax_errors=False,
             compact=False, omit_derived=False, keep_derived=(),
             include_check_diagnostics=False):
        """Write this model to ``path``, in the format its extension names.

        Args:
            path (str): File to write, created or truncated
            to_format (str, optional): Format to write, overriding the extension
            tolerate_syntax_errors (bool): Write notation back out even when the
                parser could not read all of it
            compact (bool): For api-json, write the compact document
                (``api-json-compact/1``) in place of the element array. Needs
                the ``convert_compact`` capability.
            omit_derived (bool): With ``compact``, leave out every derived
                property of the metamodel.
            keep_derived (Sequence[str]): With ``omit_derived``, the derived
                properties still written.
            include_check_diagnostics (bool): Report the semantic check's
                diagnostics in the result's ``diagnostics``. Needs the
                ``convert_check_diagnostics`` capability.

        Returns:
            Conversion: What was written

        Raises:
            ValueError: If no to_format was given and the extension names none
            ConversionError: If the model could not be written in that format
            InvalidRequestError: If omit_derived or keep_derived is given
                without compact, keep_derived without omit_derived, or
                compact for other than api-json
            MissingCapabilityError: If the service cannot write the compact
                form or the check's diagnostics and they were asked for
        """
        conversion = self.convert(
            to_format or format_of_path(path),
            tolerate_syntax_errors=tolerate_syntax_errors,
            compact=compact,
            omit_derived=omit_derived,
            keep_derived=keep_derived,
            include_check_diagnostics=include_check_diagnostics,
        )
        conversion.write(path)
        return conversion

    def edit(self):
        """Start an edit of this model, to be applied in one call.

        The editor collects operations naming elements by the ids this model
        reports, and :meth:`Editor.apply` has the service perform them on the
        source it parsed: the edited spans are replaced and every other byte,
        comments and layout included, comes back unchanged.

        The service holds that source in its bounded model cache, so a model
        loaded long ago may have been evicted; load it again to edit it.

        Returns:
            Editor: The editor, empty. Applying an empty one is an error.

        Example:
            >>> edit = model.edit()
            >>> edit.set_value("Demo::sc::unitMass", "1050.0[SI::kg]")
            >>> edit.apply().save("spacecraft.sysml")
            'spacecraft.sysml'
        """
        return Editor(self._hash, self.connection)

    def invoke_operation(self, operation, element=None, arguments=None, *, name=None, id=None,
                         **keywords):
        """Evaluate an operation the KerML or SysML metamodel declares on one element.

        The operation is named as the specification names it and evaluated by
        the body the specification gives it, over the model with its implied
        relationships included. See :mod:`opensysml.element_operations`.

        Args:
            operation (str): The specification name (``"specializes"``,
                ``"allSupertypes"``, ``"inheritedMemberships"``, ``"resolve"``)
            element (str, optional): The element, one string for either kind, as
                :meth:`element_properties` reads it
            arguments (Mapping[str, object], optional): The operation's
                arguments by parameter name: an element (an ``ElementIdentity``,
                a ``Symbol``, or a string holding its qualified name or id), a
                ``bool``, an ``int``, a ``str``, or a list of them for a
                collection. The only way to give a parameter the
                specification names ``element``, ``name`` or ``id``, which as
                keywords name the element
            name (str, optional): The element's qualified name, never read as an id
            id (str, optional): The element's id, never read as a name
            **keywords: The same arguments as keywords, for every other
                parameter name

        Returns:
            OperationResult: The returned values, or why there are none in
            ``unsupported``

        Raises:
            MissingCapabilityError: If the service lacks ``element_operations``
            SymbolNotFoundError: If the model has no such element
            ValueError: Unless exactly one of ``element``, ``name`` and ``id`` is given
            TypeError: If a parameter is given both in ``arguments`` and as a keyword

        Example:
            >>> model.invoke_operation("specializes", "Demo::Pair", supertype="Demo::Unit").value
            True
            >>> model.invoke_operation("resolveVisible", "Demo", {"name": "Pair"}).value
            ElementIdentity(...)
        """
        return self._client.invoke_element_operation(
            self._hash, operation, element, merged_arguments(arguments, keywords), name=name, id=id)

    def element_properties(self, element=None, *properties, name=None, id=None, include_implied=False):
        """Read the metamodel properties of one element by their specification names.

        The KerML 1.1 / SysML 2.1 abstract syntax of the element —
        ``inheritedFeature``, ``connectorEnd``, ``directedFeature``,
        ``payloadType``, ... — as the model's API element form spells it. An
        element reference in the answer carries the form's id, which this method
        accepts back, so the graph is walked with one vocabulary. See
        :mod:`opensysml.element_properties`.

        Args:
            element (str, optional): Legacy form, one string for either kind:
                an element form id first, then a qualified name, then the
                positional id of an unnamed member (``Owner::@2``); pass None
                to give ``name`` or ``id`` with properties
            name (str, optional): The element's qualified name, never read as an id
            id (str, optional): An element form id or a symbol's id, never read as a name
            *properties (str): Specification names to read; none reads every
                property the element form carries for the element
            include_implied (bool): Read the model with its implied relationships
                included (KerML 8.3.2.1), as ``convert(include_implied=True)`` writes
                it: every element states ``isImpliedIncluded`` and owns the
                relationships the semantic constraints imply, so the unwritten
                source end of a ``then`` succession or a transition has its
                ``ownedReferenceSubsetting``. Left False, no element owns one.

        Returns:
            ElementProperties: The element and one entry per property, each with
            its values or why it has none

        Raises:
            MissingCapabilityError: If the service lacks ``element_properties``, or
                ``element_properties_implied`` when ``include_implied`` is asked
            SymbolNotFoundError: If the model has no such element
            ConversionError: If a document of the model could not be read whole
            ModelNotFoundError: If the service no longer holds this model

        Example:
            >>> read = model.element_properties("Demo::Pair", "inheritedFeature")
            >>> inherited = read["inheritedFeature"].elements
            >>> str(inherited[0])
            'Demo::Unit::p'
        """
        return self._client.get_element_properties(self._hash, element, properties, name=name, id=id,
                                                   include_implied=include_implied)

    def query(self, payload=None, scope=None, select=None, where=None, order_by=None,
              oslc=None, as_view=False):
        """Run a SysML v2 API & Services Query over this model.

        Takes the standard's ``Query`` JSON, so a payload written for the
        standard's API works verbatim, or the same thing as keywords. The query
        model has no graph traversal: "everything under this element" is a
        ``scope``, not a constraint. See ``docs/reference/api.md``.

        Args:
            payload (dict, optional): The standard's ``Query`` object
            scope (list, optional): Elements to consider, by qualified name;
                empty considers the whole loaded model
            select (list, optional): Properties to report; empty reports every one
            where (dict, optional): Constraint to filter by
            order_by (list, optional): Properties to sort by, in order of
                precedence, each ascending; empty keeps declaration order
            oslc (str, optional): OSLC Query 3.0 parameter text, such as
                ``sysml:name="vehicle"``, evaluated in place of the standard's
                Query; not combined with the others. An empty string is no
                OSLC at all, so the structured query is sent instead
            as_view (bool): Also answer the selection as a ``QVTSView::QueryResult``
                view, the answer's ``result_view``; a path error then raises
                with the view as the error's ``result_view``. Needs the
                ``query_result_view`` capability

        Returns:
            QueryElements: The elements selected, a list in ``order_by`` order,
            or declaration order without one

        Raises:
            QueryError: If the query is not one the standard's model describes,
                or ``oslc`` is given beside a structured query
            MissingCapabilityError: If the service cannot query, or cannot
                evaluate OSLC text and ``oslc`` is given
            InvalidRequestError: If a property or scope is unknown to the service
            ModelNotFoundError: If the service no longer holds this model

        Example:
            >>> model.query({"@type": "Query", "where": {
            ...     "@type": "PrimitiveConstraint",
            ...     "operator": "=", "property": "@type", "value": ["PartUsage"]}})
            [Demo::vehicle (PartUsage)]
        """
        return self.connection.query(
            self._hash, payload, scope=scope, select=select, where=where, order_by=order_by,
            oslc=oslc, as_view=as_view,
        )

    def run_document_query(self, query_id=None, bindings=None, inline_query=None, as_view=False):
        """Run one of this model's named document queries, or a query expression.

        The query is the model's own — a calc def specializing
        ``DocumentQueries::Query`` — not the standard's Query object
        :meth:`query` evaluates. See :mod:`opensysml.document`. Exactly one
        of ``query_id`` and ``inline_query`` is given.

        Args:
            query_id (str, optional): Qualified name of the document query
            bindings (Mapping, optional): Parameter name to a value or list of
                values; an :class:`~opensysml.document.ElementRef` binds a
                model element, an :class:`~opensysml.document.ObjectRef` an
                object ``instantiate`` built, by id or by path
            inline_query (str, optional): A query expression run in place of
                a named query — ``Project(WhereType(Descendants(
                Named("Vehicles")), "PartUsage"), ("name", "mass"))`` — with
                the ``DocumentQueries`` library in scope; needs the
                ``inline_document_query`` capability
            as_view (bool): Also answer as a ``QVTSView::QueryResult`` view, the
                result's ``result_view``; a path or model error then raises
                with the view as the error's ``result_view``. Needs the
                ``query_result_view`` capability

        Returns:
            DocumentQueryResult: Projected columns and typed rows, in the
            engine's deterministic order

        Raises:
            MissingCapabilityError: If the service cannot run document queries
            InvalidRequestError: If the query is not one, or a binding is wrong
            SymbolNotFoundError: If this model does not declare the query, or
                an object binding names an object this model does not hold
            ModelNotFoundError: If the service no longer holds this model

        Example:
            >>> from opensysml.document import ElementRef
            >>> result = model.run_document_query(
            ...     "Observatory::SubsystemTable",
            ...     bindings={"root": ElementRef("Observatory::telescope")})
            >>> result.columns
            ('name', 'mass')
            >>> model.run_document_query(
            ...     inline_query='Project(Descendants(Observatory::telescope), ("name"))').columns
            ('name',)
        """
        return self.connection.run_document_query(
            self._hash, query_id, bindings=bindings, inline_query=inline_query, as_view=as_view,
        )

    def render_document(self, document_id, form="markdown"):
        """Render one of this model's named documents to Markdown or HTML.

        The document is a part def specializing ``DocumentQueries::Document``,
        whose queries are bound in the model.

        Args:
            document_id (str): Qualified name of the document
            form (str): ``"markdown"`` (the default), ``"html"``, the
                standalone page the CLI's ``-doc-form html`` writes, or
                ``"asciidoc"``, the document ``-doc-form asciidoc`` writes

        Returns:
            str: The rendered document in the form asked for

        Raises:
            ValueError: If ``form`` is none of ``"markdown"``, ``"html"`` and
                ``"asciidoc"``
            MissingCapabilityError: If the service cannot render documents, or
                cannot render HTML or AsciiDoc when that form is asked for
            InvalidRequestError: If the symbol named is not a document
            SymbolNotFoundError: If this model does not declare the document
            ModelNotFoundError: If the service no longer holds this model

        Example:
            >>> markdown = model.render_document("Observatory::MassReport")
            >>> markdown.splitlines()[0]
            '# Telescope Mass Report'
            >>> html = model.render_document("Observatory::MassReport", form="html")
            >>> html.startswith("<!DOCTYPE html>")
            True
        """
        return self.connection.render_document(self._hash, document_id, form=form)

    def render_view(self, view_name, ports="minimal", show=None, depth=0,
                    compartments="positioned", form=None, palette=None, style=None,
                    lines=None, direction=None, link=None, unplaced=None,
                    roles="separate") -> RenderedView:
        """Render one named view as typed diagram data, and in ``form`` as text.

        Args:
            view_name (str): Qualified view name or targeted pseudo-view
            ports (str): ``"minimal"`` (the default) or ``"full"``
            show (Iterable[str] | None): Optional notation elements to draw
                besides those the view's rendering shows — ``"parameter-symbols"``,
                ``"port-symbols"``, ``"compartments"``, ``"edge-labels"``,
                ``"keywords"``, ``"multiplicities"``, ``"typings"``,
                ``"qualifiers"``, ``"annotations"`` or ``"all"``; the result's ``shown`` lists the
                ones drawn
            depth (int): How many levels of nested elements to draw below each
                exposed element, overriding the view's own ``depth``; ``0`` (the
                default) draws every level the view allows
            compartments (str): How a tree rendering folds a node's owned
                members into compartment rows of its box: ``"positioned"`` (the
                default) folds only the layout-less members of a tree some
                Layout positions, ``"most"`` every owned usage no Layout, nested
                definition or package keeps a node, ``"ports"`` the port usages
                with the ports nested under them; a row is a node whose
                ``compartment`` names the compartment of its ``parent``
            form (str | None): Form to write the rendering in besides its
                data, into the result's ``text``, byte for byte what
                ``sysml -render <view> -render-form <form>`` writes: ``"text"``,
                ``"mermaid"``, ``"markdown"``, ``"dot"``, ``"plantuml"``,
                ``"d2"``, ``"drawio"``, ``"csv"`` or ``"tsv"``; ``None`` (the
                default) writes none. A ``QVTSView::QueryResult`` view is written
                as a document of its header and rows in ``"markdown"``,
                ``"html"`` or ``"asciidoc"``, which needs the
                ``query_result_view`` capability too
            palette (str | None): Palette a graph form fills nodes from, as
                ``-render-palette`` names them; ``None`` draws in black and white
            style (str | None): Drawing style of the DOT or Mermaid form, as
                ``-render-style`` names them: ``"pilot"`` (the default) or ``"cameo"``
            lines (str | None): Edge routing of the DOT or PlantUML form, as
                ``-render-lines`` names them: ``"splines"`` (the default),
                ``"ortho"`` or ``"polyline"``
            direction (str | None): Flow direction of a graph-shaped form:
                ``"TB"``, ``"LR"``, ``"RL"`` or ``"BT"``; ``None`` leaves each
                kind's default, which is what the CLI writes
            link (str | None): Source link template each node and edge of the
                form is written with, as ``-render-link`` takes it, with the
                placeholders ``{file}``, ``{line}``, ``{col}``, ``{qname}`` and ``{id}``
            unplaced (str | None): Where a graph form of a view some Layout
                positions puts the nodes none does, as ``-render-unplaced``
                names it: ``"omit"`` (the default) or ``"strip"``
            roles (str): How the actors and subjects of cases are drawn, as
                ``-render-roles`` names it: ``"separate"`` (the default) draws
                each role of each case as a node of its own, as the notation
                does, ``"shared"`` the actors, and the subjects, that have the
                same name and type in several cases as one node associated with
                each of them; a service older than the option draws them separate

        Returns:
            RenderedView: Ordered nodes, edges, table data and optional layout,
            and in ``text`` the written form when one was asked for

        Raises:
            ValueError: If ``ports`` is neither ``"minimal"`` nor ``"full"``, or
                ``compartments`` none of its three foldings, or ``roles``
                neither ``"separate"`` nor ``"shared"``
            MissingCapabilityError: If the service cannot render views, or
                cannot write a form when one or a writer option is asked for
            InvalidRequestError: If the view is malformed or does not render,
                ``form`` is none there is or one the view's kind is not written
                in (``"dot"`` of a table), or a writer option names nothing
            ViewNotFoundError: If the view or pseudo-view target is missing;
                also a SymbolNotFoundError and KeyError
            ModelNotFoundError: If the service no longer holds this model
        """
        return self.connection.render_view(self._hash, view_name, ports=ports, show=show, depth=depth,
                                           compartments=compartments, form=form, palette=palette,
                                           style=style, lines=lines, direction=direction, link=link,
                                           unplaced=unplaced, roles=roles)


    def check_action(self, action_symbol_id, inputs=None, performer=None, properties=(), diverge=(),
                     free_inputs=(), assume=(), witness=False, depth=0, states=0, unroll=0,
                     timeout=0.0, engine=None) -> CheckResult:
        """Search every schedule of an action, as ``sysml -check-property`` does.

        Args:
            action_symbol_id (str): Qualified name of the action definition or usage
            inputs (dict, optional): Input parameter name to value, bound first
            performer (str, optional): Qualified name of the part or usage whose
                object performs the action
            properties (iterable of str): Constraints or requirements evaluated
                at every stable state; one false at a state is a violation
            diverge (iterable of str): Features whose final value the schedule
                may decide; ``this.<name>`` names the performer's
            free_inputs (iterable of str): Inputs the symbolic engine ranges over
            assume (iterable of str): Constraints or requirements it assumes
            witness (bool): Carry each witness's file in the answer
            depth (int): Bound on moves per schedule; 0 is the engine's default
            states (int): Bound on states visited; 0 is the engine's default
            unroll (int): Bound on loop unrollings; 0 is the engine's default
            timeout (float): Seconds the search may take; 0 is none
            engine (str, optional): ``"check"`` (the default), ``"smt"`` or one
                :meth:`~opensysml.Connection.list_engines` names

        Returns:
            CheckResult: The verdict with every violation, divergence and
                final outcome witnessed

        Raises:
            MissingCapabilityError: If the service cannot check behaviors
            ExecutionError: If the behavior, a property or the performer is
                not found, or the search failed before deciding
            InvalidRequestError: If a bound is negative or the engine unknown
            ModelNotFoundError: If the service no longer holds this model
        """
        return self.connection.check_action(action_symbol_id, self._hash, inputs, performer,
                                            properties, diverge, free_inputs, assume, witness,
                                            depth, states, unroll, timeout, engine)

    def check_state_machine(self, state_machine_symbol_id, performer=None, properties=(),
                            diverge=(), free_inputs=(), assume=(), witness=False, depth=0,
                            states=0, unroll=0, timeout=0.0, engine=None) -> CheckResult:
        """Search every schedule of a state machine; see :meth:`check_action`."""
        return self.connection.check_state_machine(state_machine_symbol_id, self._hash, performer,
                                                   properties, diverge, free_inputs, assume,
                                                   witness, depth, states, unroll, timeout, engine)

    def export_graphs(self, subject) -> Graphs:
        """Export the lowered graph of an action or state machine.

        The graph is the subject's and that of every behavior it performs, in
        the canonical ``graphs:1`` JSON an external analysis engine is sent:
        nodes, edges, flows, parameters, guards, triggers and effects, with
        source spans.

        Args:
            subject (str): Qualified name of an action or state machine,
                definition or usage

        Returns:
            Graphs: The JSON, its version and the subject as resolved

        Raises:
            MissingCapabilityError: If the service cannot export graphs
            SymbolNotFoundError: If the model declares no such element
            InvalidRequestError: If the element is no action or state machine,
                or the name is shared by several elements
            ModelNotFoundError: If the service no longer holds this model
        """
        return self.connection.export_graphs(self._hash, subject)


    def import_data(self, imports, import_as="values", dry_run=False, accept_documents=False) -> ImportResult:
        """Set the feature values data files assign into this model.

        See :meth:`Connection.import_data` for the arguments.

        Returns:
            ImportResult: What each file set, the edited documents and the
            hash of the imported model
        """
        return self._client.import_data(self._hash, imports, import_as=import_as, dry_run=dry_run,
                                        accept_documents=accept_documents)

    def import_diagram(self, drawio, view="", inline=False, dry_run=False,
                       accept_documents=False, structure=False) -> DiagramImportResult:
        """Import an edited draw.io file of one of this model's views.

        See :meth:`Connection.import_diagram` for the arguments.

        Returns:
            DiagramImportResult: The edits made, what the file left alone, the
            edited documents and the hash of the imported model
        """
        return self._client.import_diagram(self._hash, drawio, view=view, inline=inline, dry_run=dry_run,
                                           accept_documents=accept_documents, structure=structure)

    def compare_results(self, results, actions=(), runs=0, seed=None, draws=None, clock_step=None,
                        observe=(), engine=None) -> Comparison:
        """Run the configurations a results sidecar indexes against this
        model and compare the runs with the tool's.

        See :meth:`Connection.compare_results` for the arguments.

        Returns:
            Comparison: One ConfigurationComparison per configuration
        """
        return self._client.compare_results(self._hash, results, actions=actions, runs=runs, seed=seed,
                                            draws=draws, clock_step=clock_step, observe=observe, engine=engine)
    def find(self, name):
        """Find symbol by short name or fully-qualified name.

        A symbol's own ``id`` is accepted as well as its short name, so the
        identifier a symbol reports can be round-tripped back into ``find``.
        Several symbols may share a short name; the outermost wins, and among
        those the one declared first. A name declared in the model wins over a
        library symbol whose id it is, as ``Base`` is both a library package and
        a common name. Lookups are answered from the service's index, in one or
        two round trips whatever the size of the model.

        Args:
            name (str): Short name ("Vehicle") or FQN ("Demo::Vehicle")

        Returns:
            Symbol or None: The matching symbol, or None if not found. Use
            ``model[name]`` where a missing symbol is a failure, so it is
            reported as one instead of as an AttributeError on None.
        """
        for root in self.roots:
            if root.name == name or root.id == name:
                return root
        if "::" in name:
            return self._symbol_by_id(name) or self._symbol_named(name)
        return self._symbol_named(name) or self._symbol_by_id(name)

    def get(self, fqn=None, *, name=None, id=None, properties=(), include_implied=False, all_supertypes=False):
        """Get a symbol by qualified name or by id: ``get(name=...)`` or ``get(id=...)``.

        A qualified name and an id can be spelled alike — a package may be
        declared ``Col__V__c_pend0``, the id generated for an unnamed connector
        end, and a member ``'@3'`` beside the unnamed member ``Owner::@3`` — so
        say which the string is.

        A ``name`` is resolved from the root namespace the way the notation
        resolves one: through imports, so a name a package re-exports answers
        with the symbol it imports, an alias with the symbol it names, and a
        member that is not visible from outside its namespace (``private``,
        ``protected``) with None. The symbol returned may so carry another id.
        An ``id`` is one the service reported (``Symbol.id``) and names that
        symbol whatever its visibility.

        Args:
            fqn (str, optional): Legacy form, one string for either kind: read
                as a qualified name first, then as an id, so a declaration
                shadows the element an id of its spelling was reported for
            name (str, optional): Qualified name to resolve, never read as an id
            id (str, optional): Reported id to fetch, never read as a name

            properties (iterable of str): Metamodel properties to derive for
                the symbol, read back from ``Symbol.derived_properties``
            include_implied (bool): Derive ``properties`` with the model's
                implied relationships included
            all_supertypes (bool): Fill ``Symbol.all_supertypes``

        Returns:
            Symbol or None: Matching symbol, or None if not found

        Raises:
            ValueError: Unless exactly one of ``fqn``, ``name`` and ``id`` is given
            MissingCapabilityError: A derived read is asked of a service
                without ``symbol_derived_reads``
        """
        derived = {}
        excluded = []
        if properties or all_supertypes:
            derived = {
                "properties": properties, "include_implied": include_implied, "all_supertypes": all_supertypes,
                "excluded_documents": excluded,
            }
        if fqn is not None and name is None and id is None:
            for root in self.roots:
                if root.id == fqn and not derived:
                    return root
            info = self._client.get_symbol(self._hash, fqn, resolve_name=True, **derived)
        else:
            info = self._client.get_symbol(self._hash, fqn, name=name, id=id, **derived)
        if info is None:
            return None
        return Symbol(info, self._client, self._hash, excluded_documents=excluded)

    def _symbol_by_id(self, fqn):
        """The symbol whose id is ``fqn``, fetched in one call, or None.

        A service without ``symbol_lookup_kind`` resolves an id no symbol was
        reported under as a qualified name, so it may answer with a symbol of
        another id. Only the symbol that carries this id is what an id lookup names.
        """
        info = self._client.get_symbol(self._hash, id=fqn)
        if info is None or info.id != fqn:
            return None
        return Symbol(info, self._client, self._hash)

    def _symbol_named(self, name):
        """The outermost, first-declared symbol whose short name is ``name``.

        A service that can query answers which elements carry a name in one
        call. Without that the tree is walked symbol by symbol. An erroring
        model may hold a name the query cannot see (one taken from an
        unresolved redefinition) at any depth, so there the tree is walked as
        far down as the query's best answer, which the walk itself reaches.
        """
        if not self._client.server_info().has(CAPABILITY_QUERY):
            return self._walk_to(name)
        named = self._query(_PROPERTY_NAME, name, select=[_PROPERTY_OWNER])
        ids = [element.id for element in named]
        if len(ids) > 1 or (ids and not self.ok):
            depth = self._depths(named)
            ids.sort(key=depth.__getitem__)
        if not self.ok:
            symbol = self._walk_to(name, depth[ids[0]] if ids else None)
            if symbol is not None:
                return symbol
        for fqn in ids:
            symbol = self._symbol_by_id(fqn)
            if symbol is not None:
                return symbol
        return None

    def _query(self, prop, value, select):
        """The elements whose ``prop`` is ``value`` (any of them, given a list)."""
        return self._client.query(
            self._hash,
            select=select,
            where={
                "@type": TYPE_PRIMITIVE_CONSTRAINT,
                "operator": "=",
                "property": prop,
                "value": value,
            },
        )

    def _depths(self, elements):
        """The nesting depth below the root of each of ``elements``, by id.

        Depth is counted up the owner chain rather than from the id's ``::``
        segments, which a quoted name may contain itself. Each hop up costs one
        call, so callers ask only when the answer decides the lookup. A chain
        that ends short of the root, as under a file's unnamed root every chain
        does, ends one level below it.
        """
        owner = {root.id: "" for root in self.roots}
        owner.update((element.id, element.get(_PROPERTY_OWNER, "")) for element in elements)
        unknown = {fqn for fqn in owner.values() if fqn and fqn not in owner}
        while unknown:
            for element in self._query(_PROPERTY_ID, sorted(unknown), select=[_PROPERTY_OWNER]):
                owner[element.id] = element.get(_PROPERTY_OWNER, "")
            for fqn in unknown:
                owner.setdefault(fqn, "")
            unknown = {fqn for fqn in owner.values() if fqn and fqn not in owner}

        root_ids = {root.id for root in self.roots}

        def depth(fqn):
            hops = 0
            while owner.get(fqn):
                fqn = owner[fqn]
                hops += 1
            return hops if fqn in root_ids else hops + 1

        return {element.id: depth(element.id) for element in elements}

    def _walk_to(self, name, depth=None):
        """The first symbol named ``name`` in breadth-first order, or None.

        ``depth`` bounds the walk to the symbols that many levels below the root.
        """
        return next((s for s in self._walk(depth) if s.name == name), None)

    def _walk(self, depth=None):
        """Every symbol below the root, breadth-first, one call per symbol.

        ``depth`` bounds the walk to the symbols that many levels below the root.
        """
        queue = [(root, 0) for root in self.roots]
        while queue:
            current, level = queue.pop(0)
            if depth is not None and level >= depth:
                continue
            for child in current.children():
                yield child
                queue.append((child, level + 1))

    def eval(self, expression, context_symbol_id=None, subject=None, unit_system=None):
        """Evaluate a SysML expression against this model.

        Args:
            expression (str): SysML expression (e.g., "1 + 1")
            context_symbol_id (str, optional): FQN of the symbol whose scope the
                expression's names resolve in
            subject (str, optional): FQN of a part/usage to instantiate and
                evaluate against, as ``%eval`` does after ``%instantiate``, so a
                feature reads that object's value rather than the declared
                default. Without a context the subject also names the scope.
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in; unset leaves
                each result in the unit its operation gives. No value or
                verdict depends on it

        Returns:
            The evaluated value, as a Python value

        Raises:
            ExecutionError: If the expression could not be evaluated, or the
                subject is unknown or could not be instantiated
            ModelNotFoundError: If the service no longer holds this model
            UnsupportedValueError: If the result cannot be represented on the wire

        Example:
            >>> model.eval("1 + 1")
            2
            >>> model.eval("mass", subject="Demo::car")
            1600.0
        """
        return self._client.eval(
            expression,
            self._hash,
            context_symbol_id=context_symbol_id,
            subject_symbol_id=subject,
            unit_system=unit_system,
        )

    def instantiate(self, symbol_id):
        """Build an object of one of this model's parts or usages.

        Args:
            symbol_id (str): FQN of the part/usage to instantiate

        Returns:
            Instance: The object built, with its feature values and nested objects

        Raises:
            ExecutionError: If the element could not be instantiated
            ModelNotFoundError: If the service no longer holds this model

        Example:
            >>> model.instantiate("Demo::Vehicle").mass
            1500.0
        """
        return self._client.instantiate(symbol_id, self._hash)

    def get_instance(self, instance):
        """Fetch one object this model's population already holds, with the
        graph below it. It is how to read on from an ``InstanceRef``, which an
        instantiated graph leaves where the service's bound cut it; nothing is
        instantiated.

        Args:
            instance (int | str | InstanceRef | Instance): the object by id or
                reference, or by path: the qualified name it was instantiated
                as, its id (``#2``), or a path through feature values from
                either (``Garage::car.wheels[2]``)

        Returns:
            Instance: the object, with its feature values and nested objects

        Raises:
            SymbolNotFoundError: no object has the id or the name
            ValueError: ``instance`` is an Instance this model's population
                does not hold (a verification's, another model's, or one of a
                private service since replaced)
            ModelNotFoundError: If the service no longer holds this model
            MissingCapabilityError: If the service predates ``instance_fetch``

        Example:
            >>> leaves = root["leaves"]       # ends in InstanceRefs past the bound
            >>> model.get_instance(leaves[-1]).mass
            7
        """
        return self._client.get_instance(instance, self._hash)

    def instance_paths(self, instance):
        """List every root-relative usage path that reaches one object this
        model's population holds, aliases through connector ends and reference
        usages included; what ``Instance.paths()`` asks for.

        Args:
            instance (int | str | InstanceRef | Instance): the object by id or
                reference, or by path: the qualified name it was instantiated
                as, its id (``#2``), or a path through feature values from
                either (``Garage::car.wheels[2]``)

        Returns:
            InstancePaths: the paths in traversal order, a list of InstancePath
                whose ``truncated`` says whether the service bounded its search

        Raises:
            SymbolNotFoundError: no object has the id or the name
            ValueError: ``instance`` is an Instance this model's population
                does not hold (a verification's, another model's, or one of a
                private service since replaced)
            ModelNotFoundError: If the service no longer holds this model
            MissingCapabilityError: If the service predates ``instance_paths``
        """
        return self._client.instance_paths(instance, self._hash)

    def execute_action(self, action_symbol_id, inputs=None, schedule=None, performer=None,
                       advance=None, seed=None, draws=None, clock_step=0.0, trace=False, events=None,
                       unit_system=None):
        """Execute one of this model's actions.

        Args:
            action_symbol_id (str): FQN of the action definition or usage
            inputs (dict, optional): Input parameter name → Python value
            trace (bool): Whether to return the run's typed execution trace as
                ``.trace`` of the result; requires the ``action_trace`` capability
            events (list[str], optional): Signals to post to the performer in
                order, each once every token of the run waits; needs ``performer``
            schedule (str, optional): Scheduling policy the run resolves its
                choice points under — ``"declared"``, ``"reverse"`` (the
                default) or ``"seed:<n>"``; ``"explore"`` belongs to
                :meth:`explore_action`
            advance (float, optional): Simulated seconds to run for (``sysml
                -advance``); ``None`` runs the action to completion
            seed (int, optional): Seed of the model's own draws (``sysml -seed``)
            draws (str, optional): How RandomFunctions draws resolve (``sysml
                -draws``): ``"random"``, ``"min"``, ``"max"`` or ``"average"``
            clock_step (float): Seconds the run's clock ticks by (``sysml
                -clock-step``); 0 is a continuous clock
            performer (str, optional): The object the action runs on: a part
                definition or usage to make an object of, or a path from one
                into its parts (``"Mission::mission.vehicle"``), made for the
                call and run inside its assembly
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in; unset leaves
                each result in the unit its operation gives. No value or
                verdict depends on it

        Returns:
            ActionOutputs: Output parameter name → value, a ``dict``; an output
                the wire format cannot represent is reported as an
                UnsupportedValueError in its place, so one such output does not
                discard the rest. Its ``performer`` holds the performer's
                attributes under ``this.`` (``'this.level'``), empty without one

        Raises:
            ValueError: If the schedule explores
            ExecutionError: If the action could not be executed
            ModelNotFoundError: If the service no longer holds this model
            MissingCapabilityError: If a schedule is given and the service
                predates ``schedule``, or a performer and it predates ``performer``
            InvalidRequestError: If the schedule names no policy
        """
        return self._client.execute_action(
            action_symbol_id, self._hash, inputs=inputs, schedule=schedule, performer=performer,
            advance=advance, seed=seed, draws=draws, clock_step=clock_step, trace=trace, events=events,
            unit_system=unit_system,
        )

    def explore_action(self, action_symbol_id, inputs=None, schedule="explore", performer=None,
                       unit_system=None):
        """Run one of this model's actions once per valid order of its choice points.

        Args:
            action_symbol_id (str): FQN of the action definition or usage
            inputs (dict, optional): Input parameter name → Python value
            schedule (str, optional): ``"explore"`` or
                ``"explore:runs=<n>,depth=<d>"``, bounding the runs made and
                the choice points one run resolves
            performer (str, optional): The object the action runs on, as for
                :meth:`execute_action`; every run makes it anew
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in; unset leaves
                each result in the unit its operation gives. No value or
                verdict depends on it

        Returns:
            Exploration: Every distinct outcome reached, each with the number
                of orders reaching it and the choices of one, and how the
                exploration ended

        Raises:
            ValueError: If the schedule does not explore
            ExecutionError: If the action could not be explored at all
            ModelNotFoundError: If the service no longer holds this model
            MissingCapabilityError: If the service predates ``schedule_explore``,
                or ``performer`` when a performer is given
            InvalidRequestError: If the schedule's options are malformed
        """
        return self._client.explore_action(
            action_symbol_id, self._hash, inputs=inputs, schedule=schedule, performer=performer,
            unit_system=unit_system,
        )

    def execute_state(self, state_machine_symbol_id, events=None, schedule=None, performer=None,
                      trace=False, advance=None, seed=None, draws=None, clock_step=0.0):
        """Execute one of this model's state machines.

        Args:
            state_machine_symbol_id (str): FQN of the state machine definition
                or usage
            events (list, optional): Event names to process, in order
            schedule (str, optional): Scheduling policy the run resolves its
                choice points under, as for :meth:`execute_action`;
                ``"explore"`` belongs to :meth:`explore_state`
            performer (str, optional): The object the machine runs on, as for
                :meth:`execute_action`; an object exhibiting the machine runs
                the one it exhibits, hearing its siblings over their connectors.
                Guards and actions read and write the object's feature values
            trace (bool): Whether to return the run's typed execution trace;
                requires the ``state_trace`` capability

        Returns:
            dict: {'states_visited': [...], 'final_context': {...}, 'final_time': float,
                'trace': [DocumentEvent, ...], 'trace_dropped': int};
                ``final_context`` also holds the performer's attributes under
                ``this.`` (``'this.speed'``); a context value the wire format
                cannot represent is reported as an UnsupportedValueError in its
                place; ``final_time`` is the run's simulation clock when it
                ended, in seconds

        Raises:
            ValueError: If the schedule explores
            ExecutionError: If the state machine could not be executed; a
                traced failure carries its partial ``trace`` and
                ``trace_dropped``
            ModelNotFoundError: If the service no longer holds this model
            MissingCapabilityError: If a schedule is given and the service
                predates ``schedule``, a performer and it predates ``performer``,
                or trace is requested and it predates ``state_trace``
            InvalidRequestError: If the schedule names no policy
        """
        return self._client.execute_state(
            state_machine_symbol_id, self._hash, events=events, schedule=schedule,
            performer=performer, trace=trace, advance=advance, seed=seed, draws=draws,
            clock_step=clock_step,
        )

    def explore_state(self, state_machine_symbol_id, events=None, schedule="explore", performer=None):
        """Run one of this model's state machines once per valid order of its choice points.

        Args:
            state_machine_symbol_id (str): FQN of the state machine definition
                or usage
            events (list, optional): Event names to process, in order
            schedule (str, optional): ``"explore"`` or
                ``"explore:runs=<n>,depth=<d>"``
            performer (str, optional): The object the machine runs on, as for
                :meth:`execute_state`; every run makes it anew

        Returns:
            Exploration: Every distinct outcome reached — the state rested in,
                the states entered and the values held — and how the
                exploration ended

        Raises:
            ValueError: If the schedule does not explore
            ExecutionError: If the state machine could not be explored at all
            ModelNotFoundError: If the service no longer holds this model
            MissingCapabilityError: If the service predates ``schedule_explore``,
                or ``performer`` when a performer is given
            InvalidRequestError: If the schedule's options are malformed
        """
        return self._client.explore_state(
            state_machine_symbol_id, self._hash, events=events, schedule=schedule, performer=performer
        )

    def verify_constraint(self, symbol_id, subject=None, engine=None, question=None,
                          arguments=None, named_arguments=None):
        """Ask whether one of this model's constraints holds.

        Args:
            symbol_id (str): FQN of the constraint definition or usage
            subject (str, optional): FQN of a part/usage to instantiate and
                evaluate against, so the verdict is about concrete values
            engine (str, optional): The engine to ask: ``"auto"`` (the
                default), ``"all"``, or one by name, as
                :meth:`~opensysml.Connection.verify_constraint` takes it
            question (str, optional): The question to ask: ``"evaluate"`` (the
                default), ``"holds"`` whether the claim holds for every
                assignment the free features can take, or ``"satisfiable"``
                whether any assignment satisfies it
            arguments (list, optional): Positional arguments bound to the
                element's ``in`` parameters in declaration order
            named_arguments (dict, optional): Arguments by parameter name

        Returns:
            Verdict: The answer; false is the model's answer, not an exception

        Raises:
            WrongKindError: If symbol_id names an element that is not a
                constraint
            ExecutionError: If the request could not be answered at all
        """
        return self._client.verify_constraint(
            symbol_id, self._hash, subject_symbol_id=subject, engine=engine,
            question=question, arguments=arguments, named_arguments=named_arguments,
        )

    def verify_requirement(self, symbol_id, subject=None, engine=None, question=None,
                           arguments=None, named_arguments=None):
        """Ask whether one of this model's requirements is satisfied.

        Args:
            symbol_id (str): FQN of the requirement definition or usage
            subject (str, optional): FQN of a part/usage to instantiate and
                evaluate against
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`
            question (str, optional): The question to ask, as for
                :meth:`verify_constraint`
            arguments (list, optional): Positional arguments bound to the
                element's ``in`` parameters in declaration order
            named_arguments (dict, optional): Arguments by parameter name

        Returns:
            Verdict: The answer

        Raises:
            WrongKindError: If symbol_id names an element that is not a
                requirement
            ExecutionError: If the request could not be answered at all
        """
        return self._client.verify_requirement(
            symbol_id, self._hash, subject_symbol_id=subject, engine=engine,
            question=question, arguments=arguments, named_arguments=named_arguments,
        )

    def verify_satisfaction(self, symbol_id=None, engine=None, question=None):
        """Ask whether this model's satisfaction assertions hold.

        This is the scriptable form of "does this model satisfy its
        requirements?": every ``assert satisfy ... by ...`` the model states,
        each evaluated against an object of its subject.

        Args:
            symbol_id (str, optional): FQN limiting evaluation to the assertions
                stated within that element, or to that element itself when it is
                a named satisfaction assertion
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`
            question (str, optional): The question to ask, as for
                :meth:`verify_constraint`

        Returns:
            list[Verdict]: One verdict per assertion, in declaration order. An
                element stating none gives an empty list.

        Raises:
            WrongKindError: If symbol_id names an element that can state no
                satisfaction assertion
            ExecutionError: If the request could not be answered at all
        """
        return self._client.verify_satisfaction(
            self._hash, symbol_id=symbol_id, engine=engine, question=question,
        )

    def satisfied(self, symbol_id=None):
        """Whether every satisfaction assertion evaluated holds.

        A model stating no assertion is trivially satisfied, so read this
        together with :meth:`verify_satisfaction` where that matters. An
        assertion that could not be evaluated is not a holding one.

        Args:
            symbol_id (str, optional): FQN limiting evaluation, as in
                :meth:`verify_satisfaction`

        Returns:
            bool: True when no assertion fails
        """
        return all(v.holds for v in self.verify_satisfaction(symbol_id))

    def validate_instance(self, symbol_id, engine=None):
        """Check every assertion about an object of one of this model's parts.

        This is the scriptable form of ``sysml -validate=<object>``: an object
        of the part is built, and each asserted constraint, requirement and
        satisfaction assertion in its tree is evaluated against the object
        carrying it, nested parts and every element of a collection included.

        Args:
            symbol_id (str): FQN of the part definition or usage an object of
                which is validated
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`

        Returns:
            Validation: One verdict per assertion and the object's own; truthy
                when every assertion holds and the whole tree was reached

        Raises:
            ExecutionError: If the request could not be answered at all
        """
        return self._client.validate_instance(symbol_id, self._hash, engine=engine)

    def calc(self, symbol_id, arguments=None, engine=None, unit_system=None):
        """Invoke one of this model's calculations.

        Args:
            symbol_id (str): FQN of the calc definition or usage
            arguments (list, optional): Positional arguments, as Python values
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in; unset leaves
                each result in the unit its operation gives. No value or
                verdict depends on it

        Returns:
            CalcResult: The value returned, or the outputs a calc usage computed

        Raises:
            WrongKindError: If symbol_id names an element that is not a calc
            ExecutionError: If the calculation could not be evaluated
        """
        return self._client.calc(
            symbol_id, self._hash, arguments=arguments, engine=engine, unit_system=unit_system
        )

    def run_analysis(self, symbol_id, subject=None, arguments=None,
                     named_arguments=None, schedule=None, engine=None, tool_dry_run=False,
                     unit_system=None):
        """Run one of this model's analysis cases.

        Args:
            symbol_id (str): FQN of the analysis case definition or usage
            subject (str, optional): FQN of a part/usage to instantiate and run
                the case on; a usage binding its own subject needs none
            arguments (list, optional): Positional arguments for the case's
                ``in`` parameters, as Python values
            named_arguments (dict, optional): Arguments by parameter name
            schedule (str, optional): Scheduling policy the actions the case
                performs resolve their choice points under, as for
                :meth:`execute_action`; ``"explore"`` belongs to
                :meth:`explore_analysis`
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`; ``"explore"`` belongs to
                :meth:`explore_analysis`
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in; unset leaves
                each result in the unit its operation gives. No value or
                verdict depends on it

        Returns:
            AnalysisResult: The outputs the case computed and the verdict of
                its objective and assertions

        Raises:
            ValueError: If the schedule or the engine explores
            WrongKindError: If symbol_id names an element that is not an
                analysis case
            ExecutionError: If the case could not run
            InvalidRequestError: If the schedule names no policy, or the
                engine names none the service registers
        """
        return self._client.run_analysis(
            symbol_id, self._hash, subject=subject, arguments=arguments,
            named_arguments=named_arguments, schedule=schedule, engine=engine,
            tool_dry_run=tool_dry_run, unit_system=unit_system,
        )

    def explore_analysis(self, symbol_id, subject=None, arguments=None,
                         named_arguments=None, schedule="explore", unit_system=None):
        """Run one of this model's analysis cases once per valid order of its actions' choice points.

        Args:
            symbol_id (str): FQN of the analysis case definition or usage
            subject (str, optional): FQN of a part/usage to instantiate and run
                the case on
            arguments (list, optional): Positional arguments, as Python values
            named_arguments (dict, optional): Arguments by parameter name
            schedule (str, optional): ``"explore"`` or
                ``"explore:runs=<n>,depth=<d>"``
            unit_system (str, optional): "si" or "us-customary", the unit
                system every computed quantity is reported in; unset leaves
                each result in the unit its operation gives. No value or
                verdict depends on it

        Returns:
            Exploration: Every distinct outcome reached — the case's outputs and
                its objective and assertion verdicts — and how the exploration
                ended

        Raises:
            ValueError: If the schedule does not explore
            WrongKindError: If symbol_id names an element that is not an
                analysis case
            ExecutionError: If the case could not be explored at all
            MissingCapabilityError: If the service predates ``schedule_explore``
            InvalidRequestError: If the schedule's options are malformed
        """
        return self._client.explore_analysis(
            symbol_id, self._hash, subject=subject, arguments=arguments,
            named_arguments=named_arguments, schedule=schedule, unit_system=unit_system,
        )

    def run_sweep(self, symbol_id, ranges, subject=None, arguments=None,
                  named_arguments=None, samples=0, seed=0, engine=None):
        """Run one of this model's analysis cases or calcs once per swept row.

        Args:
            symbol_id (str): FQN of the analysis case or calc
            ranges (dict): Range per swept parameter, ``{"speed": (0, 10, 2)}``
            subject (str, optional): FQN of a part/usage to instantiate and run
                an analysis case on
            arguments (list, optional): Positional arguments every row binds
            named_arguments (dict, optional): Arguments by name every row binds
            samples (int, optional): Rows to draw rather than step through
            seed (int, optional): Seed the draws are taken from
            engine (str, optional): The engine to ask, as for
                :meth:`verify_constraint`

        Returns:
            SweepTable: One row per run, in the order the runs were made

        Raises:
            WrongKindError: If symbol_id names neither an analysis case nor a calc
            ExecutionError: If no run followed from the request
        """
        return self._client.run_sweep(
            symbol_id, self._hash, ranges, subject=subject,
            arguments=arguments, named_arguments=named_arguments,
            samples=samples, seed=seed, engine=engine,
        )

    def run_runs(self, action=None, analysis=None, runs=1, seed=None, draws=None, clock_step=0.0,
                 observe=(), inputs=None, performer=None, subject=None, arguments=None,
                 named_arguments=None, engine=None) -> RunsResult:
        """Run one of this model's actions, or Monte Carlo cases, ``runs`` times.

        See :meth:`Connection.run_runs` for the arguments.

        Returns:
            RunsResult: The table, each observable's distribution and a case's
            conclusion over the sample
        """
        return self._client.run_runs(
            self._hash, action=action, analysis=analysis, runs=runs, seed=seed, draws=draws,
            clock_step=clock_step, observe=observe, inputs=inputs, performer=performer,
            subject=subject, arguments=arguments, named_arguments=named_arguments, engine=engine,
        )

    def self_check(self, packages=()) -> SelfCheckResult:
        """Apply the reflective SysMLValidation constraints, and those of the
        rule packages named, to every element of this model.

        Args:
            packages (list[str], optional): FQNs of rule packages

        Returns:
            SelfCheckResult: Every finding and the counts over them
        """
        return self._client.self_check(self._hash, packages=packages)

    def record_run(self, symbol_id, subject=None, arguments=None, named_arguments=None, into=None,
                   ranges=None, runs=0, seed=None, engine=None) -> Recording:
        """Run one of this model's analysis cases and record the runs into it.

        See :meth:`Connection.record_run` for the arguments.

        Returns:
            Recording: The runs' report, what the model gained and the
            notation the records were written into
        """
        return self._client.record_run(
            symbol_id, self._hash, subject=subject, arguments=arguments,
            named_arguments=named_arguments, into=into, ranges=ranges, runs=runs, seed=seed,
            engine=engine,
        )

    def __getitem__(self, name):
        """Look a symbol up by short name or FQN, raising when there is none.

        The raising counterpart of :meth:`find`: ``model["Vehicle"].attributes()``
        names the symbol that is missing, where ``find`` would return None and
        fail as an AttributeError on it one call later.

        Args:
            name (str): Short name ("Vehicle") or FQN ("Demo::Vehicle")

        Returns:
            Symbol: The matching symbol

        Raises:
            SymbolNotFoundError: If the model declares no such symbol. Also a
                KeyError, and it names the closest declared names.
        """
        symbol = self.find(name)
        if symbol is None:
            raise SymbolNotFoundError(name, self._near_names(name))
        return symbol

    def __contains__(self, name):
        """Whether a short name or FQN names a symbol in this model."""
        return self.find(name) is not None

    def _near_names(self, name):
        """Declared names close enough to ``name`` to be what was meant.

        Both short names and FQNs are candidates, since either is accepted by a
        lookup and either may have been mistyped.
        """
        if self._client.server_info().has(CAPABILITY_QUERY):
            declared = [
                (element.id, element.get(_PROPERTY_NAME, ""))
                for element in self._client.query(self._hash, select=[_PROPERTY_NAME])
            ]
        else:
            declared = [(child.id, child.name) for child in self._walk()]
        candidates = []
        for fqn, short_name in declared:
            if short_name:
                candidates.append(short_name)
            if fqn and fqn != short_name:
                candidates.append(fqn)
        return difflib.get_close_matches(name, candidates, n=3)

    def __str__(self):
        """String representation: 'Model: name (kind)'."""
        return f"Model: {self.root.name} ({self.root.kind})"
    
    def __repr__(self):
        """Detailed representation."""
        diag_count = len(self.diagnostics)
        return (
            f"Model(hash={self.hash!r}, root={self.root.name!r}, "
            f"diagnostics={diag_count})"
        )
    
    def _repr_html_(self):
        """IPython rich display: tree view + diagnostic summary."""
        from html import escape
        
        # Count diagnostics by severity
        errors = sum(1 for d in self.diagnostics if d.severity == 'error')
        warnings = sum(1 for d in self.diagnostics if d.severity == 'warning')
        
        # Build HTML
        html = [
            '<div style="font-family: monospace; padding: 10px; border: 1px solid #ccc;">',
            f'<h3>Model: {escape(self.root.name)}</h3>',
            f'<p><strong>Hash:</strong> <code>{escape(self.hash[:12])}...</code></p>',
            f'<p><strong>Root Kind:</strong> {escape(self.root.kind)}</p>',
        ]
        
        # Diagnostic summary
        if self.diagnostics:
            html.append('<p><strong>Diagnostics:</strong>')
            if errors:
                html.append(f' <span style="color: red;">{errors} error(s)</span>')
            if warnings:
                html.append(f' <span style="color: orange;">{warnings} warning(s)</span>')
            html.append('</p>')
            
            # Show first 5 diagnostics
            html.append('<ul style="margin-top: 5px;">')
            for diag in self.diagnostics[:5]:
                color = 'red' if diag.severity == 'error' else 'orange'
                html.append(f'<li style="color: {color};">{escape(diag.message)} (line {diag.span.start_line})</li>')
            if len(self.diagnostics) > 5:
                html.append(f'<li>... and {len(self.diagnostics) - 5} more</li>')
            html.append('</ul>')
        else:
            html.append('<p style="color: green;"><strong>✓</strong> No diagnostics</p>')
        
        html.append('</div>')
        return ''.join(html)
