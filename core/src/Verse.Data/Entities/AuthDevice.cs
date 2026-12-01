using System.ComponentModel.DataAnnotations;
using System.ComponentModel.DataAnnotations.Schema;

namespace Verse.Data.Entities;

/// <summary>
/// Client device registry backing new-device login verification.
/// See docs/migrate/auth-data-model.md §4.1.
/// </summary>
[Table("auth_devices")]
public sealed class AuthDevice
{
    [Key, Column("id"), MaxLength(64)]
    public string Id { get; set; } = string.Empty;

    [Column("user_id"), MaxLength(64)]
    public string UserId { get; set; } = string.Empty;

    [Column("device_fingerprint"), MaxLength(255)]
    public string DeviceFingerprint { get; set; } = string.Empty;

    [Column("device_name"), MaxLength(255)]
    public string? DeviceName { get; set; }

    [Column("user_agent")]
    public string? UserAgent { get; set; }

    [Column("ip_address"), MaxLength(64)]
    public string? IpAddress { get; set; }

    [Column("last_seen_at")]
    public DateTime LastSeenAt { get; set; }

    /// <summary>Null means the device has not completed email verification yet.</summary>
    [Column("trusted_at")]
    public DateTime? TrustedAt { get; set; }

    [Column("created_at")]
    public DateTime CreatedAt { get; set; }

    [Column("updated_at")]
    public DateTime UpdatedAt { get; set; }
}
