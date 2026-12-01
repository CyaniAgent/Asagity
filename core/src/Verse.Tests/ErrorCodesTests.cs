using System.Text.RegularExpressions;
using Verse.Module.Auth;
using Verse.Module.Follow;
using Verse.Module.Note;
using Xunit;

namespace Verse.Tests;

/// <summary>防复辟护栏：错误码必须语义化，禁止 ERR 14101 这类数字暗号。</summary>
public sealed class ErrorCodesTests
{
    [Fact]
    public void AllErrorCodesAreSemantic()
    {
        string[] codes =
        [
            AuthErrors.InvalidCredentials, AuthErrors.InvalidRefreshToken,
            NoteErrors.NoteNotFound, NoteErrors.NoteDeleted, NoteErrors.NoteForbidden,
            NoteErrors.InvalidContent, NoteErrors.InvalidPoll,
            FollowErrors.FollowNotAllowed, FollowErrors.CannotFollowSelf,
            FollowErrors.FollowRequestNotFound,
        ];

        foreach (var code in codes)
        {
            Assert.Matches(new Regex("^[A-Z][A-Z0-9_]*$"), code);
        }
    }
}
