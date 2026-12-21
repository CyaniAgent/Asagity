using System.IdentityModel.Tokens.Jwt;
using Microsoft.AspNetCore.Http;
using Microsoft.EntityFrameworkCore;
using Microsoft.Extensions.Configuration;
using Microsoft.Extensions.Logging.Abstractions;
using Microsoft.Data.Sqlite;
using Microsoft.IdentityModel.Tokens;
using Verse.Data;
using Verse.Data.Entities;
using Verse.Module.Auth;
using Verse.Shared;
using Xunit;
using UserEntity = Verse.Data.Entities.User;

namespace Verse.Tests;

/// <summary>Tests for the .NET auth flows: username/password, email verification,
/// device listing and refresh rotation. Known coverage gaps are recorded in
/// docs/migrate/auth-to-dotnet.md §8.</summary>
public sealed class AuthServiceTests : IDisposable
{
    // >=32 chars: production validation applies when ASAGITY_MODE is unset,
    // and tests should use a realistic strong secret rather than a short one.
    private const string Secret = "auth-tests-secret-32-bytes-minimum-v1";
    private readonly SqliteConnection _keepAlive;
    private readonly VerseDbContext _db;
    private readonly IRefreshTokenStore _tokens = new InMemoryRefreshTokenStore();
    private readonly JwtTokenIssuer _issuer;
    private readonly AuthService _service;

    public AuthServiceTests()
    {
        // Shared-cache in-memory SQLite (test-only, no file on disk): unique per
        // test and no temp files to clean up.
        var connectionString = $"Data Source=file:asagity-auth-{Guid.NewGuid():N}?mode=memory&cache=shared";
        _keepAlive = new SqliteConnection(connectionString);
        _keepAlive.Open();
        var options = new DbContextOptionsBuilder<VerseDbContext>()
            .UseSqlite(connectionString)
            .Options;
        _db = new VerseDbContext(options);
        _db.Database.EnsureCreated();
        var config = new ConfigurationBuilder()
            .AddInMemoryCollection(new Dictionary<string, string?> { ["JWT_SECRET"] = Secret })
            .Build();
        _issuer = new JwtTokenIssuer(config);
        _service = new AuthService(_db, _tokens, _issuer, NullLogger<AuthService>.Instance);
    }

    public void Dispose()
    {
        _db.Dispose();
        _keepAlive.Dispose();
    }

    private sealed class RecordingMailSender : IVerificationMailSender
    {
        public bool IsEnabled => true;
        public List<(string Email, string Code, string Purpose)> Sent { get; } = [];
        public string LastCode => Sent[^1].Code;

        public Task SendAsync(string email, string code, string purpose, CancellationToken ct = default)
        {
            Sent.Add((email, code, purpose));
            return Task.CompletedTask;
        }
    }

    private (AuthService Service, RecordingMailSender Mail) NewMailService()
    {
        var mail = new RecordingMailSender();
        return (new AuthService(_db, _tokens, _issuer, NullLogger<AuthService>.Instance, mail), mail);
    }

    private static RegisterRequest Register(string username = "alice", string password = "correct-horse") =>
        new(username, null, password);

    [Fact]
    public async Task RegisterCreatesUserWithHashedPasswordAndSession()
    {
        var result = await _service.RegisterAsync(Register());

        var user = await _db.Users.SingleAsync();
        Assert.Equal("alice", user.Username);
        Assert.StartsWith("usr_", user.PubId);
        Assert.Equal("default", user.UserGroupId);
        Assert.NotEqual("correct-horse", user.PasswdHash);
        Assert.True(PasswordHasher.Verify("correct-horse", user.PasswdHash));
        Assert.Equal(user.Id, result.User.Id);
        Assert.Equal(user.PubId, result.User.PubId);
        Assert.Equal(64, result.RefreshToken.Length);
        Assert.True(_tokens.TryGet(result.RefreshToken, out var userId));
        Assert.Equal(user.Id, userId);
    }

