using System;
using System.Collections.Generic;

namespace OpenMBEE.OpenSysML;

/// <summary>
/// What an element's declaration writes beyond its name and kind, filled under the
/// <see cref="Capabilities.SymbolWrittenFacts"/> capability and empty without it.
/// </summary>
public sealed record SymbolWrittenFacts
{
    /// <summary>The facts of a service that reports none.</summary>
    internal static SymbolWrittenFacts None { get; } = new(string.Empty, string.Empty, string.Empty, null, null, null, null, null, [], [], [], [], false);

    internal SymbolWrittenFacts(
        string shortName,
        string ownerId,
        string metaclass,
        bool? isIndividual,
        bool? isComposite,
        bool? isReference,
        bool? isEnd,
        DeclaredValue? value,
        IEnumerable<Annotation> documentation,
        IEnumerable<Annotation> comments,
        IEnumerable<Annotation> textualRepresentations,
        IEnumerable<string> annotatedElementIds,
        bool isAnnotating)
    {
        ArgumentNullException.ThrowIfNull(shortName);
        ArgumentNullException.ThrowIfNull(ownerId);
        ArgumentNullException.ThrowIfNull(metaclass);
        ShortName = shortName;
        OwnerId = ownerId;
        Metaclass = metaclass;
        IsIndividual = isIndividual;
        IsComposite = isComposite;
        IsReference = isReference;
        IsEnd = isEnd;
        Value = value;
        Documentation = new ValueList<Annotation>(documentation);
        Comments = new ValueList<Annotation>(comments);
        TextualRepresentations = new ValueList<Annotation>(textualRepresentations);
        AnnotatedElementIds = new ValueList<string>(annotatedElementIds);
        IsAnnotating = isAnnotating;
    }

    /// <summary>The short name; empty when none is written.</summary>
    public string ShortName { get; }

    /// <summary>The id of the owning element; empty for a document's top-level element.</summary>
    public string OwnerId { get; }

    /// <summary>The element's metaclass, as <c>PartUsage</c>.</summary>
    public string Metaclass { get; }

    /// <summary>Whether the element is an individual; null where its metaclass has no such feature.</summary>
    public bool? IsIndividual { get; }

    /// <summary>Whether the feature is composite; null where the metaclass has no such feature.</summary>
    public bool? IsComposite { get; }

    /// <summary>Whether the usage is referential; null where the metaclass has no such feature.</summary>
    public bool? IsReference { get; }

    /// <summary>Whether the feature is an end; null where the metaclass has no such feature.</summary>
    public bool? IsEnd { get; }

    /// <summary>The value the feature's declaration writes; null when it writes none.</summary>
    public DeclaredValue? Value { get; }

    /// <summary>The documentation the element owns, in declaration order.</summary>
    public ValueList<Annotation> Documentation { get; }

    /// <summary>The comments the element owns about itself, in declaration order.</summary>
    public ValueList<Annotation> Comments { get; }

    /// <summary>The textual representations the element owns, in declaration order.</summary>
    public ValueList<Annotation> TextualRepresentations { get; }

    /// <summary>What a comment, documentation, textual representation or metadata usage annotates.</summary>
    public ValueList<string> AnnotatedElementIds { get; }

    /// <summary>Whether the element is an annotating element, which may annotate nothing from any other element.</summary>
    public bool IsAnnotating { get; }
}
