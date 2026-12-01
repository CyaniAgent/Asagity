using Microsoft.EntityFrameworkCore;
using Verse.Data;
using Verse.Data.Entities;
using Xunit;

namespace Verse.Tests;

/// <summary>
/// Acceptance tests for docs/migrate/auth-data-model.md §4/§7: four auth tables,
/// credential isolation, constraints, cascade and dual-provider model parity.
/// </summary>
public sealed class AuthDataModelTests : IDisposable
{
    // A temp file (not ":memory:") keeps one SQLite instance alive across the
    // connections EF Core opens per operation — same pattern as SeederTests.
    private readonly string _dbPath;
    private readonly VerseDbContext _db;

    public AuthDataModelTests()
    {
        _dbPath = Path.Combine(Path.GetTempPath(), $"asagity-auth-model-{Guid.NewGuid():N}.db");
        var options = new DbContextOptionsBuilder<VerseDbContext>()
            .UseSqlite($"Data Source={_dbPath}").Options;
        _db = new VerseDbContext(options);
        _db.Database.EnsureCreated();
    }

    public void Dispose()
    {
        _db.Dispose();
        if (File.Exists(_dbPath)) File.Delete(_dbPath);
    }

    [Fact]
    public void EnsureCreatedBuildsAllFourAuthTables()
    {
        var tables = _db.Database.SqlQueryRaw<string>(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE 'auth_%' ORDER BY name")
            .ToList();

        Assert.Equal(
            ["auth_devices", "auth_email_challenges", "auth_refresh_tokens", "auth_registration_intents"],
            tables);
    }

    [Fact]
    public void InitialMigrationAppliesToFreshSqliteDatabase()
    {
        var path = Path.Combine(Path.GetTempPath(), $"asagity-auth-migrate-{Guid.NewGuid():N}.db");
        try
        {
            var options = new DbContextOptionsBuilder<VerseDbContext>()
                .UseSqlite($"Data Source={path}").Options;
            using var migrated = new VerseDbContext(options);
            migrated.Database.Migrate();

            var tables = migrated.Database.SqlQueryRaw<string>(
                "SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE 'auth_%'")
                .ToList();
            Assert.Contains("auth_devices", tables);
            Assert.Contains("auth_registration_intents", tables);
        }
        finally
        {
            if (File.Exists(path)) File.Delete(path);
        }
    }

    [Fact]
    public void ChallengeTableHasPurposeCheckConstraint()
    {
        using var connection = _db.Database.GetDbConnection();
        connection.Open();
        using var command = connection.CreateCommand();
        command.CommandText =
            "SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'auth_email_challenges'";
        var ddl = command.ExecuteScalar() as string;

        Assert.NotNull(ddl);
        Assert.Contains("CK_auth_email_challenges_purpose", ddl);
        Assert.Contains("register_with_email", ddl);
        Assert.Contains("login_new_device", ddl);
    }

    [Fact]
    public void UniqueIndexesAreCreated()
    {
        var indexes = _db.Database.SqlQueryRaw<string>(
            "SELECT name FROM sqlite_master WHERE type = 'index' AND name LIKE 'IX_auth_%'")
            .ToList();

        Assert.Contains("IX_auth_refresh_tokens_token_hash", indexes);
        Assert.Contains("IX_auth_devices_user_id_device_fingerprint", indexes);
        Assert.Contains("IX_auth_registration_intents_challenge_id", indexes);
    }

    [Fact]
    public void CredentialIsolationIsEnforcedByModelShape()
    {
        var challenge = _db.Model.FindEntityType(typeof(AuthEmailChallenge))!;
        Assert.DoesNotContain(challenge.GetProperties(),
            p => p.Name.Contains("Password", StringComparison.OrdinalIgnoreCase));
        Assert.Equal("code_hash", challenge.FindProperty(nameof(AuthEmailChallenge.CodeHash))!.GetColumnName());

        var intent = _db.Model.FindEntityType(typeof(AuthRegistrationIntent))!;
        Assert.DoesNotContain(intent.GetProperties(),
            p => p.Name.Contains("Code", StringComparison.OrdinalIgnoreCase));
        Assert.Equal("password_hash", intent.FindProperty(nameof(AuthRegistrationIntent.PasswordHash))!.GetColumnName());
    }

    [Fact]
    public async Task DeletingChallengeCascadesToRegistrationIntent()
    {
        var challenge = NewChallenge("challenge-cascade");
        _db.AuthEmailChallenges.Add(challenge);
        await _db.SaveChangesAsync();

        _db.AuthRegistrationIntents.Add(new AuthRegistrationIntent
        {
            Id = NewId(), ChallengeId = challenge.Id, Username = "pending",
            Email = challenge.Email, PasswordHash = "pbkdf2-sha256$1$a$b", CreatedAt = DateTime.UtcNow,
        });
        await _db.SaveChangesAsync();

        _db.AuthEmailChallenges.Remove(challenge);
        await _db.SaveChangesAsync();

        Assert.Equal(0, await _db.AuthRegistrationIntents.CountAsync());
    }

    [Fact]
    public async Task DuplicateTokenHashIsRejected()
    {
        _db.Users.Add(new User
        {
            Id = "user-for-token-test", PubId = "usr_token_test", Username = "token-test",
            PasswdHash = "hash", UserGroupId = "default", CreatedAt = DateTime.UtcNow,
        });
        await _db.SaveChangesAsync();

        var hash = Convert.ToHexString(new byte[32]);
        _db.AuthRefreshTokens.Add(NewToken("token-1", hash));
        await _db.SaveChangesAsync();
        _db.AuthRefreshTokens.Add(NewToken("token-2", hash));

        await Assert.ThrowsAsync<DbUpdateException>(() => _db.SaveChangesAsync());
    }

    [Fact]
    public async Task InvalidChallengePurposeIsRejectedByCheckConstraint()
    {
        var challenge = NewChallenge("challenge-invalid-purpose");
        challenge.Purpose = "not_a_purpose";
        _db.AuthEmailChallenges.Add(challenge);

        await Assert.ThrowsAsync<DbUpdateException>(() => _db.SaveChangesAsync());
    }

    [Fact]
    public void NpgsqlProviderBuildsTheSameModelWithoutConnecting()
    {
        using var pg = new VerseDbContext(new DbContextOptionsBuilder<VerseDbContext>()
            .UseNpgsql("Host=localhost;Database=asagity;Username=asagity;Password=x").Options);

        var intent = pg.Model.FindEntityType(typeof(AuthRegistrationIntent))!;
        Assert.Equal("auth_registration_intents", intent.GetTableName());
        Assert.Equal("password_hash", intent.FindProperty(nameof(AuthRegistrationIntent.PasswordHash))!.GetColumnName());

        var challenge = pg.Model.FindEntityType(typeof(AuthEmailChallenge))!;
        Assert.Equal("auth_email_challenges", challenge.GetTableName());
    }

    private static AuthEmailChallenge NewChallenge(string id) => new()
    {
        Id = id, UserId = null, Email = "pending@example.com", Purpose = "register_with_email",
        CodeHash = "pbkdf2-sha256$1$a$b", AttemptCount = 0,
        ExpiresAt = DateTime.UtcNow.AddMinutes(15), CreatedAt = DateTime.UtcNow,
    };

    private static AuthRefreshToken NewToken(string id, string hash) => new()
    {
        Id = id, UserId = "user-for-token-test", TokenHash = hash,
        ExpiresAt = DateTime.UtcNow.AddDays(30), CreatedAt = DateTime.UtcNow,
    };

    private static string NewId() => Guid.NewGuid().ToString("N");
}
