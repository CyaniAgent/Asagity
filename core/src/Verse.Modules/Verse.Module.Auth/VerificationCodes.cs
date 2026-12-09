using System.Security.Cryptography;

namespace Verse.Module.Auth;

/// <summary>Verification-code policy shared by register and new-device flows.</summary>
public static class VerificationCodes
{
    /// <summary>6 hex characters (3 random bytes), matching the Go engine.</summary>
    public const int Length = 6;
    public const int MaxAttempts = 5;
    public static readonly TimeSpan Expiry = TimeSpan.FromMinutes(15);
    public static readonly TimeSpan Cooldown = TimeSpan.FromMinutes(15);

    public static string Generate() =>
        Convert.ToHexString(RandomNumberGenerator.GetBytes(Length / 2)).ToLowerInvariant();

    public static string NormalizeEmail(string email) => email.Trim().ToLowerInvariant();
}
