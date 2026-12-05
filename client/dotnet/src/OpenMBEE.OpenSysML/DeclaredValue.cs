using System;

namespace OpenMBEE.OpenSysML;

/// <summary>The value part of a feature's declaration (KerML <c>FeatureValue</c>).</summary>
public sealed record DeclaredValue
{
    internal DeclaredValue(bool isDefault, bool isInitial, string expressionId)
    {
        ArgumentNullException.ThrowIfNull(expressionId);
        IsDefault = isDefault;
        IsInitial = isInitial;
        ExpressionId = expressionId;
    }

    /// <summary>Whether the value is written with <c>default</c>; otherwise it is bound.</summary>
    public bool IsDefault { get; }

    /// <summary>Whether the value is written with <c>:=</c>.</summary>
    public bool IsInitial { get; }

    /// <summary>The value expression's element id, read with <see cref="Lookup.ElementId"/>.</summary>
    public string ExpressionId { get; }
}
