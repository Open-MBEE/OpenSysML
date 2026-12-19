using System;
using System.ComponentModel;
using System.Diagnostics;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// A process as a test watches it: its id and when it started. The id alone names it only while it runs, since
/// the operating system gives the id of a process that ended to a later one, readily on Windows, so the id of a
/// process that has stopped can be another program's a moment after. Shared with the load-context probe.
/// </summary>
/// <param name="Id">The process id.</param>
/// <param name="Started">When the process started; null if none had the id when it was found, so it never runs.</param>
internal readonly record struct WatchedProcess(int Id, DateTime? Started)
{
    /// <summary>Whether the process is still running: one with its id that started at another time is not it.</summary>
    internal bool IsRunning => Started is { } started && StartOf(Id) == started;

    /// <summary>Takes the identity of a process, which is to be found while it is known to run.</summary>
    /// <param name="id">Its id.</param>
    /// <returns>The identity.</returns>
    internal static WatchedProcess Find(int id) => new(id, StartOf(id));

    /// <summary>Kills the process and what it started, if it still runs; a later process with its id is left alone.</summary>
    internal void Kill()
    {
        try
        {
            using var process = Process.GetProcessById(Id);
            if (Started is { } started && !process.HasExited && process.StartTime == started)
            {
                process.Kill(entireProcessTree: true);
            }
        }
        catch (Exception error) when (error is ArgumentException or InvalidOperationException or Win32Exception or AggregateException)
        {
            // It ended first, or part of what it started could not be ended: the caller asserts it is gone.
        }
    }

    /// <summary>What a failed assertion says of it: when it was found to have started, and what has its id now.</summary>
    /// <returns>The description.</returns>
    internal string Describe()
    {
        var found = Started is { } started ? $"found started {started:O}" : "found when no process had its id";
        try
        {
            using var process = Process.GetProcessById(Id);
            return $"process {Id}, {found}; the process with that id now {(process.HasExited ? "has exited" : $"started {process.StartTime:O}")}";
        }
        catch (Exception error) when (error is ArgumentException or InvalidOperationException or Win32Exception)
        {
            return $"process {Id}, {found}; the process with that id now could not be read ({error.GetType().Name}: {error.Message})";
        }
    }

    /// <inheritdoc/>
    public override string ToString() => Id.ToString(System.Globalization.CultureInfo.InvariantCulture);

    private static DateTime? StartOf(int id)
    {
        try
        {
            using var process = Process.GetProcessById(id);
            return process.HasExited ? null : process.StartTime;
        }
        catch (Exception error) when (error is ArgumentException or InvalidOperationException or Win32Exception)
        {
            // No process has the id, it ended while it was read, or it is one this user may not read: not the watched one.
            return null;
        }
    }
}
