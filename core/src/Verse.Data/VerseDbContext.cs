using Microsoft.EntityFrameworkCore;
using Microsoft.EntityFrameworkCore.Metadata.Builders;
using Verse.Data.Entities;

namespace Verse.Data;

/// <summary>
/// The Asagity data context. Entity mappings mirror the Go/GORM schema
/// column-for-column so the .NET API and the Go engine can share one
/// database during the migration window.
/// </summary>
public sealed class VerseDbContext(DbContextOptions<VerseDbContext> options) : DbContext(options)
{
    public DbSet<InstanceSetting> InstanceSettings => Set<InstanceSetting>();
    public DbSet<User> Users => Set<User>();
    public DbSet<UserGroup> UserGroups => Set<UserGroup>();
    public DbSet<PubIdChange> PubIdChanges => Set<PubIdChange>();

    // Auth domain — see docs/migrate/auth-data-model.md.
    public DbSet<AuthDevice> AuthDevices => Set<AuthDevice>();
    public DbSet<AuthRefreshToken> AuthRefreshTokens => Set<AuthRefreshToken>();
    public DbSet<AuthEmailChallenge> AuthEmailChallenges => Set<AuthEmailChallenge>();
    public DbSet<AuthRegistrationIntent> AuthRegistrationIntents => Set<AuthRegistrationIntent>();

