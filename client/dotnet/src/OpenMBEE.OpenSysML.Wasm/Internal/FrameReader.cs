using System;
using System.Globalization;
using System.IO;
using System.Text;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>Splits the module's output into the bodies of its Content-Length frames, as they arrive.</summary>
internal sealed class FrameReader
{
    /// <summary>The most header bytes one frame may carry, the module's own bound on what it reads.</summary>
    internal const int MaxHeaderBytes = 64 << 10;

    private const int InitialBytes = 4 << 10;

    private readonly int maxBodyBytes;
    private byte[] buffer = new byte[InitialBytes];
    private int count;
    private int bodyStart = -1;
    private int bodyLength;

    /// <param name="maxBodyBytes">The largest body a frame may declare.</param>
    internal FrameReader(int maxBodyBytes) => this.maxBodyBytes = maxBodyBytes;

    private static ReadOnlySpan<byte> HeaderEnd => "\r\n\r\n"u8;

    /// <summary>Takes more of the output.</summary>
    internal void Append(ReadOnlySpan<byte> data)
    {
        if (data.Length > buffer.Length - count)
        {
            var grown = new byte[Math.Max(checked(count + data.Length), checked(buffer.Length * 2))];
            buffer.AsSpan(0, count).CopyTo(grown);
            buffer = grown;
        }

        data.CopyTo(buffer.AsSpan(count));
        count += data.Length;
    }

    /// <summary>The next whole body, or null until one has arrived.</summary>
    /// <exception cref="InvalidDataException">The output is not a frame; the reader is of no further use.</exception>
    internal byte[]? Next()
    {
        if (bodyStart < 0)
        {
            var end = buffer.AsSpan(0, count).IndexOf(HeaderEnd);
            if (end > MaxHeaderBytes || (end < 0 && count > MaxHeaderBytes + HeaderEnd.Length))
            {
                throw new InvalidDataException($"a frame header of more than {MaxHeaderBytes} bytes");
            }

            if (end < 0)
            {
                return null;
            }

            bodyLength = ContentLength(buffer.AsSpan(0, end));
            bodyStart = end + HeaderEnd.Length;
        }

        if (count - bodyStart < bodyLength)
        {
            return null;
        }

        var body = buffer.AsSpan(bodyStart, bodyLength).ToArray();
        var consumed = bodyStart + bodyLength;
        count -= consumed;
        bodyStart = -1;
        if (buffer.Length > InitialBytes && count <= InitialBytes)
        {
            var shrunk = new byte[InitialBytes];
            buffer.AsSpan(consumed, count).CopyTo(shrunk);
            buffer = shrunk;
        }
        else
        {
            buffer.AsSpan(consumed, count).CopyTo(buffer);
        }

        return body;
    }

    private int ContentLength(ReadOnlySpan<byte> header)
    {
        int? length = null;
        foreach (var line in Encoding.ASCII.GetString(header).Split("\r\n"))
        {
            var colon = line.IndexOf(':', StringComparison.Ordinal);
            if (colon <= 0)
            {
                throw new InvalidDataException($"a frame header line {Quoted(line)} with no field name");
            }

            if (!line.AsSpan(0, colon).Trim().Equals("Content-Length", StringComparison.OrdinalIgnoreCase))
            {
                continue;
            }

            if (length is not null)
            {
                throw new InvalidDataException("a frame header with two Content-Length fields");
            }

            var value = line[(colon + 1)..].Trim();
            if (!int.TryParse(value, NumberStyles.None, CultureInfo.InvariantCulture, out var parsed))
            {
                throw new InvalidDataException($"a frame header with a Content-Length of {Quoted(value)}");
            }

            length = parsed;
        }

        if (length is not { } declared)
        {
            throw new InvalidDataException("a frame header with no Content-Length");
        }

        if (declared > maxBodyBytes)
        {
            throw new InvalidDataException($"a frame of {declared} bytes, more than the {maxBodyBytes} this client reads");
        }

        return declared;
    }

    private static string Quoted(string text) => text.Length > 80 ? $"\"{text[..80]}...\"" : $"\"{text}\"";
}