    [Fact]
    public async Task AccessTokenUsesGoCompatibleClaimsAndKey()
    {
        var result = await _service.RegisterAsync(Register());
        var handler = new JwtSecurityTokenHandler { MapInboundClaims = false };
        var principal = handler.ValidateToken(result.AccessToken,
            new TokenValidationParameters
            {
                ValidateIssuerSigningKey = true,
                IssuerSigningKey = new SymmetricSecurityKey(JwtSecrets.DeriveKey(Secret)),
                ValidateIssuer = false,
                ValidateAudience = false,
                ClockSkew = TimeSpan.Zero,
            },
            out _);

        var user = await _db.Users.SingleAsync();
        Assert.Equal(user.Id, principal.FindFirst("sub")?.Value);
        Assert.Equal(user.PubId, principal.FindFirst("pubid")?.Value);
        Assert.Equal("default", principal.FindFirst("grp")?.Value);
    }

    [Fact]
    public async Task DuplicateUsernameIsRejected()
    {
        await _service.RegisterAsync(Register());

        var ex = await Assert.ThrowsAsync<ModuleException>(() => _service.RegisterAsync(Register()));

        Assert.Equal(StatusCodes.Status409Conflict, ex.StatusCode);
        Assert.Equal(AuthErrors.RegistrationFailed, ex.Code);
        Assert.Single(await _db.Users.ToListAsync());
    }

    [Theory]
    [InlineData("ab", "long-enough")]
    [InlineData("alice", "short")]
    public async Task InvalidUsernameOrPasswordIsRejected(string username, string password)
    {
        var ex = await Assert.ThrowsAsync<ModuleException>(() =>
            _service.RegisterAsync(Register(username, password)));

        Assert.Equal(StatusCodes.Status400BadRequest, ex.StatusCode);
        Assert.Equal(AuthErrors.InvalidRequest, ex.Code);
        Assert.Empty(await _db.Users.ToListAsync());
    }

    [Fact]
    public async Task EmailRegistrationIsRoutedToVerificationFlow()
    {
        var ex = await Assert.ThrowsAsync<ModuleException>(() =>
            _service.RegisterAsync(new RegisterRequest("alice", "a@example.com", "correct-horse")));

        Assert.Equal(AuthErrors.RegistrationFailed, ex.Code);
        Assert.Empty(await _db.Users.ToListAsync());
    }

    [Theory]
    [InlineData("usr_")]
    [InlineData("a@example.com")]
    [InlineData("alice")]
    public async Task LoginAcceptsPubIdEmailOrUsername(string selector)
    {
        var registered = await _service.RegisterAsync(Register());
        var account = await _db.Users.SingleAsync();
        account.Email = "a@example.com";
        await _db.SaveChangesAsync();
        if (selector == "usr_")
        {
            selector = registered.User.PubId;
        }

        var result = await _service.LoginAsync(new LoginRequest(selector, "correct-horse"));

        Assert.Equal(registered.User.Id, result.User.Id);
        Assert.Equal(64, result.RefreshToken.Length);
    }

    [Fact]
    public async Task UnknownUserAndWrongPasswordShareTheSameError()
    {
        await _service.RegisterAsync(Register());

        var unknown = await Assert.ThrowsAsync<ModuleException>(() =>
            _service.LoginAsync(new LoginRequest("nobody", "correct-horse")));
        var wrongPassword = await Assert.ThrowsAsync<ModuleException>(() =>
            _service.LoginAsync(new LoginRequest("alice", "wrong-password")));

        Assert.Equal(StatusCodes.Status401Unauthorized, unknown.StatusCode);
        Assert.Equal(AuthErrors.LoginFailed, unknown.Code);
        Assert.Equal(AuthErrors.InvalidCredentials, unknown.Message);
        Assert.Equal(unknown.Code, wrongPassword.Code);
        Assert.Equal(unknown.Message, wrongPassword.Message);
    }

    [Fact]
    public async Task LoginVerifiesLegacyGoBcryptHash()
    {
        _db.Users.Add(new UserEntity
        {
            Id = "go-user",
            PubId = "usr_go12345",
            Username = "go-user",
            Email = "go@example.com",
            PasswdHash = BCrypt.Net.BCrypt.HashPassword("go-password"),
            UserGroupId = "default",
            CreatedAt = DateTime.UtcNow,
        });
        await _db.SaveChangesAsync();

        var result = await _service.LoginAsync(new LoginRequest("go-user", "go-password"));

        Assert.Equal("go-user", result.User.Username);
    }

