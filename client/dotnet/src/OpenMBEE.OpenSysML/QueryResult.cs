using System;
using System.Collections.Generic;

namespace OpenMBEE.OpenSysML;

/// <summary>
/// What a query selected: its elements, in the order the model declares them. A query that matches nothing answers
/// with no elements; one the service cannot evaluate is refused instead.
/// </summary>
public sealed record QueryResult
{
    /// <summary>Creates a result.</summary>
    /// <param name="elements">The elements selected, in declaration order; copied.</param>
    /// <param name="resultView">The answer written as a view; empty when none was asked for.</param>
    /// <exception cref="ArgumentNullException"><paramref name="elements"/> is null.</exception>
    /// <exception cref="ArgumentException">An element is null.</exception>
    internal QueryResult(IEnumerable<QueryElement> elements, string resultView = "")
    {
        Elements = new ValueList<QueryElement>(elements);
        ResultView = resultView;
    }

    /// <summary>The elements selected, in the order the model declares them.</summary>
    public ValueList<QueryElement> Elements { get; }

    /// <summary>
    /// The answer written as a <c>QVTSView::QueryResult</c> view, which <see cref="Model.QueryAsViewAsync"/> and
    /// <see cref="Model.QueryOslcAsViewAsync"/> ask for; empty when none was asked for.
    /// </summary>
    public string ResultView { get; }
}
