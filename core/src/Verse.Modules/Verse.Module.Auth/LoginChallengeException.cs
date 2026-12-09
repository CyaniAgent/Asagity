namespace Verse.Module.Auth;

/// <summary>
/// A successful password check that requires new-device email verification
/// before a token can be issued. The auth module maps it to HTTP 202 + challenge.
/// </summary>
public sealed class LoginChallengeException(LoginChallengeResponse challenge)
    : Exception("new device verification required")
{
    public LoginChallengeResponse Challenge { get; } = challenge;
}
