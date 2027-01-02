using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using OpenMBEE.OpenSysML.Internal.Mapping;

namespace OpenMBEE.OpenSysML;

public sealed partial class Model
{
    internal const string InvokeElementOperationMethod = "sysml.SysMLService/InvokeElementOperation";

    /// <summary>
    /// Evaluates one operation the KerML or SysML metamodel declares on an element, by its specification name
    /// (<c>specializes</c>, <c>allSupertypes</c>, <c>inheritedMemberships</c>, <c>resolve</c>, <c>directionOf</c>, …),
    /// by the body the specification gives it, over the model with its implied relationships (KerML 8.3.2.1) included.
    /// </summary>
    /// <remarks>
    /// The element is named as <see cref="ElementPropertiesAsync"/> names one. An operation that cannot be answered — the
    /// element's metaclass declares none of that name, the arguments do not fit its parameters, or OpenSysML cannot evaluate
    /// it for the element — says why in <see cref="OperationResult.Unsupported"/> and does not fail the call.
    /// </remarks>
    /// <param name="element">The element to invoke the operation on.</param>
    /// <param name="operation">The operation's specification name.</param>
    /// <param name="arguments">The arguments by parameter name; null or empty for an operation taking none.</param>
    /// <param name="lookup">What <paramref name="element"/> is: a qualified name, an id the service reported, or either (the legacy form).</param>
    /// <param name="cancellationToken">Cancels the call.</param>
    /// <returns>The returned values, or why there are none.</returns>
    /// <exception cref="ArgumentNullException"><paramref name="element"/> or <paramref name="operation"/> is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="element"/> or <paramref name="operation"/> is empty or white space, <paramref name="lookup"/> is not a <see cref="Lookup"/>, or an argument is null; nothing was sent.</exception>
    /// <exception cref="CapabilityException">The service lacks <see cref="Capabilities.ElementOperations"/>; nothing was sent.</exception>
    /// <exception cref="SymbolNotFoundException">The model's element form knows no such element, as the service worded it.</exception>
    /// <exception cref="ModelException">The model has no element form, or an argument names an element it does not know.</exception>
    /// <exception cref="ModelNotFoundException">The service no longer holds the model.</exception>
    /// <exception cref="UnsupportedValueException">A value is of a kind this client does not know.</exception>
    /// <exception cref="ServiceException">The service refused the call.</exception>
    /// <exception cref="TransportException">The call failed in transport, or the answer was malformed.</exception>
    public async Task<OperationResult> InvokeOperationAsync(string element, string operation, IEnumerable<OperationArgument>? arguments = null, Lookup lookup = Lookup.Either, CancellationToken cancellationToken = default)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(element);
        ArgumentException.ThrowIfNullOrWhiteSpace(operation);
        if (!Enum.IsDefined(lookup))
        {
            throw new ArgumentException($"The lookup is {lookup}, which is not a Lookup.", nameof(lookup));
        }

        var given = arguments?.ToList() ?? [];
        if (given.Any(argument => argument is null))
        {
            throw new ArgumentException("An argument is null; give each argument by its parameter's specification name.", nameof(arguments));
        }

        Connection.ThrowIfDisposed();
        Connection.Capabilities.Require(Capabilities.ElementOperations);

        var request = new Wire.InvokeElementOperationRequest { ModelHash = Hash, ElementId = element, Lookup = StatedKind(lookup), Operation = operation, Arguments = { given.Select(ModelWire.OperationArgument) } };
        var response = await Connection.ModelCallAsync<Wire.InvokeElementOperationRequest, Wire.InvokeElementOperationResponse>(InvokeElementOperationMethod, request, cancellationToken).ConfigureAwait(false);
        if (response.Error.Length > 0)
        {
            throw response.Error.StartsWith(ElementNotFound, StringComparison.Ordinal)
                ? new SymbolNotFoundException(element, response.Error, InvokeElementOperationMethod)
                : new ModelException(response.Error, InvokeElementOperationMethod, []);
        }

        return ModelWire.OperationResult(response, InvokeElementOperationMethod);
    }
}
