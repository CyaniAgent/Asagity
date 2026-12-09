using System.Collections.Concurrent;
using System.Security.Cryptography;
using System.Text;
using Microsoft.EntityFrameworkCore;
using Verse.Data;
using AuthToken = Verse.Data.Entities.AuthRefreshToken;

namespace Verse.Module.Auth;

/// <summary>
/// Refresh-token session store. The EF Core implementation is the registered
/// default (shared across replicas); the in-memory implementation remains for
/// tests and single-process development only.
/// </summary>
public interface IRefreshTokenStore
{
    void Store(string token, string userId, TimeSpan lifetime, string? deviceId = null);
    bool TryGet(string token, out string userId);
    void Revoke(string token);
    void RevokeAll(string userId);
}

/// <summary>Process-local store with lazy expiry cleanup (tests / dev only).</summary>
public sealed class InMemoryRefreshTokenStore : IRefreshTokenStore
{
    private sealed record Entry(string UserId, DateTimeOffset ExpiresAt);

    private readonly ConcurrentDictionary<string, Entry> _entries = new(StringComparer.Ordinal);
    private long _nextPurgeTicks;

    public void Store(string token, string userId, TimeSpan lifetime, string? deviceId = null)
    {
        ArgumentException.ThrowIfNullOrEmpty(token);
        ArgumentException.ThrowIfNullOrEmpty(userId);
        PurgeIfDue();
        _entries[token] = new Entry(userId, DateTimeOffset.UtcNow.Add(lifetime));
    }

    public bool TryGet(string token, out string userId)
    {
        userId = string.Empty;
        if (string.IsNullOrEmpty(token) || !_entries.TryGetValue(token, out var entry))
        {
            return false;
        }

        if (entry.ExpiresAt <= DateTimeOffset.UtcNow)
        {
            _entries.TryRemove(token, out _);
            return false;
        }

        userId = entry.UserId;
        return true;
    }

    public void Revoke(string token)
    {
        if (!string.IsNullOrEmpty(token))
        {
            _entries.TryRemove(token, out _);
        }
    }

    public void RevokeAll(string userId)
    {
        if (string.IsNullOrEmpty(userId))
        {
            return;
        }

        foreach (var pair in _entries)
        {
            if (string.Equals(pair.Value.UserId, userId, StringComparison.Ordinal))
            {
                _entries.TryRemove(pair.Key, out _);
            }
        }
    }

    private void PurgeIfDue()
    {
        var now = DateTimeOffset.UtcNow.Ticks;
        if (now < Interlocked.Read(ref _nextPurgeTicks))
        {
            return;
        }

        Interlocked.Exchange(ref _nextPurgeTicks, now + TimeSpan.FromMinutes(1).Ticks);
        foreach (var pair in _entries)
        {
            if (pair.Value.ExpiresAt <= DateTimeOffset.UtcNow)
            {
                _entries.TryRemove(pair.Key, out _);
            }
        }
    }
}

/// <summary>
/// EF-backed session store over <c>auth_refresh_tokens</c>. Only the SHA-256
/// hash of a token is persisted; lookups use the UNIQUE index on token_hash.
/// Sync methods mirror the existing port; an async interface is a later refactor.
/// </summary>
public sealed class EfRefreshTokenStore(VerseDbContext db) : IRefreshTokenStore
{
    public void Store(string token, string userId, TimeSpan lifetime, string? deviceId = null)
    {
        ArgumentException.ThrowIfNullOrEmpty(token);
        ArgumentException.ThrowIfNullOrEmpty(userId);

        db.AuthRefreshTokens.Add(new AuthToken
        {
            Id = Guid.NewGuid().ToString("N"),
            UserId = userId,
            TokenHash = Hash(token),
            DeviceId = deviceId,
            CreatedAt = DateTime.UtcNow,
            ExpiresAt = DateTime.UtcNow.Add(lifetime),
        });
        db.SaveChanges();
    }

    public bool TryGet(string token, out string userId)
    {
        userId = string.Empty;
        if (string.IsNullOrEmpty(token))
        {
            return false;
        }

        var hash = Hash(token);
        var row = db.AuthRefreshTokens.AsNoTracking().FirstOrDefault(t =>
            t.TokenHash == hash && t.RevokedAt == null && t.ExpiresAt > DateTime.UtcNow);
        if (row is null)
        {
            return false;
        }

        userId = row.UserId;
        return true;
    }

    public void Revoke(string token)
    {
        if (string.IsNullOrEmpty(token))
        {
            return;
        }

        var hash = Hash(token);
        var row = db.AuthRefreshTokens.FirstOrDefault(t => t.TokenHash == hash && t.RevokedAt == null);
        if (row is null)
        {
            return;
        }

        row.RevokedAt = DateTime.UtcNow;
        db.SaveChanges();
    }

    public void RevokeAll(string userId)
    {
        if (string.IsNullOrEmpty(userId))
        {
            return;
        }

        db.AuthRefreshTokens
            .Where(t => t.UserId == userId && t.RevokedAt == null)
            .ExecuteUpdate(setters => setters.SetProperty(t => t.RevokedAt, DateTime.UtcNow));
    }

    private static string Hash(string token) =>
        Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(token))).ToLowerInvariant();
}
