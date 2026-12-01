using System.ComponentModel.DataAnnotations;
using System.ComponentModel.DataAnnotations.Schema;

namespace Verse.Data.Entities;

/// <summary>
/// Email verification challenges. Holds ONLY the code hash — password material
/// lives in <see cref="AuthRegistrationIntent"/>. See docs/migrate/auth-data-model.md §4.3.
/// </summary>
[Table("auth_email_challenges")]
public sealed class AuthEmailChallenge
{
    [Key, Column("id"), MaxLength(64)]
    public string Id { get; set; } = string.Empty;

    /// <summary>Null for pre-registration challenges (no user exists yet).</summary>
    [Column("user_id"), MaxLength(64)]
    public string? UserId { get; set; }

    [Column("email"), MaxLength(320)]
    public string Email { get; set; } = string.Empty;

    /// <summary>register_with_email | login_new_device (CHECK constraint in DbContext).</summary>
    [Column("purpose"), MaxLength(32)]
    public string Purpose { get; set; } = string.Empty;

    /// <summary>PBKDF2 self-describing string (legacy bcrypt is also accepted).</summary>
    [Column("code_hash")]
    public string CodeHash { get; set; } = string.Empty;

    [Column("device_fingerprint"), MaxLength(255)]
    public string? DeviceFingerprint { get; set; }

    [Column("attempt_count")]
    public int AttemptCount { get; set; }

    [Column("cooldown_until")]
    public DateTime? CooldownUntil { get; set; }

    [Column("resend_available_at")]
    public DateTime? ResendAvailableAt { get; set; }

    [Column("expires_at")]
    public DateTime ExpiresAt { get; set; }

    [Column("verified_at")]
    public DateTime? VerifiedAt { get; set; }

    [Column("created_at")]
    public DateTime CreatedAt { get; set; }
}