    [Fact]
    public async Task RefreshRotatesTokenAndConsumesTheOldOne()
    {
        var registered = await _service.RegisterAsync(Register());

        var refreshed = await _service.RefreshAsync(registered.RefreshToken);

        Assert.NotEqual(registered.RefreshToken, refreshed.RefreshToken);
        Assert.Equal(registered.User.Id, refreshed.User.Id);
        Assert.False(_tokens.TryGet(registered.RefreshToken, out _));
        await Assert.ThrowsAsync<ModuleException>(() => _service.RefreshAsync(registered.RefreshToken));
    }

    [Fact]
    public async Task RefreshRejectsUnknownToken()
    {
        var ex = await Assert.ThrowsAsync<ModuleException>(() => _service.RefreshAsync("not-a-token"));

        Assert.Equal(StatusCodes.Status401Unauthorized, ex.StatusCode);
        Assert.Equal(AuthErrors.InvalidRefreshToken, ex.Code);
    }

    [Fact]
    public async Task LogoutAndLogoutAllRevokeSessions()
    {
        var first = await _service.RegisterAsync(Register("alice"));
        var second = await _service.LoginAsync(new LoginRequest("alice", "correct-horse"));

        await _service.LogoutAsync(first.RefreshToken);
        Assert.False(_tokens.TryGet(first.RefreshToken, out _));
        Assert.True(_tokens.TryGet(second.RefreshToken, out _));

        await _service.LogoutAllAsync(first.User.Id);
        Assert.False(_tokens.TryGet(second.RefreshToken, out _));
    }

    [Fact]
    public async Task MeReturnsProfileAndMissingUserFails()
    {
        var registered = await _service.RegisterAsync(Register());

        var profile = await _service.MeAsync(registered.User.Id);
        Assert.Equal(registered.User.PubId, profile.PubId);

        var ex = await Assert.ThrowsAsync<ModuleException>(() => _service.MeAsync("missing"));
        Assert.Equal(StatusCodes.Status404NotFound, ex.StatusCode);
        Assert.Equal(AuthErrors.UserNotFound, ex.Code);
    }

    [Fact]
    public async Task RegisterWithEmailSeparatesCodeHashFromPasswordMaterial()
    {
        var (service, mail) = NewMailService();

        var sent = await service.RegisterWithEmailAsync(
            new RegisterWithEmailRequest("alice", " A@Example.com ", "correct-horse"));

        var challenge = await _db.AuthEmailChallenges.SingleAsync();
        var intent = await _db.AuthRegistrationIntents.SingleAsync();
        Assert.Equal(sent.ChallengeId, challenge.Id);
        Assert.Equal("register_with_email", challenge.Purpose);
        Assert.Equal("a@example.com", challenge.Email);
        Assert.NotEmpty(challenge.CodeHash);
        Assert.Equal(challenge.Id, intent.ChallengeId);
        Assert.True(PasswordHasher.Verify("correct-horse", intent.PasswordHash));
        Assert.Single(mail.Sent);
        Assert.Equal("a@example.com", mail.Sent[0].Email);
    }

    [Fact]
    public async Task VerifyRegisterEmailCreatesUserAndDeletesIntent()
    {
        var (service, mail) = NewMailService();
        var sent = await service.RegisterWithEmailAsync(
            new RegisterWithEmailRequest("alice", "a@example.com", "correct-horse"));

        var auth = await service.VerifyRegisterEmailAsync(new VerifyEmailRequest(sent.ChallengeId, mail.LastCode));

        var user = await _db.Users.SingleAsync();
        Assert.Equal("a@example.com", user.Email);
        Assert.True(PasswordHasher.Verify("correct-horse", user.PasswdHash));
        Assert.Equal(user.Id, auth.User.Id);
        Assert.Equal(64, auth.RefreshToken.Length);
        Assert.Empty(await _db.AuthRegistrationIntents.ToListAsync());
        Assert.NotNull((await _db.AuthEmailChallenges.SingleAsync()).VerifiedAt);
    }

