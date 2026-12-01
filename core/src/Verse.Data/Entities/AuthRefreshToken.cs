using System.ComponentModel.DataAnnotations;
using System.ComponentModel.DataAnnotations.Schema;

namespace Verse.Data.Entities;

/// <summary>
/// Refresh-token sessions. Only the SHA-256 hash of the token is persisted.
/// See docs/migrate/auth-data-model.md §4.2. family_id is a future plan (§8.1).
/// </summary>
[Table("auth_refresh_tokens")]
public sealed class AuthRefreshToken
{
    [Key, Column("id"), MaxLength(64)]
    public string Id { get; set; } = string.Empty;

    [Column("user_id"), MaxLength(64)]
    public string UserId { get; set; } = string.Empty;

    /// <summary>Hex-encoded SHA-256 of the 256-bit token; never store the plaintext.</summary>
    [Column("token_hash"), MaxLength(64)]
    public string TokenHash { get; set; } = string.Empty;

    [Column("device_id"), MaxLength(64)]
    public string? DeviceId { get; set; }

    [Column("expires_at")]
    public DateTime ExpiresAt { get; set; }

    [Column("created_at")]
    public DateTime CreatedAt { get; set; }

    [Column("revoked_at")]
    public DateTime? RevokedAt { get; set; }

    /// <summary>Rotation chain: id of the token that replaced this one.</summary>
    [Column("replaced_by_token_id"), MaxLength(64)]
    public string? ReplacedByTokenId { get; set; }
}
