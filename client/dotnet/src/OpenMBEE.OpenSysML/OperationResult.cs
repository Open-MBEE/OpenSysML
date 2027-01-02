using System;
using System.Collections.Generic;
using System.Linq;

namespace OpenMBEE.OpenSysML;

/// <summary>
/// What one metamodel operation returned for an element, as <see cref="Model.InvokeOperationAsync"/> answers it.
/// </summary>
public sealed record OperationResult
{
    /// <summary>Creates a result, copying its values and the excluded documents.</summary>
    /// <param name="element">The element the operation was invoked on.</param>
    /// <param name="name">The operation's specification name (<c>inheritedMemberships</c>).</param>
    /// <param name="definingClass">The metaclass declaring the operation (<c>Type</c>); empty when the element's metaclass declares no such operation.</param>
    /// <param name="isMany">Whether the operation returns a collection.</param>
    /// <param name="values">The returned values, in order; none for an empty collection or null.</param>
    /// <param name="unsupported">Why there is no answer; empty for an operation that is answered.</param>
    /// <param name="excludedDocuments">The documents the model was read without; null for none.</param>
    /// <exception cref="ArgumentNullException">An argument other than <paramref name="excludedDocuments"/> is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="values"/> or <paramref name="excludedDocuments"/> holds a null.</exception>
    internal OperationResult(ElementRef element, string name, string definingClass, bool isMany, IEnumerable<ElementPropertyValue> values, string unsupported, IEnumerable<ExcludedDocument>? excludedDocuments = null)
    {
        ArgumentNullException.ThrowIfNull(element);
        ArgumentNullException.ThrowIfNull(name);
        ArgumentNullException.ThrowIfNull(definingClass);
        ArgumentNullException.ThrowIfNull(unsupported);
        Element = element;
        Name = name;
        DefiningClass = definingClass;
        IsMany = isMany;
        Values = new ValueList<ElementPropertyValue>(values);
        Unsupported = unsupported;
        ExcludedDocuments = excludedDocuments is null ? default : new ValueList<ExcludedDocument>(excludedDocuments);
    }

    /// <summary>The element the operation was invoked on, whose <see cref="ElementRef.Id"/> names it again.</summary>
    public ElementRef Element { get; }

    /// <summary>The operation's specification name (<c>inheritedMemberships</c>).</summary>
    public string Name { get; }

    /// <summary>The metaclass declaring the operation (<c>Type</c>); empty when the element's metaclass declares no such operation.</summary>
    public string DefiningClass { get; }

    /// <summary>Whether the operation returns a collection; a single-valued operation has at most one value.</summary>
    public bool IsMany { get; }

    /// <summary>The returned values, in order; none for an empty collection or null.</summary>
    public ValueList<ElementPropertyValue> Values { get; }

    /// <summary>
    /// Why there is no answer: the element's metaclass declares no such operation, the arguments do not fit its
    /// parameters, or OpenSysML cannot evaluate it for the element. Empty for an operation that is answered.
    /// </summary>
    public string Unsupported { get; }

    /// <summary>The documents the model was read without, each with why; empty when the whole model was read.</summary>
    public ValueList<ExcludedDocument> ExcludedDocuments { get; }

    /// <summary>Whether the operation was answered, with or without values.</summary>
    public bool IsSupported => Unsupported.Length == 0;

    /// <summary>The one value of a single-valued result; null when the operation returned null.</summary>
    public ElementPropertyValue? Value => Values.IsEmpty ? null : Values[0];

    /// <summary>The elements among the values, in order.</summary>
    public ValueList<ElementRef> Elements => new(Values.OfType<ElementPropertyValue.ElementValue>().Select(value => value.Element));

    /// <summary>The result, as <c>allSupertypes = [Demo::Pair, Demo::Unit]</c>, or the operation and why it has no answer.</summary>
    /// <returns>The result's text.</returns>
    public override string ToString() => IsSupported ? $"{Name} = [{string.Join(", ", Values)}]" : $"{Name}: {Unsupported}";
}
