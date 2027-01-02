using System;
using System.Collections.Generic;
using System.Linq;

namespace OpenMBEE.OpenSysML;

/// <summary>
/// The value of one parameter of a metamodel operation, as <see cref="Model.InvokeOperationAsync"/> sends it. A
/// parameter given no argument is null, or empty for a collection.
/// </summary>
public sealed record OperationArgument
{
    private OperationArgument(string name, IEnumerable<ElementPropertyValue> values)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(name);
        Name = name;
        Values = new ValueList<ElementPropertyValue>(values);
    }

    /// <summary>The parameter's specification name (<c>supertype</c>, <c>excludeImplied</c>).</summary>
    public string Name { get; }

    /// <summary>The values: one for a single-valued parameter, any number for a collection.</summary>
    public ValueList<ElementPropertyValue> Values { get; }

    /// <summary>Elements as an argument, each named by its qualified name or by the id an <see cref="ElementRef"/> carried.</summary>
    /// <param name="name">The parameter's specification name.</param>
    /// <param name="elements">The qualified names or ids; one for a single-valued parameter.</param>
    /// <returns>The argument.</returns>
    /// <exception cref="ArgumentNullException">An argument is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="name"/> or an element is empty or white space.</exception>
    public static OperationArgument Elements(string name, params string[] elements)
    {
        ArgumentNullException.ThrowIfNull(elements);
        if (elements.Any(string.IsNullOrWhiteSpace))
        {
            throw new ArgumentException("An element is null, empty or white space; name each element by its qualified name or id.", nameof(elements));
        }

        return new OperationArgument(name, elements.Select(element => new ElementPropertyValue.ElementValue(new ElementRef(element, string.Empty, string.Empty))));
    }

    /// <summary>A Boolean argument.</summary>
    /// <param name="name">The parameter's specification name.</param>
    /// <param name="value">The truth value.</param>
    /// <returns>The argument.</returns>
    /// <exception cref="ArgumentNullException"><paramref name="name"/> is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="name"/> is empty or white space.</exception>
    public static OperationArgument Boolean(string name, bool value) => new(name, [new ElementPropertyValue.BooleanValue(value)]);

    /// <summary>A String argument, or an enumeration literal (<c>public</c>, <c>in</c>).</summary>
    /// <param name="name">The parameter's specification name.</param>
    /// <param name="text">The text.</param>
    /// <returns>The argument.</returns>
    /// <exception cref="ArgumentNullException">An argument is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="name"/> is empty or white space.</exception>
    public static OperationArgument Text(string name, string text) => new(name, [new ElementPropertyValue.TextValue(text)]);

    /// <summary>An Integer argument; an unbounded upper bound (<c>*</c>) is <c>-1</c>.</summary>
    /// <param name="name">The parameter's specification name.</param>
    /// <param name="value">The integer.</param>
    /// <returns>The argument.</returns>
    /// <exception cref="ArgumentNullException"><paramref name="name"/> is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="name"/> is empty or white space.</exception>
    public static OperationArgument Whole(string name, long value) => new(name, [new ElementPropertyValue.IntegerValue(value)]);

    /// <summary>A Real argument.</summary>
    /// <param name="name">The parameter's specification name.</param>
    /// <param name="value">The real.</param>
    /// <returns>The argument.</returns>
    /// <exception cref="ArgumentNullException"><paramref name="name"/> is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="name"/> is empty or white space.</exception>
    public static OperationArgument Real(string name, double value) => new(name, [new ElementPropertyValue.RealValue(value)]);

    /// <summary>The argument, as <c>supertype = [Demo::Unit]</c>.</summary>
    /// <returns>The argument's text.</returns>
    public override string ToString() => $"{Name} = [{string.Join(", ", Values)}]";
}