    [Fact]
    public async Task FiveWrongCodesLockTheChallenge()
    {
        var (service, mail) = NewMailService();
        var sent = await service.RegisterWithEmailAsync(
            new RegisterWithEmailRequest("alice", "a@example.com", "correct-horse"));
        var wrong = mail.LastCode == "000000" ? "111111" : "000000";

        for (var i = 0; i < VerificationCodes.MaxAttempts; i++)
        {
            var ex = await Assert.ThrowsAsync<ModuleException>(() =>
                service.VerifyRegisterEmailAsync(new VerifyEmailRequest(sent.ChallengeId, wrong)));
            Assert.Equal(AuthErrors.VerificationFailed, ex.Code);
        }

        var challenge = await _db.AuthEmailChallenges.SingleAsync();
        Assert.Equal(VerificationCodes.MaxAttempts, challenge.AttemptCount);
        Assert.NotNull(challenge.CooldownUntil);
    }

    [Fact]
    public async Task NewDeviceLoginChallengesThenTrustsDevice()
    {
        var (service, mail) = NewMailService();
        var sent = await service.RegisterWithEmailAsync(
            new RegisterWithEmailRequest("alice", "a@example.com", "correct-horse"));
        await service.VerifyRegisterEmailAsync(new VerifyEmailRequest(sent.ChallengeId, mail.LastCode));

        var challenge = await Assert.ThrowsAsync<LoginChallengeException>(() =>
            service.LoginWithDeviceAsync(new LoginRequest("a@example.com", "correct-horse"), "fp-1", "Phone"));

        var row = await _db.AuthEmailChallenges.SingleAsync(c => c.Purpose == "login_new_device");
        Assert.Equal(challenge.Challenge.ChallengeId, row.Id);
        Assert.Empty(await _db.AuthRegistrationIntents.ToListAsync()); // login challenges never carry password material

        var auth = await service.VerifyLoginEmailAsync(
            new VerifyEmailRequest(row.Id, mail.LastCode), "fp-1", "Phone");
        Assert.Equal(64, auth.RefreshToken.Length);

        var device = await _db.AuthDevices.SingleAsync();
        Assert.NotNull(device.TrustedAt);
        Assert.Equal("Phone", device.DeviceName);

        var devices = await service.ListDevicesAsync(auth.User.Id);
        Assert.Single(devices);
        Assert.Equal("Phone", devices[0].DeviceName);

        var again = await service.LoginWithDeviceAsync(
            new LoginRequest("a@example.com", "correct-horse"), "fp-1", "Phone");
        Assert.NotEmpty(again.AccessToken);
    }

    [Fact]
    public async Task EfTokenStoreRotatesAndPersistsOnlyHashes()
    {
        var store = new EfRefreshTokenStore(_db);
        var service = new AuthService(_db, store, _issuer, NullLogger<AuthService>.Instance);

        var auth = await service.RegisterAsync(Register());
        var row = await _db.AuthRefreshTokens.SingleAsync();
        Assert.Equal(64, row.TokenHash.Length);
        Assert.NotEqual(auth.RefreshToken, row.TokenHash);

        await service.RefreshAsync(auth.RefreshToken);
        var rows = await _db.AuthRefreshTokens.ToListAsync();
        Assert.Equal(2, rows.Count);
        Assert.Single(rows, t => t.RevokedAt is not null);
        Assert.DoesNotContain(rows, t => t.TokenHash == auth.RefreshToken);
    }

    [Fact]
    public async Task CleanupRemovesExpiredChallengesAndCascadedIntents()
    {
        var (service, _) = NewMailService();
        await service.RegisterWithEmailAsync(
            new RegisterWithEmailRequest("alice", "a@example.com", "correct-horse"));
        var challenge = await _db.AuthEmailChallenges.SingleAsync();
        challenge.ExpiresAt = DateTime.UtcNow.AddMinutes(-1);
        await _db.SaveChangesAsync();

        var result = await service.CleanupExpiredAsync();

        Assert.Equal(1, result.Challenges);
        Assert.Empty(await _db.AuthRegistrationIntents.ToListAsync());
    }
}
