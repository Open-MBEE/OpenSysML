using System;
using System.Text.Json;
using Google.Protobuf;
using Google.Protobuf.WellKnownTypes;

namespace OpenMBEE.OpenSysML.Internal.Transport;

/// <summary>
/// Reads the details a refusal carries beside its status: a failed query's <c>QueryResultView</c>, which a gRPC
/// status carries in <see cref="GrpcTrailer"/> as a <c>google.rpc.Status</c> and a Connect error in its
/// <c>details</c>. A detail that does not read is left out, so it never hides the status it came with.
/// </summary>
internal static class ErrorDetails
{
    /// <summary>The trailer a gRPC status's details travel in, the <c>google.rpc.Status</c> they belong to.</summary>
    internal const string GrpcTrailer = "grpc-status-details-bin";

    // The fields of google.rpc.Status (code 1, message 2, details 3) and of google.protobuf.Any (type_url 1, value 2).
    private const int StatusDetailsField = 3;

    /// <summary>The result view a gRPC status's details carry.</summary>
    /// <param name="status">The <c>google.rpc.Status</c> the trailer holds; null when there is none.</param>
    /// <returns>The view's text; empty when the details hold none.</returns>
    internal static string ResultView(byte[]? status)
    {
        if (status is null || status.Length == 0)
        {
            return string.Empty;
        }

        try
        {
            var input = new CodedInputStream(status);
            uint tag;
            while ((tag = input.ReadTag()) != 0)
            {
                if (WireFormat.GetTagFieldNumber(tag) != StatusDetailsField || WireFormat.GetTagWireType(tag) != WireFormat.WireType.LengthDelimited)
                {
                    input.SkipLastField();
                    continue;
                }

                var detail = Any.Parser.ParseFrom(input.ReadBytes());
                if (detail.Is(Wire.QueryResultView.Descriptor))
                {
                    return detail.Unpack<Wire.QueryResultView>().Text;
                }
            }
        }
        catch (InvalidProtocolBufferException)
        {
        }

        return string.Empty;
    }

    /// <summary>The result view a Connect error's details carry, each a type and its message's bytes in base64.</summary>
    /// <param name="details">The error's <c>details</c> array.</param>
    /// <returns>The view's text; empty when the details hold none.</returns>
    internal static string ResultView(JsonElement details)
    {
        foreach (var detail in details.EnumerateArray())
        {
            if (detail.ValueKind != JsonValueKind.Object
                || !detail.TryGetProperty("type", out var type)
                || type.ValueKind != JsonValueKind.String
                || !type.ValueEquals(Wire.QueryResultView.Descriptor.FullName)
                || !detail.TryGetProperty("value", out var value)
                || value.ValueKind != JsonValueKind.String)
            {
                continue;
            }

            // GetString throws InvalidOperationException on an escaped lone surrogate, which no base64 holds.
            try
            {
                return Wire.QueryResultView.Parser.ParseFrom(Base64(value.GetString()!)).Text;
            }
            catch (Exception error) when (error is FormatException or InvalidProtocolBufferException or InvalidOperationException)
            {
            }
        }

        return string.Empty;
    }

    // Connect writes standard base64 and may leave the padding out.
    private static byte[] Base64(string text) =>
        Convert.FromBase64String((text.Length % 4) switch
        {
            2 => text + "==",
            3 => text + "=",
            _ => text,
        });
}
