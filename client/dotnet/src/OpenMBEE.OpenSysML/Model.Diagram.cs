using System;
using System.Threading;
using System.Threading.Tasks;
using OpenMBEE.OpenSysML.Internal.Mapping;

namespace OpenMBEE.OpenSysML;

public sealed partial class Model
{
    internal const string ImportDiagramMethod = "sysml.SysMLService/ImportDiagram";

    /// <summary>
    /// Imports an edited draw.io file of one of this model's views, as <c>sysml -import-diagram</c> does: a moved or
    /// resized cell, a rerouted edge, a restyled shape, a note or a picture becomes a layout annotation, and a retyped
    /// label renames the element with every reference to it. The edited model is parsed and held by the service under
    /// a hash of its own, which <see cref="DiagramImportResult.Model"/> names; this model is left as it was, and
    /// nothing is written to disk.
    /// </summary>
    /// <remarks>
    /// The file is one the service drew of the view (<see cref="RenderViewOptions"/>, the draw.io form) and a user
    /// then edited: its cells name the elements they draw. A rename the model refuses is a notice in
    /// <see cref="DiagramImportResult.Notices"/>, and the other edits are still made. A lost answer does not prove the
    /// import was not made. With <see cref="DiagramImportOptions.Structure"/> the file authors the model as well, and
    /// what it declares, connects and deletes leads <see cref="DiagramImportResult.Edits"/>.
    /// </remarks>
    /// <param name="drawio">The draw.io file's text.</param>
    /// <param name="options">The page, where the annotations go, whether the model is changed and whether its documents are accepted; null for <see cref="DiagramImportOptions.Default"/>.</param>
    /// <param name="cancellationToken">Cancels the call.</param>
    /// <returns>The edits, what the file left alone, the edited notation and the imported model; on a dry run, no model.</returns>
    /// <exception cref="ArgumentNullException"><paramref name="drawio"/> is null.</exception>
    /// <exception cref="ArgumentException">The view named is empty text; nothing was sent.</exception>
    /// <exception cref="CapabilityException">The service lacks <see cref="Capabilities.ImportDiagram"/>, or <see cref="Capabilities.ImportDiagramStructure"/> when <see cref="DiagramImportOptions.Structure"/> is set; nothing was sent.</exception>
    /// <exception cref="ModelException">The model refused the edits, with the diagnostics they raised. Nothing was changed.</exception>
    /// <exception cref="ModelNotFoundException">The service no longer holds the model.</exception>
    /// <exception cref="ServiceException">
    /// The service refused the call: <see cref="StatusCode.InvalidArgument"/> for empty text, text that is no draw.io file or a view
    /// the file has no page of; <see cref="StatusCode.FailedPrecondition"/> for a model of several documents when
    /// <see cref="DiagramImportOptions.AcceptDocuments"/> is false.
    /// </exception>
    /// <exception cref="TransportException">The call failed in transport, or the answer was malformed.</exception>
    public async Task<DiagramImportResult> ImportDiagramAsync(string drawio, DiagramImportOptions? options = null, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(drawio);
        Connection.ThrowIfDisposed();
        options ??= DiagramImportOptions.Default;
        if (options.View is { Length: 0 })
        {
            throw new ArgumentException("A view is named by a qualified name that is not empty; null imports the file's only page.", nameof(options));
        }

        Connection.Capabilities.Require(Capabilities.ImportDiagram);
        if (options.Structure)
        {
            Connection.Capabilities.Require(Capabilities.ImportDiagramStructure);
        }

        var request = new Wire.ImportDiagramRequest
        {
            ModelHash = Hash,
            Content = drawio,
            View = options.View ?? string.Empty,
            Inline = options.Inline,
            DryRun = options.DryRun,
            AcceptDocuments = options.AcceptDocuments,
            Structure = options.Structure,
        };
        var response = await Connection.ModelCallAsync<Wire.ImportDiagramRequest, Wire.ImportDiagramResponse>(ImportDiagramMethod, request, cancellationToken).ConfigureAwait(false);
        return DiagramWire.Import(
            response,
            ImportDiagramMethod,
            options.DryRun,
            hash => hash == Hash ? this : new Model(Connection, hash, ImportDiagramMethod, default, default, default, null, default));
    }
}
