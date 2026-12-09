using Verse.Shared;

namespace Verse.Module.Auth;

/// <summary>Error codes ported from Go <c>auth/dto</c> constants and <c>auth/handler</c>.</summary>
public static class AuthErrors
{
    public const string InvalidCredentials = "INVALID_CREDENTIALS";
    public const string InvalidRefreshToken = "INVALID_REFRESH_TOKEN";
    public const string InvalidRequest = "INVALID_REQUEST";
    public const string RegistrationFailed = "REGISTRATION_FAILED";
    public const string LoginFailed = "LOGIN_FAILED";
    public const string RefreshFailed = "REFRESH_FAILED";
    public const string LogoutFailed = "LOGOUT_FAILED";
    public const string LogoutAllFailed = "LOGOUT_ALL_FAILED";
    public const string Unauthorized = "UNAUTHORIZED";
    public const string UserNotFound = "USER_NOT_FOUND";
    public const string VerificationFailed = "VERIFICATION_FAILED";

}

/// <summary>
/// Contract ported from Go <c>auth/service.Service</c>. Username/password,
/// email challenges, device trust and EF-backed sessions are all live on .NET.
/// </summary>
public interface IAuthService
{
    Task<AuthResponse> RegisterAsync(RegisterRequest request, CancellationToken ct = default);
    Task<RegisterSendCodeResponse> RegisterWithEmailAsync(RegisterWithEmailRequest request, CancellationToken ct = default);
    Task<AuthResponse> VerifyRegisterEmailAsync(VerifyEmailRequest request, CancellationToken ct = default);
    Task<AuthResponse> LoginAsync(LoginRequest request, CancellationToken ct = default);

    /// <summary>Login with device fingerprint; throws LoginChallengeException for new devices.</summary>
    Task<AuthResponse> LoginWithDeviceAsync(
        LoginRequest request, string deviceFingerprint, string deviceName, CancellationToken ct = default);

    Task<IReadOnlyList<DeviceResponse>> ListDevicesAsync(string userId, CancellationToken ct = default);
    Task<AuthResponse> VerifyLoginEmailAsync(VerifyEmailRequest request, string deviceFingerprint, string deviceName, CancellationToken ct = default);
    Task<AuthResponse> RefreshAsync(string refreshToken, CancellationToken ct = default);
    Task LogoutAsync(string refreshToken, CancellationToken ct = default);
    Task LogoutAllAsync(string userId, CancellationToken ct = default);
    Task<UserResponse> MeAsync(string userId, CancellationToken ct = default);
    Task<RegisterSendCodeResponse> SendLoginVerificationEmailAsync(string userId, string deviceFingerprint, string deviceName, CancellationToken ct = default);
}


