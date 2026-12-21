using System;
using System.Text.RegularExpressions;

namespace OpenMBEE.OpenSysML.Internal.Transport;

/// <summary>The exception for a status the service sent, made the same way by every transport.</summary>
internal static partial class ServiceErrors
{
    /// <summary>
    /// The exception for a status the service sent: <see cref="AuthenticationException"/> for
    /// <see cref="StatusCode.Unauthenticated"/>, saying what the call carried; <see cref="CapabilityException"/>
    /// for <see cref="StatusCode.Unimplemented"/> naming the capability the service does not have, as it refuses a
    /// request needing one; else <see cref="ServiceException"/>.
    /// </summary>
    /// <param name="status">The status; never <see cref="StatusCode.Ok"/>.</param>
    /// <param name="message">What the service said with it.</param>
    /// <param name="method">The method called.</param>
    /// <param name="credentials">Where the credentials the call carried came from.</param>
    /// <param name="innerException">The protocol library's report of the status, if any.</param>
    /// <param name="resultView">The failed query's result view the status carried as a detail; empty for none.</param>
    /// <returns>The exception to raise.</returns>
    internal static OpenSysMLException FromService(
        StatusCode status, string message, string method, CredentialSource credentials, Exception? innerException = null, string resultView = "")
    {
        if (status == StatusCode.Unauthenticated)
        {
            return new AuthenticationException(message, method, credentials != CredentialSource.None, Remedy(credentials), innerException);
        }

        var refusal = new ServiceException(status, message, method, innerException) { ResultView = resultView };
        if (status != StatusCode.Unimplemented || UnavailableCapability().Match(message) is not { Success: true } named)
        {
            return refusal;
        }

        var capability = named.Groups["capability"].Value;
        var remedy = Capabilities.UpgradeRemedy(capability);
        return new CapabilityException(
            capability,
            $"{method} was refused by the service, which does not have the {capability} capability: {message}\n  fix: {remedy}",
            remedy,
            refusal);
    }

    private static string Remedy(CredentialSource credentials)
    {
        var supply = $"ConnectionOptions.Token or ${ConnectionOptions.TokenVariable}";
        return credentials switch
        {
            CredentialSource.Token => "the bearer token ConnectionOptions.Token gives was refused: give the token this service was started with",
            CredentialSource.TokenVariable => $"the bearer token ${ConnectionOptions.TokenVariable} names was refused: give the token this service was started with, by {supply}",
            CredentialSource.PrivateService =>
                "the private service ConnectionOptions.UserLibraryPath started refused the token it was started with: close the connection and open another",
            CredentialSource.Header => $"the authorization header ConnectionOptions.Headers gives was refused: correct it, or remove it and give the token this service was started with by {supply}",
            _ => $"the service requires a bearer token and none was sent: give the token it was started with, by {supply}",
        };
    }

    // How the service words a request it refuses for a capability it does not have.
    [GeneratedRegex(@"capability ""(?<capability>[a-z][a-z0-9_]*)"" is unavailable", RegexOptions.CultureInvariant)]
    private static partial Regex UnavailableCapability();
}
