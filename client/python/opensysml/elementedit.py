"""Element transactions: set, create and remove changes on a model's elements,
checked, committed all together or aborted (the ``EditElements`` RPC)."""

from dataclasses import dataclass, field

from opensysml.diagnostic import Diagnostic
from opensysml.edit import AppliedEdit, EditedDocument
from opensysml.proto import sysml_pb2

#: Renames the element and respells every reference to it.
PROPERTY_DECLARED_NAME = "declaredName"
#: A feature's value expression, in notation.
PROPERTY_VALUE = "value"
#: The element's documentation, as plain text.
PROPERTY_DOCUMENTATION = "documentation"


@dataclass(frozen=True)
class ElementId:
    """Names an element of the model by the id the service reported it under."""

    id: str


@dataclass(frozen=True)
class CreatedRef:
    """Names an element a transaction created, for its later changes."""

    handle: str


@dataclass(frozen=True)
class CreatedElement:
    """One element a transaction created.

    Attributes:
        id: The id the edited model reports the element under, which names an
            unnamed element too.
        qualified_name: Its qualified name in the edited model; empty for an
            unnamed element.
    """

    id: str
    qualified_name: str


@dataclass(frozen=True)
class ElementEditReport:
    """What a check or a commit of an :class:`ElementEdit` answers.

    Attributes:
        text_edits: The text each change replaced; ``operation_index`` is the
            change's position in the transaction.
        created: The elements the transaction created, in the order it did.
        removed: The ids of the elements the transaction removed.
        findings: Every diagnostic of the edited model.
        documents: The notation of every document a commit rewrote, and of
            the one document of a model either way; empty for a check.
        model_hash: The hash the service caches the committed model under;
            empty for a check.
    """

    text_edits: list = field(default_factory=list)
    created: list = field(default_factory=list)
    removed: list = field(default_factory=list)
    findings: list = field(default_factory=list)
    documents: list = field(default_factory=list)
    model_hash: str = ""


def _ref(element):
    """The wire reference of an element named by qualified name, id or handle."""
    if isinstance(element, CreatedRef):
        return sysml_pb2.EditElementRef(created=element.handle)
    if isinstance(element, ElementId):
        return sysml_pb2.EditElementRef(element_id=element.id)
    if isinstance(element, str):
        return sysml_pb2.EditElementRef(qualified_name=element)
    raise TypeError(f"an element is named by a qualified name, an ElementId or a created element, not {element!r}")


class ElementEdit:
    """A transaction of element changes on a model.

    ``set``, ``create`` and ``remove`` collect changes and send nothing;
    ``check`` reports what committing them would do; ``commit`` makes all of
    them or none; ``abort`` drops them. After a commit the edit is of the
    committed model and collects the next transaction. An element of the model
    is named by its qualified name (a ``str``) or an :class:`ElementId`, as the
    model the transaction began on names it; an element the transaction
    created by what ``create`` returned.
    """

    def __init__(self, connection, model_hash):
        self._connection = connection
        self._model_hash = model_hash
        self._changes = []
        self._created = 0

    @property
    def model_hash(self):
        """The hash of the model the collected changes are of."""
        return self._model_hash

    def __len__(self):
        return len(self._changes)

    def set(self, element, property, value):
        """Set a property of an element: ``declaredName``, ``value`` or ``documentation``."""
        self._changes.append(sysml_pb2.ElementChange(
            set=sysml_pb2.SetElementProperty(element=_ref(element), property=property, value=value)))
        return self

    def create(self, owner, kind, name="", type="", multiplicity="", value="", specializes=(), redefines=(),
               is_abstract=False, is_default=False, direction="", doc="", document=None):
        """Create an element owned by ``owner``, or in the root of ``document``
        (``""`` the one document of a single-document model) when ``owner`` is None.
        With both, ``document`` chooses the declaration of a package several documents declare.

        Returns:
            CreatedRef: The name later changes of this transaction know the element by
        """
        if owner is None and document is None:
            raise ValueError("create needs an owner or a document")
        self._created += 1
        handle = f"created{self._created}"
        member = sysml_pb2.AddMemberEdit(
            kind=kind, name=name, type=type, multiplicity=multiplicity, value=value,
            specializes=list(specializes), redefines=list(redefines), is_abstract=is_abstract,
            is_default=is_default, direction=direction, doc=doc)
        create = sysml_pb2.CreateElement(handle=handle, member=member)
        if document is not None:
            create.document = document
        if owner is not None:
            create.owner.CopyFrom(_ref(owner))
        self._changes.append(sysml_pb2.ElementChange(create=create))
        return CreatedRef(handle)

    def remove(self, element):
        """Remove an element with everything it owns. What refers to it from outside is
        removed or rewritten by another change of the transaction, before this one or
        after: there is no cascade."""
        self._changes.append(sysml_pb2.ElementChange(remove=sysml_pb2.RemoveElement(element=_ref(element))))
        return self

    def check(self):
        """Report what committing the collected changes would do, changing
        nothing; the changes stay collected.

        Raises:
            EditError: If the model would refuse the transaction; ``change_index``
                is the position of the change refused, or -1
        """
        return self._send(check=True)

    def commit(self):
        """Make the collected changes, all or none. On success this edit is of
        the committed model and is empty.

        Raises:
            EditError: If the model refused the transaction: nothing was
                changed and the changes stay collected
        """
        report = self._send(check=False)
        self._model_hash = report.model_hash
        self.abort()
        return report

    def abort(self):
        """Drop the collected changes, and with them the elements they created."""
        self._changes = []

    def _send(self, check):
        return self._connection.edit_elements(self._model_hash, self._changes, check=check)


def report_of(response):
    """Read an ``EditElementsResponse`` that refused nothing as an :class:`ElementEditReport`."""
    return ElementEditReport(
        text_edits=[AppliedEdit(operation_index=a.operation_index, target=a.target, offset=a.offset,
                                length=a.length, old_text=a.old_text, new_text=a.new_text, document=a.document)
                    for a in response.text_edits],
        created=[CreatedElement(id=c.element_id, qualified_name=c.qualified_name) for c in response.created],
        removed=list(response.removed),
        findings=[Diagnostic(d) for d in response.findings],
        documents=[EditedDocument(name=d.name, content=d.content) for d in response.documents],
        model_hash=response.model_hash,
    )
