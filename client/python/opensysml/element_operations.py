"""Invoking the operations the KerML and SysML metamodels declare.

The ``InvokeElementOperation`` RPC evaluates one operation of an element's
metaclass by its specification name — ``specializes``, ``allSupertypes``,
``inheritedMemberships``, ``resolve``, ``directionOf``, ``isSubactionUsage``,
... — by the body the specification gives it, over the model with its implied
relationships included. Arguments are given by parameter name and results are
spelled as :mod:`opensysml.element_properties` spells property values.
"""

from dataclasses import dataclass, field
from typing import List, Optional

from opensysml.element_properties import (
    ElementIdentity,
    ExcludedDocument,
    PropertyValue,
    element_identity_of,
    property_value_of,
)
from opensysml.proto import sysml_pb2


@dataclass(frozen=True)
class OperationResult:
    """What one operation returned for an element.

    Attributes:
        element: The element the operation was invoked on.
        name: The operation's specification name (``"inheritedMemberships"``).
        defining_class: The metaclass declaring the operation (``"Type"``);
            empty when the element's metaclass declares no such operation.
        many: Whether the operation returns a collection.
        values: The returned values in order; empty for an empty collection or
            null.
        unsupported: Why there is no answer: the metaclass declares no such
            operation, the arguments do not fit its parameters, or OpenSysML
            cannot evaluate it for the element. Empty for an answered operation.
        excluded_documents: The documents the model was read without.
    """

    element: ElementIdentity
    name: str
    defining_class: str = ""
    many: bool = False
    values: List[PropertyValue] = field(default_factory=list)
    unsupported: str = ""
    excluded_documents: List[ExcludedDocument] = field(default_factory=list)

    @property
    def value(self) -> Optional[PropertyValue]:
        """The one value of a single-valued result, ``None`` when it is null."""
        return self.values[0] if self.values else None

    @property
    def elements(self) -> List[ElementIdentity]:
        """The element references among the values, in order."""
        return [v for v in self.values if isinstance(v, ElementIdentity)]

    @property
    def supported(self) -> bool:
        """Whether the operation was answered, with or without values."""
        return not self.unsupported


def _argument_value(value) -> sysml_pb2.ElementPropertyValue:
    """Encode one argument value: an element (an identity, a symbol or anything with an
    ``id``), a Boolean, an integer, a real or a string."""
    if isinstance(value, bool):
        return sysml_pb2.ElementPropertyValue(bool_value=value)
    if isinstance(value, int):
        return sysml_pb2.ElementPropertyValue(int_value=value)
    if isinstance(value, float):
        return sysml_pb2.ElementPropertyValue(real_value=value)
    if isinstance(value, str):
        return sysml_pb2.ElementPropertyValue(string_value=value)
    identity = getattr(value, "id", None)
    if isinstance(identity, str) and identity:
        return sysml_pb2.ElementPropertyValue(element=sysml_pb2.ElementRef(id=identity))
    raise TypeError(f"an operation argument is an element, str, bool, int or float, not {type(value).__name__}")


def operation_arguments(arguments) -> List[sysml_pb2.ElementOperationArgument]:
    """Encode keyword arguments by parameter name. ``None`` leaves the parameter out (null);
    a list, tuple or set gives a collection its values; a string given for an element
    parameter names the element by qualified name or id."""
    encoded = []
    for name, value in arguments.items():
        if value is None:
            continue
        values = value if isinstance(value, (list, tuple, set, frozenset)) else [value]
        encoded.append(
            sysml_pb2.ElementOperationArgument(name=name, values=[_argument_value(v) for v in values])
        )
    return encoded


def merged_arguments(arguments, keywords) -> dict:
    """One mapping of the arguments given as a mapping and as keywords; a parameter given
    both ways is a ``TypeError``."""
    merged = dict(arguments or {})
    twice = sorted(merged.keys() & keywords.keys())
    if twice:
        raise TypeError(f"given both in arguments and as a keyword: {', '.join(twice)}")
    merged.update(keywords)
    return merged


def operation_result_of(response: sysml_pb2.InvokeElementOperationResponse) -> OperationResult:
    """Decode an ``InvokeElementOperationResponse`` the service answered without error."""
    result = response.result
    return OperationResult(
        element=element_identity_of(response.element),
        name=result.name,
        defining_class=result.defining_class,
        many=result.many,
        values=[property_value_of(v) for v in result.values],
        unsupported=result.unsupported,
        excluded_documents=[
            ExcludedDocument(document=d.document, error=d.error) for d in response.excluded_documents
        ],
    )


class Operations:
    """The operations of one element under their specification names::

        >>> part = model.get("Demo::Pair")
        >>> part.operations.specializes(supertype="Demo::Unit").value
        True
        >>> [str(t) for t in part.operations.allSupertypes().elements]
        ['Demo::Pair', 'Demo::Unit', ...]

    Each attribute is a callable taking the operation's parameters as keyword
    arguments, or as one mapping given first, and answering an
    :class:`OperationResult`.
    """

    def __init__(self, invoke):
        self._invoke = invoke

    def __getattr__(self, operation):
        if operation.startswith("_"):
            raise AttributeError(operation)

        def call(arguments=None, /, **keywords):
            return self._invoke(operation, arguments, **keywords)

        call.__name__ = operation
        return call
