using System;
using System.Diagnostics;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>A failed foreign-holder acquisition ends the process whose ownership could not reach the caller.</summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ForeignLockTests
{
    [Theory]
    [InlineData("unexpected")]
    [InlineData("closed")]
    [InlineData("timeout")]
    public async Task AnAcquisitionThatFailsEndsItsProcessBeforeThrowing(string failure)
    {
        using var child = FakeChild.Create(_ => new FakeScript
        {
            Report = failure == "unexpected" ? "unexpected" : null,
            CloseStdout = failure == "closed",
            IgnoreStdinEnd = true,
        });
        WatchedProcess? holder = null;
        Process Start()
        {
            var process = Process.Start(new ProcessStartInfo(child.Path)
            {
                RedirectStandardInput = true,
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                UseShellExecute = false,
                CreateNoWindow = true,
            }) ?? throw new InvalidOperationException("The stand-in did not start.");
            holder = WatchedProcess.Find(process.Id);
            return process;
        }

        try
        {
            var error = await Record.ExceptionAsync(async () =>
            {
                await using var holder = await ForeignLock.HoldAsync("unused", Start, TimeSpan.FromSeconds(failure == "timeout" ? 1 : 10));
            });

            Assert.NotNull(error);
            Assert.Contains($"holder did not take the lock: it said {(failure == "unexpected" ? "unexpected" : "nothing")}", error.Message, StringComparison.Ordinal);
            Assert.NotNull(holder);
            Assert.False(holder.Value.IsRunning, $"the holder process {holder} survived its failed acquisition");
        }
        finally
        {
            if (holder is { } started)
            {
                started.Kill();
                await FakeChild.AssertGoneAsync(started);
            }
        }
    }
}
