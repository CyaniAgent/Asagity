using Microsoft.EntityFrameworkCore;
using Verse.Data;
using Verse.Data.Entities;
using Verse.Shared;
using UserEntity = Verse.Data.Entities.User;

namespace Verse.Module.Auth;

/// <summary>
/// .NET-owned authentication. Username/password flows stay wire-compatible with
/// the Go engine (claims, error codes, cookie); email verification now uses the
/// four-table model in docs/migrate/auth-data-model.md:
/// challenge = code hash only, registration intent = password material only.
/// </summary>
public sealed class AuthService(
    VerseDbContext db,
    IRefreshTokenStore tokens,
    JwtTokenIssuer issuer,
    ILogger<AuthService> logger,
    IVerificationMailSender? mail = null) : IAuthService
{
    private const string DefaultGroupId = "default";
    private const int UsernameMinLength = 3;
    private const int UsernameMaxLength = 64;
    private const int PasswordMinLength = 8;
    private const int PubIdAttempts = 12;

    private readonly IVerificationMailSender _mail = mail ?? new NoOpVerificationMailSender();

    public async Task<AuthResponse> RegisterAsync(RegisterRequest request, CancellationToken ct = default)
    {
        var username = request.Username?.Trim() ?? string.Empty;
        var password = request.Password ?? string.Empty;
        ValidateCredentials(username, password);

        if (!string.IsNullOrWhiteSpace(request.Email))
        {
            throw new ModuleException(StatusCodes.Status409Conflict, AuthErrors.RegistrationFailed,
                "email verification required; use RegisterWithEmail");
        }

        if (await db.Users.AnyAsync(u => u.Username == username, ct))
        {
            throw new ModuleException(StatusCodes.Status409Conflict, AuthErrors.RegistrationFailed,
                "username already taken");
        }

        var user = new UserEntity
        {
            Id = Guid.NewGuid().ToString("N"),
            PubId = await GeneratePubIdAsync(ct),
            Username = username,
            PasswdHash = PasswordHasher.Hash(password),
            UserGroupId = DefaultGroupId,
            CreatedAt = DateTime.UtcNow,
        };

        db.Users.Add(user);
        try
        {
            await db.SaveChangesAsync(ct);
        }
        catch (DbUpdateException)
        {
            throw new ModuleException(StatusCodes.Status409Conflict, AuthErrors.RegistrationFailed,
                "account could not be created");
        }

        logger.LogInformation("[auth] registered user {Username} ({PubId})", username, user.PubId);
        return IssueAuth(user);
    }

    public Task<AuthResponse> LoginAsync(LoginRequest request, CancellationToken ct = default) =>
        LoginWithDeviceAsync(request, string.Empty, string.Empty, ct);

    public async Task<AuthResponse> LoginWithDeviceAsync(
        LoginRequest request, string deviceFingerprint, string deviceName, CancellationToken ct = default)
    {
        var identifier = request.Identifier?.Trim() ?? string.Empty;
        var password = request.Password ?? string.Empty;
        if (identifier.Length == 0 || password.Length == 0)
        {
            throw InvalidCredentials();
        }

        var email = identifier.ToLowerInvariant();
        var user = await db.Users.FirstOrDefaultAsync(u => u.PubId == identifier, ct)
            ?? await db.Users.FirstOrDefaultAsync(u => u.Email == email, ct)
            ?? await db.Users.FirstOrDefaultAsync(u => u.Username == identifier, ct);

        // Same error for unknown account and wrong password: no account enumeration.
        if (user is null || !PasswordHasher.Verify(password, user.PasswdHash))
        {
            throw InvalidCredentials();
        }

        var hasDevice = !string.IsNullOrWhiteSpace(deviceFingerprint);
        AuthDevice? device = null;
        if (hasDevice)
        {
            device = await db.AuthDevices.FirstOrDefaultAsync(
                d => d.UserId == user.Id && d.DeviceFingerprint == deviceFingerprint, ct);
            var trusted = device is not null && device.TrustedAt is not null;

            // New device + account has email → challenge instead of token.
            // Without a fingerprint header the legacy direct-login flow applies
            // (frontend's current auth forms do not send device headers yet).
            if (!trusted && !string.IsNullOrWhiteSpace(user.Email))
            {
                var challenge = await CreateChallengeAsync(user.Id, user.Email!,
                    "login_new_device", deviceFingerprint, deviceName, intent: null, ct);
                throw new LoginChallengeException(
                    new LoginChallengeResponse(challenge.ChallengeId, challenge.ExpiresAt));
            }

            if (device is not null)
            {
                device.LastSeenAt = DateTime.UtcNow;
                device.UpdatedAt = DateTime.UtcNow;
                await db.SaveChangesAsync(ct);
            }
        }

        logger.LogInformation("[auth] login succeeded for {UserId}", user.Id);
        return IssueAuth(user, device?.Id);
    }

    public async Task<AuthResponse> RefreshAsync(string refreshToken, CancellationToken ct = default)
    {
        if (!tokens.TryGet(refreshToken, out var userId))
        {
            throw new ModuleException(StatusCodes.Status401Unauthorized, AuthErrors.InvalidRefreshToken,
                "invalid or expired refresh token");
        }

        // Rotate: consume the presented token before issuing the next pair.
        tokens.Revoke(refreshToken);

        var user = await db.Users.FirstOrDefaultAsync(u => u.Id == userId, ct)
            ?? throw new ModuleException(StatusCodes.Status404NotFound, AuthErrors.UserNotFound, "user not found");

        return IssueAuth(user);
    }

    public Task LogoutAsync(string refreshToken, CancellationToken ct = default)
    {
        tokens.Revoke(refreshToken);
        return Task.CompletedTask;
    }

    public Task LogoutAllAsync(string userId, CancellationToken ct = default)
    {
        tokens.RevokeAll(userId);
        return Task.CompletedTask;
    }

    public async Task<UserResponse> MeAsync(string userId, CancellationToken ct = default)
    {
        var user = await db.Users.FirstOrDefaultAsync(u => u.Id == userId, ct)
            ?? throw new ModuleException(StatusCodes.Status404NotFound, AuthErrors.UserNotFound, "user not found");

        return ToUserResponse(user);
    }

    // ── Email verification (S5b) ─────────────────────────────────────────────

    public async Task<RegisterSendCodeResponse> RegisterWithEmailAsync(
        RegisterWithEmailRequest request, CancellationToken ct = default)
    {
        var username = request.Username?.Trim() ?? string.Empty;
        var password = request.Password ?? string.Empty;
        ValidateCredentials(username, password);
        var email = VerificationCodes.NormalizeEmail(request.Email ?? string.Empty);
        ValidateEmail(email);

        if (await db.Users.AnyAsync(u => u.Email == email || u.Username == username, ct))
        {
            throw new ModuleException(StatusCodes.Status409Conflict, AuthErrors.RegistrationFailed,
                "email or username already registered");
        }

        // Password material goes ONLY into the intent table; never into the challenge.
        var intent = new AuthRegistrationIntent
        {
            Id = Guid.NewGuid().ToString("N"), Username = username, Email = email,
            PasswordHash = PasswordHasher.Hash(password), CreatedAt = DateTime.UtcNow,
        };
        var challenge = await CreateChallengeAsync(null, email, "register_with_email",
            string.Empty, string.Empty, intent, ct);

        logger.LogInformation("[auth] registration challenge {ChallengeId} for {Email}", challenge.ChallengeId, email);
        return challenge;
    }

    public async Task<AuthResponse> VerifyRegisterEmailAsync(
        VerifyEmailRequest request, CancellationToken ct = default)
    {
        var challenge = await LoadChallengeAsync(request, "register_with_email", ct);
        await VerifyCodeAsync(challenge, request.Code, ct);

        var intent = await db.AuthRegistrationIntents.FirstOrDefaultAsync(
            i => i.ChallengeId == challenge.Id, ct)
            ?? throw VerificationFailure("registration data not found");

        var user = new UserEntity
        {
            Id = Guid.NewGuid().ToString("N"),
            PubId = await GeneratePubIdAsync(ct),
            Username = intent.Username,
            Email = intent.Email,
            PasswdHash = intent.PasswordHash, // already hashed in the intent row
            UserGroupId = DefaultGroupId,
            CreatedAt = DateTime.UtcNow,
        };

        db.Users.Add(user);
        db.AuthRegistrationIntents.Remove(intent);
        challenge.VerifiedAt = DateTime.UtcNow;
        try
        {
            await db.SaveChangesAsync(ct); // user + intent deletion + verification in one transaction
        }
        catch (DbUpdateException)
        {
            throw new ModuleException(StatusCodes.Status409Conflict, AuthErrors.RegistrationFailed,
                "account could not be created");
        }

        logger.LogInformation("[auth] email registration completed for {PubId}", user.PubId);
        return IssueAuth(user);
    }

    public async Task<AuthResponse> VerifyLoginEmailAsync(
        VerifyEmailRequest request, string deviceFingerprint, string deviceName, CancellationToken ct = default)
    {
        if (string.IsNullOrWhiteSpace(deviceFingerprint))
        {
            throw VerificationFailure("device fingerprint required");
        }

        var challenge = await LoadChallengeAsync(request, "login_new_device", ct);
        await VerifyCodeAsync(challenge, request.Code, ct);

        var user = await db.Users.FirstOrDefaultAsync(u => u.Id == challenge.UserId, ct)
            ?? throw VerificationFailure("user not found");

        var device = await db.AuthDevices.FirstOrDefaultAsync(
            d => d.UserId == user.Id && d.DeviceFingerprint == deviceFingerprint, ct);
        if (device is null)
        {
            device = new AuthDevice
            {
                Id = Guid.NewGuid().ToString("N"), UserId = user.Id,
                DeviceFingerprint = deviceFingerprint, DeviceName = string.IsNullOrWhiteSpace(deviceName) ? null : deviceName,
                CreatedAt = DateTime.UtcNow,
            };
            db.AuthDevices.Add(device);
        }
        else if (!string.IsNullOrWhiteSpace(deviceName))
        {
            device.DeviceName = deviceName;
        }

        device.TrustedAt = DateTime.UtcNow;
        device.LastSeenAt = DateTime.UtcNow;
        device.UpdatedAt = DateTime.UtcNow;
        challenge.VerifiedAt = DateTime.UtcNow;
        await db.SaveChangesAsync(ct);

        logger.LogInformation("[auth] device {DeviceId} trusted for {UserId}", device.Id, user.Id);
        return IssueAuth(user, device.Id);
    }

    public async Task<RegisterSendCodeResponse> SendLoginVerificationEmailAsync(
        string userId, string deviceFingerprint, string deviceName, CancellationToken ct = default)
    {
        var user = await db.Users.FirstOrDefaultAsync(u => u.Id == userId, ct)
            ?? throw VerificationFailure("user not found");
        if (string.IsNullOrWhiteSpace(user.Email))
        {
            throw VerificationFailure("user has no email");
        }

        return await CreateChallengeAsync(userId, user.Email, "login_new_device",
            deviceFingerprint, deviceName, intent: null, ct);
    }

    public async Task<IReadOnlyList<DeviceResponse>> ListDevicesAsync(
        string userId, CancellationToken ct = default) =>
        await db.AuthDevices.AsNoTracking()
            .Where(d => d.UserId == userId)
            .OrderByDescending(d => d.LastSeenAt)
            .Select(d => new DeviceResponse(d.Id,
                d.DeviceName ?? string.Empty, d.IpAddress ?? string.Empty,
                d.LastSeenAt.ToString("O"), d.TrustedAt == null ? null : d.TrustedAt.Value.ToString("O")))
            .ToListAsync(ct);

    /// <summary>Expired challenges (cascade intents), tokens and stale devices.</summary>
    public async Task<(int Challenges, int Tokens, int Devices)> CleanupExpiredAsync(CancellationToken ct = default)
    {
        var now = DateTime.UtcNow;
        var challenges = await db.AuthEmailChallenges.Where(c => c.ExpiresAt <= now).ExecuteDeleteAsync(ct);
        var tokensCount = await db.AuthRefreshTokens
            .Where(t => t.ExpiresAt <= now || (t.RevokedAt != null && t.RevokedAt < now.AddDays(-30)))
            .ExecuteDeleteAsync(ct);
        var devices = await db.AuthDevices
            .Where(d => d.LastSeenAt < now.AddDays(-365)).ExecuteDeleteAsync(ct);
        return (challenges, tokensCount, devices);
    }

    // ── Internals ────────────────────────────────────────────────────────────

    private async Task<RegisterSendCodeResponse> CreateChallengeAsync(
        string? userId, string email, string purpose, string deviceFingerprint,
        string deviceName, AuthRegistrationIntent? intent, CancellationToken ct)
    {
        var code = VerificationCodes.Generate();
        var now = DateTime.UtcNow;
        var expiresAt = now.Add(VerificationCodes.Expiry);
        var challenge = new AuthEmailChallenge
        {
            Id = Guid.NewGuid().ToString("N"),
            UserId = userId,
            Email = email,
            Purpose = purpose,
            CodeHash = PasswordHasher.Hash(code),
            DeviceFingerprint = string.IsNullOrWhiteSpace(deviceFingerprint) ? null : deviceFingerprint,
            AttemptCount = 0,
            ExpiresAt = expiresAt,
            CreatedAt = now,
        };

        db.AuthEmailChallenges.Add(challenge);
        if (intent is not null)
        {
            intent.ChallengeId = challenge.Id;
            db.AuthRegistrationIntents.Add(intent);
        }
        await db.SaveChangesAsync(ct);
        await _mail.SendAsync(email, code, purpose, ct);

        return new RegisterSendCodeResponse(challenge.Id, expiresAt.ToString("O"));
    }

    private async Task<AuthEmailChallenge> LoadChallengeAsync(
        VerifyEmailRequest request, string expectedPurpose, CancellationToken ct)
    {
        if (string.IsNullOrWhiteSpace(request.ChallengeId) ||
            string.IsNullOrWhiteSpace(request.Code) || request.Code.Length != VerificationCodes.Length)
        {
            throw VerificationFailure("invalid challenge or code");
        }

        var challenge = await db.AuthEmailChallenges.FirstOrDefaultAsync(c => c.Id == request.ChallengeId, ct)
            ?? throw VerificationFailure("challenge not found");
        if (challenge.Purpose != expectedPurpose)
        {
            throw VerificationFailure("challenge purpose mismatch");
        }
        if (challenge.VerifiedAt is not null)
        {
            throw VerificationFailure("challenge already verified");
        }
        if (challenge.ExpiresAt <= DateTime.UtcNow)
        {
            throw VerificationFailure("challenge expired");
        }
        if (challenge.CooldownUntil is { } until && until > DateTime.UtcNow)
        {
            throw VerificationFailure("verification temporarily locked");
        }
        if (challenge.AttemptCount >= VerificationCodes.MaxAttempts)
        {
            throw VerificationFailure("too many attempts");
        }
        return challenge;
    }

    private async Task VerifyCodeAsync(AuthEmailChallenge challenge, string code, CancellationToken ct)
    {
        if (PasswordHasher.Verify(code, challenge.CodeHash))
        {
            return;
        }

        challenge.AttemptCount++;
        if (challenge.AttemptCount >= VerificationCodes.MaxAttempts)
        {
            challenge.CooldownUntil = DateTime.UtcNow.Add(VerificationCodes.Cooldown);
        }
        await db.SaveChangesAsync(ct);
        throw VerificationFailure("invalid verification code");
    }

    private AuthResponse IssueAuth(UserEntity user, string? deviceId = null)
    {
        var refreshToken = JwtTokenIssuer.GenerateRefreshToken();
        tokens.Store(refreshToken, user.Id, JwtTokenIssuer.RefreshTokenLifetime, deviceId);
        return new AuthResponse(issuer.IssueAccessToken(user), refreshToken, ToUserResponse(user));
    }

    private async Task<string> GeneratePubIdAsync(CancellationToken ct)
    {
        for (var i = 0; i < PubIdAttempts; i++)
        {
            var candidate = PubIdGenerator.GenerateUserPubId();
            if (!await db.Users.AnyAsync(u => u.PubId == candidate, ct))
            {
                return candidate;
            }
        }

        throw new InvalidOperationException("could not allocate a unique pubid");
    }

    private static void ValidateCredentials(string username, string password)
    {
        if (username.Length is < UsernameMinLength or > UsernameMaxLength)
        {
            throw new ModuleException(StatusCodes.Status400BadRequest, AuthErrors.InvalidRequest,
                $"username must be {UsernameMinLength}-{UsernameMaxLength} characters");
        }

        if (password.Length < PasswordMinLength)
        {
            throw new ModuleException(StatusCodes.Status400BadRequest, AuthErrors.InvalidRequest,
                $"password must be at least {PasswordMinLength} characters");
        }
    }

    private static void ValidateEmail(string email)
    {
        if (!email.Contains('@') || email.Length > 320)
        {
            throw new ModuleException(StatusCodes.Status400BadRequest, AuthErrors.InvalidRequest,
                "invalid email address");
        }
    }

    private static ModuleException VerificationFailure(string message) =>
        new(StatusCodes.Status400BadRequest, AuthErrors.VerificationFailed, message);

    private static ModuleException InvalidCredentials() =>
        new(StatusCodes.Status401Unauthorized, AuthErrors.LoginFailed, AuthErrors.InvalidCredentials);

    private static UserResponse ToUserResponse(UserEntity user) =>
        new(user.Id, user.PubId, user.Username, user.Name, user.AvatarUrl);
}