    protected override void OnModelCreating(ModelBuilder modelBuilder)
    {
        modelBuilder.Entity<InstanceSetting>(entity =>
        {
            entity.ToTable("instance_settings");
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").ValueGeneratedOnAdd();
            entity.Property(e => e.Key).HasColumnName("key").HasMaxLength(255);
            entity.Property(e => e.Value).HasColumnName("value");
            entity.Property(e => e.Description).HasColumnName("description");
            entity.HasIndex(e => e.Key).IsUnique();
        });

        modelBuilder.Entity<User>(entity =>
        {
            entity.ToTable("users");
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").HasMaxLength(64);
            entity.Property(e => e.PubId).HasColumnName("pub_id").HasMaxLength(30);
            entity.Property(e => e.Name).HasColumnName("name").HasMaxLength(255);
            entity.Property(e => e.Username).HasColumnName("username").HasMaxLength(64);
            entity.Property(e => e.Email).HasColumnName("email").HasMaxLength(320);
            entity.Property(e => e.PasswdHash).HasColumnName("passwd_hash");
            entity.Property(e => e.AvatarUrl).HasColumnName("avatar_url");
            entity.Property(e => e.Description).HasColumnName("description");
            entity.Property(e => e.UserGroupId).HasColumnName("user_group_id").HasMaxLength(64);
            entity.Property(e => e.FollowRequestsEnabled).HasColumnName("follow_requests_enabled");
            entity.Property(e => e.CreatedAt).HasColumnName("created_at").HasConversion(DateTimeConverters.UtcText);
            entity.HasIndex(e => e.PubId).IsUnique();
            entity.HasIndex(e => e.Username).IsUnique();
        });

        modelBuilder.Entity<UserGroup>(entity =>
        {
            entity.ToTable("user_groups");
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").HasMaxLength(64);
            entity.Property(e => e.Name).HasColumnName("name").HasMaxLength(255);
            entity.Property(e => e.Code).HasColumnName("code").HasMaxLength(64);
            entity.Property(e => e.Description).HasColumnName("description");
            entity.Property(e => e.CreatedAt).HasColumnName("created_at").HasConversion(DateTimeConverters.UtcText);
            entity.HasIndex(e => e.Code).IsUnique();
        });

        modelBuilder.Entity<PubIdChange>(entity =>
        {
            // GORM names this table "pub_id_changes" (not "user_pubid_changes").
            entity.ToTable("pub_id_changes");
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").HasMaxLength(64);
            entity.Property(e => e.UserId).HasColumnName("user_id").HasMaxLength(64);
            entity.Property(e => e.OldPubId).HasColumnName("old_pub_id").HasMaxLength(30);
            entity.Property(e => e.NewPubId).HasColumnName("new_pub_id").HasMaxLength(30);
            entity.Property(e => e.ChangedAt).HasColumnName("changed_at").HasConversion(DateTimeConverters.UtcText);
        });

        // ── Auth domain (docs/migrate/auth-data-model.md §4) ──────────────────

        modelBuilder.Entity<AuthDevice>(entity =>
        {
            entity.ToTable("auth_devices");
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").HasMaxLength(64);
            entity.Property(e => e.UserId).HasColumnName("user_id").HasMaxLength(64);
            entity.Property(e => e.DeviceFingerprint).HasColumnName("device_fingerprint").HasMaxLength(255);
            entity.Property(e => e.DeviceName).HasColumnName("device_name").HasMaxLength(255);
            entity.Property(e => e.UserAgent).HasColumnName("user_agent");
            entity.Property(e => e.IpAddress).HasColumnName("ip_address").HasMaxLength(64);
            entity.Property(e => e.LastSeenAt).HasColumnName("last_seen_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.TrustedAt).HasColumnName("trusted_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.CreatedAt).HasColumnName("created_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.UpdatedAt).HasColumnName("updated_at").HasConversion(DateTimeConverters.UtcText);
            entity.HasOne<User>().WithMany().HasForeignKey(e => e.UserId)
                .OnDelete(DeleteBehavior.Cascade);
            entity.HasIndex(e => new { e.UserId, e.DeviceFingerprint }).IsUnique();
            entity.HasIndex(e => e.UserId);
        });

        modelBuilder.Entity<AuthRefreshToken>(entity =>
        {
            entity.ToTable("auth_refresh_tokens");
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").HasMaxLength(64);
            entity.Property(e => e.UserId).HasColumnName("user_id").HasMaxLength(64);
            // SHA-256 hex is exactly 64 chars; UNIQUE makes hash→session lookup O(1).
            entity.Property(e => e.TokenHash).HasColumnName("token_hash")
                .HasColumnType("char(64)").HasMaxLength(64).IsRequired();
            entity.Property(e => e.DeviceId).HasColumnName("device_id").HasMaxLength(64);
            entity.Property(e => e.ExpiresAt).HasColumnName("expires_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.CreatedAt).HasColumnName("created_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.RevokedAt).HasColumnName("revoked_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.ReplacedByTokenId).HasColumnName("replaced_by_token_id").HasMaxLength(64);
            entity.HasOne<User>().WithMany().HasForeignKey(e => e.UserId)
                .OnDelete(DeleteBehavior.Cascade);
            entity.HasOne<AuthDevice>().WithMany().HasForeignKey(e => e.DeviceId)
                .OnDelete(DeleteBehavior.SetNull);
            entity.HasIndex(e => e.TokenHash).IsUnique();
            entity.HasIndex(e => e.UserId);
            entity.HasIndex(e => e.ExpiresAt);
        });

        modelBuilder.Entity<AuthEmailChallenge>(entity =>
        {
            // Double-quoted identifier works on both SQLite and PostgreSQL.
            entity.ToTable("auth_email_challenges", table =>
                table.HasCheckConstraint("CK_auth_email_challenges_purpose",
                    "\"purpose\" IN ('register_with_email', 'login_new_device')"));
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").HasMaxLength(64);
            entity.Property(e => e.UserId).HasColumnName("user_id").HasMaxLength(64);
            entity.Property(e => e.Email).HasColumnName("email").HasMaxLength(320);
            entity.Property(e => e.Purpose).HasColumnName("purpose").HasMaxLength(32);
            // CODE HASH ONLY. Password material lives in AuthRegistrationIntent.
            entity.Property(e => e.CodeHash).HasColumnName("code_hash").IsRequired();
            entity.Property(e => e.DeviceFingerprint).HasColumnName("device_fingerprint").HasMaxLength(255);
            entity.Property(e => e.AttemptCount).HasColumnName("attempt_count").HasDefaultValue(0);
            entity.Property(e => e.CooldownUntil).HasColumnName("cooldown_until").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.ResendAvailableAt).HasColumnName("resend_available_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.ExpiresAt).HasColumnName("expires_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.VerifiedAt).HasColumnName("verified_at").HasConversion(DateTimeConverters.UtcText);
            entity.Property(e => e.CreatedAt).HasColumnName("created_at").HasConversion(DateTimeConverters.UtcText);
            // Nullable user_id: registration challenges have no user yet.
            entity.HasOne<User>().WithMany().HasForeignKey(e => e.UserId)
                .OnDelete(DeleteBehavior.Cascade).IsRequired(false);
            entity.HasIndex(e => new { e.Email, e.Purpose });
            entity.HasIndex(e => e.UserId);
            entity.HasIndex(e => e.ExpiresAt);
            entity.HasIndex(e => e.DeviceFingerprint);
        });

        modelBuilder.Entity<AuthRegistrationIntent>(entity =>
        {
            entity.ToTable("auth_registration_intents");
            entity.HasKey(e => e.Id);
            entity.Property(e => e.Id).HasColumnName("id").HasMaxLength(64);
            entity.Property(e => e.ChallengeId).HasColumnName("challenge_id").HasMaxLength(64);
            entity.Property(e => e.Username).HasColumnName("username").HasMaxLength(64);
            entity.Property(e => e.Email).HasColumnName("email").HasMaxLength(320);
            // PASSWORD MATERIAL ONLY. Never expose this property via APIs or logs.
            entity.Property(e => e.PasswordHash).HasColumnName("password_hash").IsRequired();
            entity.Property(e => e.CreatedAt).HasColumnName("created_at").HasConversion(DateTimeConverters.UtcText);
            entity.HasOne<AuthEmailChallenge>().WithMany().HasForeignKey(e => e.ChallengeId)
                .OnDelete(DeleteBehavior.Cascade);
            entity.HasIndex(e => e.ChallengeId).IsUnique();
        });
    }
}
