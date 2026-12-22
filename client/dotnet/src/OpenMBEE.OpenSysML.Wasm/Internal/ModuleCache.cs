using System;
using System.Collections.Generic;
using System.Threading;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>
/// A bounded LRU cache of compiled modules: keeps at most <c>maxEntries</c> compiled modules in memory,
/// shares in-flight compilation per digest, and disposes an evicted module once every connection using it closes.
/// </summary>
internal sealed class ModuleCache<TModule>
    where TModule : class, IDisposable
{
    private readonly int maxEntries;
    private readonly Lock gate = new();
    private readonly Dictionary<string, Entry> entries = new(StringComparer.Ordinal);
    private readonly LinkedList<string> order = new();

    internal ModuleCache(int maxEntries)
    {
        ArgumentOutOfRangeException.ThrowIfLessThan(maxEntries, 1);
        this.maxEntries = maxEntries;
    }

    /// <summary>The number of modules currently retained in the cache.</summary>
    internal int Count
    {
        get
        {
            lock (gate)
            {
                return entries.Count;
            }
        }
    }

    /// <summary>Acquires a lease on the module for <paramref name="key"/>, compiling it once when absent.</summary>
    internal Lease Acquire(string key, Func<TModule> compile)
    {
        Entry entry;
        lock (gate)
        {
            if (entries.TryGetValue(key, out entry!))
            {
                order.Remove(entry.Node);
                order.AddFirst(entry.Node);
                entry.ActiveUses++;
            }
            else
            {
                var node = order.AddFirst(key);
                entry = new Entry(key, node, new Lazy<TModule>(compile, LazyThreadSafetyMode.ExecutionAndPublication))
                {
                    ActiveUses = 1,
                };
                entries[key] = entry;
            }
        }

        TModule module;
        try
        {
            module = entry.Compiled.Value;
        }
        catch
        {
            RemoveFailed(entry);
            throw;
        }

        EvictOverflow();
        return new Lease(this, entry, module);
    }

    private void EvictOverflow()
    {
        List<Entry>? evicted = null;
        lock (gate)
        {
            while (order.Count > maxEntries)
            {
                var oldestKey = order.Last!.Value;
                order.RemoveLast();
                var victim = entries[oldestKey];
                entries.Remove(oldestKey);
                victim.Evicted = true;
                if (victim.ActiveUses == 0)
                {
                    evicted ??= [];
                    evicted.Add(victim);
                }
            }
        }

        if (evicted is not null)
        {
            foreach (var victim in evicted)
            {
                DisposeIfCreated(victim);
            }
        }
    }

    private void RemoveFailed(Entry entry)
    {
        var dispose = false;
        lock (gate)
        {
            if (entries.TryGetValue(entry.Key, out var current) && ReferenceEquals(current, entry))
            {
                entries.Remove(entry.Key);
                order.Remove(entry.Node);
            }

            entry.ActiveUses--;
            dispose = entry.Evicted && entry.ActiveUses == 0;
        }

        if (dispose)
        {
            DisposeIfCreated(entry);
        }
    }

    private void Release(Entry entry)
    {
        var dispose = false;
        lock (gate)
        {
            entry.ActiveUses--;
            dispose = entry.Evicted && entry.ActiveUses == 0;
        }

        if (dispose)
        {
            DisposeIfCreated(entry);
        }
    }

    private static void DisposeIfCreated(Entry entry)
    {
        if (entry.Compiled.IsValueCreated)
        {
            entry.Compiled.Value.Dispose();
        }
    }

    internal sealed class Lease : IDisposable
    {
        private readonly ModuleCache<TModule> cache;
        private readonly Entry entry;
        private int disposed;

        internal Lease(ModuleCache<TModule> cache, Entry entry, TModule module)
        {
            this.cache = cache;
            this.entry = entry;
            Module = module;
        }

        internal TModule Module { get; }

        public void Dispose()
        {
            if (Interlocked.Exchange(ref disposed, 1) == 0)
            {
                cache.Release(entry);
            }
        }
    }

    internal sealed class Entry(string key, LinkedListNode<string> node, Lazy<TModule> compiled)
    {
        internal string Key { get; } = key;

        internal LinkedListNode<string> Node { get; } = node;

        internal Lazy<TModule> Compiled { get; } = compiled;

        internal int ActiveUses { get; set; }

        internal bool Evicted { get; set; }
    }
}
