using System.Collections.Generic;

namespace OpenMBEE.OpenSysML;

/// <summary>
/// The <c>api-json</c> declarations and annotations a <see cref="ConvertOptions.Projection"/> writes. Its selectors are
/// unioned, and each emitted element is the same element an unprojected conversion writes; one naming nothing writes
/// the whole model. Lists are copied when they are set.
/// </summary>
public sealed class ConvertProjection
{
    private readonly ValueList<string> qualifiedNames;
    private readonly ValueList<string> metaclasses;
    private readonly ValueList<string> annotationTypes;

    /// <summary>Elements selected by their written <c>qualifiedName</c>.</summary>
    /// <exception cref="System.ArgumentNullException">The list is null.</exception>
    /// <exception cref="System.ArgumentException">A name is null.</exception>
    public IReadOnlyList<string> QualifiedNames
    {
        get => qualifiedNames;
        init => qualifiedNames = new ValueList<string>(value);
    }

    /// <summary>Elements selected by their written <c>@type</c>.</summary>
    /// <exception cref="System.ArgumentNullException">The list is null.</exception>
    /// <exception cref="System.ArgumentException">A name is null.</exception>
    public IReadOnlyList<string> Metaclasses
    {
        get => metaclasses;
        init => metaclasses = new ValueList<string>(value);
    }

    /// <summary>
    /// Annotations selected by their annotating element's metaclass or metadata-definition name, with the elements they
    /// annotate.
    /// </summary>
    /// <exception cref="System.ArgumentNullException">The list is null.</exception>
    /// <exception cref="System.ArgumentException">A name is null.</exception>
    public IReadOnlyList<string> AnnotationTypes
    {
        get => annotationTypes;
        init => annotationTypes = new ValueList<string>(value);
    }

    /// <summary>Whether it names nothing, and so writes the whole model.</summary>
    internal bool IsEmpty => qualifiedNames.IsEmpty && metaclasses.IsEmpty && annotationTypes.IsEmpty;
}
