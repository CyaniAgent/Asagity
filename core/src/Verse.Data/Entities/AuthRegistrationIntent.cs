using System.ComponentModel.DataAnnotations;
using System.ComponentModel.DataAnnotations.Schema;

namespace Verse.Data.Entities;

/// <summary>
/// Pending registration payload. Holds ONLY password material — the code hash
/// lives in <see cref="AuthEmailChallenge"/>. Deleted on successful verification
/// (or cascaded away when the challenge expires). See docs/migrate/auth-data-model.md §4.4.
/// </summary>
[Table("auth_registration_intents")]
public sealed class AuthRegistrationIntent
{
    [Key, Column("id"), MaxLength(64)]
    public string Id { get; set; } = string.Empty;

    /// <summary>1:1 with the challenge that gates this registration.</summary>
    [Column("challenge_id"), MaxLength(64)]
    public string ChallengeId { get; set; } = string.Empty;

    [Column("username"), MaxLength(64)]
    public string Username { get; set; } = string.Empty;

    [Column("email"), MaxLength(320)]
    public string Email { get; set; } = string.Empty;

    /// <summary>Never log or expose this value.</summary>
    [Column("password_hash")]
    public string PasswordHash { get; set; } = string.Empty;

    [Column("created_at")]
    public DateTime CreatedAt { get; set; }
}
