using System;
using System.Diagnostics;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// The tests tell a process they started from a later one given its id, which the operating system does once the
/// first has ended, most readily on Windows: taken for the first, the later one would make a child that stopped look
/// like one that survived, and one that died look like one still running.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class WatchedProcessTests
{
    [Fact]
    public void AProcessIsItselfAndNotOneThatStartedAtAnotherTime()
    {
        var itself = WatchedProcess.Find(Environment.ProcessId);
        var another = itself with { Started = itself.Started!.Value.AddSeconds(-1) };

        Assert.True(itself.IsRunning, "a running process was not seen as itself");
        Assert.False(another.IsRunning, "a process was taken for one that started at another time");
    }

    [Fact]
    public async Task AProcessThatStartedAtAnotherTimeIsNeitherWaitedForNorKilled()
    {
        using var child = FakeChild.Create(_ => new FakeScript { Report = "127.0.0.1:50051" });
        using var process = Start(child);
        var itself = WatchedProcess.Find(process.Id);
        var another = itself with { Started = itself.Started!.Value.AddSeconds(-1) };

        another.Kill();
        await FakeChild.AssertGoneAsync(another);
        Assert.True(itself.IsRunning, "killing a process that started at another time killed the one that has its id");

        itself.Kill();
        await FakeChild.AssertGoneAsync(itself);
        Assert.True(process.HasExited);
    }

    [Fact]
    public async Task AProcessFoundOnceItHasEndedNeverRuns()
    {
        using var child = FakeChild.Create(_ => new FakeScript { Report = "127.0.0.1:50051" });
        using var process = Start(child);
        process.Kill(entireProcessTree: true);
        await process.WaitForExitAsync(TestContext.Current.CancellationToken);

        Assert.False(WatchedProcess.Find(process.Id).IsRunning);
    }

    [Fact]
    public async Task AnIdAFailedStartNamedIsTheCopysOnlyWhileItRunsTheCopysBinary()
    {
        using var child = FakeChild.Create(_ => new FakeScript { Report = "127.0.0.1:50051" });
        using var other = FakeChild.Create(_ => new FakeScript { Report = "127.0.0.1:50051" });
        using var process = Start(child);
        try
        {
            // Another copy's wait for this id ends at once: the process is not that copy's. This copy's wait does not.
            await other.AssertGoneAsync(process.Id);
            var waiting = child.AssertGoneAsync(process.Id);
            await Task.Delay(TimeSpan.FromMilliseconds(200), TestContext.Current.CancellationToken);
            Assert.False(waiting.IsCompleted, "a copy's running process was taken for gone");

            process.Kill(entireProcessTree: true);
            await waiting;
        }
        finally
        {
            WatchedProcess.Find(process.Id).Kill();
        }
    }

    private static Process Start(FakeChild child) =>
        Process.Start(new ProcessStartInfo(child.Path)
        {
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            CreateNoWindow = true,
        }) ?? throw new InvalidOperationException("The stand-in did not start.");
}
