using System;
using System.Linq;

namespace OpenMBEE.OpenSysML.Internal.Mapping;

/// <summary>Reads the answer of a draw.io import.</summary>
internal static class DiagramWire
{
    /// <summary>Reads an import: its edits, what the file left alone, and the notation and model it made.</summary>
    /// <param name="response">The answer.</param>
    /// <param name="method">The method answered.</param>
    /// <param name="dryRun">Whether the import was a dry run, which makes no model.</param>
    /// <param name="model">The handle of the model an answer names by hash.</param>
    /// <exception cref="ModelException">The answer reports that the model refused the edits.</exception>
    /// <exception cref="TransportException">The answer is malformed.</exception>
    internal static DiagramImportResult Import(Wire.ImportDiagramResponse response, string method, bool dryRun, Func<string, Model> model)
    {
        if (response.Error.Length > 0)
        {
            if (response.Documents.Count > 0 || response.Content.Length > 0 || response.ModelHash.Length > 0)
            {
                throw TransportException.Malformed(method, "a refused import beside the notation or the model it made, which a refusal never carries: the model is as it was");
            }

            throw new ModelException(response.Error, method, ModelWire.Diagnostics(response.Diagnostics));
        }

        if (response.View.Length == 0)
        {
            throw TransportException.Malformed(method, "an import that does not name the view it imported");
        }

        if (dryRun ? response.ModelHash.Length > 0 : response.ModelHash.Length == 0)
        {
            throw TransportException.Malformed(method, dryRun ? "a model for a dry run, which makes none" : "neither the imported model's hash nor a refusal");
        }

        var edits = response.Edits.Select((edit, i) => Edit(edit, i, method)).ToList();
        EditWire.DocumentNames(response.Documents, method);
        return new DiagramImportResult(
            response.View,
            edits,
            response.Unmatched,
            response.Unknown,
            response.Deleted,
            response.Notices,
            response.Content.Length > 0 ? response.Content : null,
            RunsWire.Documents(response.Documents),
            dryRun ? null : model(response.ModelHash));
    }

    private static DiagramEdit Edit(Wire.DiagramEdit edit, int i, string method)
    {
        if (edit.Kind.Length == 0)
        {
            throw TransportException.Malformed(method, $"edits[{i}] without its kind, which every edit names");
        }

        return new DiagramEdit(edit.Kind, edit.Target, edit.NewName.Length > 0 ? edit.NewName : null, edit.Label.Length > 0 ? edit.Label : null, edit.Cell);
    }
}
