using System.Security.Cryptography;
using System.Text;

namespace Verse.Shared;

/// <summary>
/// Shared JWT secret resolution and key derivation. Both stacks derive the
/// HMAC key as SHA-256(secret) (see Go internal/platform/jwtx/key.go), which
/// keeps access tokens interchangeable during the S5 migration window.
/// Production rejects the dev default and unresolved placeholders — the Go
/// engine applies the same rule in internal/platform/config/config.go.
/// </summary>
public static class JwtSecrets
{
    public const string DefaultSecret = "asagity_secret_miku_39";
    public const int MinimumProductionSecretLength = 32;
    private const string PlaceholderMarker = "REPLACE_ME";

    /// <summary>Configuration wins, then the process environment, then the shared default.</summary>
    public static string Resolve(IConfiguration? config) =>
        Resolve(config, Environment.GetEnvironmentVariable("ASAGITY_MODE"));

    /// <summary>Resolver with an explicit mode — usable from tests and non-web hosts.</summary>
    public static string Resolve(IConfiguration? config, string? mode)
    {
        var secret = config?["JWT_SECRET"];
        if (string.IsNullOrWhiteSpace(secret))
        {
            secret = Environment.GetEnvironmentVariable("JWT_SECRET");
        }
        if (string.IsNullOrWhiteSpace(secret))
        {
            secret = DefaultSecret;
        }

        // Missing or unrecognized mode means production, matching Go's mode.Resolve
        // and Verse.Data.DataOptions.FromEnvironment. Otherwise a container that
        // does not set ASAGITY_MODE would silently skip the production check.
        var production = !string.Equals(mode, "lite", StringComparison.OrdinalIgnoreCase)
            && !string.Equals(mode, "databaseless", StringComparison.OrdinalIgnoreCase);
        if (production && IsWeak(secret))
        {
            throw new InvalidOperationException(
                "JWT_SECRET must be a strong value (>= 32 chars, no placeholder) in production");
        }

        if (secret == DefaultSecret)
        {
            // Dev fallback is intentional, but must stay loud (same warning as Go).
            Console.Error.WriteLine("[config] WARNING: using default JWT_SECRET (dev only)");
        }

        return secret;
    }

    private static bool IsWeak(string secret) =>
        secret.Length < MinimumProductionSecretLength ||
        secret == DefaultSecret ||
        secret.Contains(PlaceholderMarker, StringComparison.OrdinalIgnoreCase);

    public static byte[] DeriveKey(string secret) =>
        SHA256.HashData(Encoding.UTF8.GetBytes(secret));
}
