using MailKit.Net.Smtp;
using MailKit.Security;
using MimeKit;

namespace Verse.Module.Auth;

/// <summary>Fallback used when SMTP is not configured (or in tests without mail).</summary>
public sealed class NoOpVerificationMailSender : IVerificationMailSender
{
    public bool IsEnabled => false;
    public Task SendAsync(string email, string code, string purpose, CancellationToken ct = default) =>
        Task.CompletedTask;
}

/// <summary>Mail delivery port for verification codes (fakeable in tests).</summary>
public interface IVerificationMailSender
{
    bool IsEnabled { get; }
    Task SendAsync(string email, string code, string purpose, CancellationToken ct = default);
}

/// <summary>
/// SMTP delivery via MailKit. Env names mirror the Go engine's mail config:
/// MAIL_SMTP_HOST / PORT / USER / PASSWORD / MAIL_FROM / MAIL_FROM_NAME.
/// Unconfigured instances never send (and never log the code).
/// </summary>
public sealed class SmtpVerificationMailSender(
    IConfiguration config,
    ILogger<SmtpVerificationMailSender> logger) : IVerificationMailSender
{
    private string Host => config["MAIL_SMTP_HOST"] ?? string.Empty;
    private string PortRaw => config["MAIL_SMTP_PORT"] ?? "587";
    private string User => config["MAIL_SMTP_USER"] ?? string.Empty;
    private string Password => config["MAIL_SMTP_PASSWORD"] ?? string.Empty;
    private string From => config["MAIL_FROM"] ?? string.Empty;
    private string FromName => config["MAIL_FROM_NAME"] ?? "Asagity";

    public bool IsEnabled =>
        !string.IsNullOrWhiteSpace(Host) && !string.IsNullOrWhiteSpace(User) &&
        !string.IsNullOrWhiteSpace(Password) && !string.IsNullOrWhiteSpace(From);

    public async Task SendAsync(string email, string code, string purpose, CancellationToken ct = default)
    {
        if (!IsEnabled)
        {
            logger.LogWarning("[auth] verification mail not sent: SMTP is not configured");
            return;
        }

        if (!int.TryParse(PortRaw, out var port) || port <= 0)
        {
            port = 587;
        }

        var (subject, purposeText) = purpose switch
        {
            "register_with_email" => ("【Asagity】注册验证码", "注册"),
            "login_new_device" => ("【Asagity】登录验证码", "登录"),
            _ => ("【Asagity】验证码", "验证"),
        };

        var body = $"""
            亲爱的用户：

            您好！

            您正在进行 {purposeText} 操作，您的验证码是：{code}

            该验证码 15 分钟内有效，请尽快完成验证。

            如果这不是您的操作，请忽略此邮件。

            ---
            Asagity (アサギティ)
            The Cyan-tinted Decentralized Social Universe
            """;

        var message = new MimeMessage
        {
            Subject = subject,
            Body = new TextPart("plain") { Text = body },
        };
        message.From.Add(new MailboxAddress(FromName, From));
        message.To.Add(MailboxAddress.Parse(email));

        using var client = new SmtpClient();
        await client.ConnectAsync(Host, port, SecureSocketOptions.StartTls, ct);
        await client.AuthenticateAsync(User, Password, ct);
        // MailKit 5 replaced SendAsync(MimeMessage) with an ISendRequest overload.
        await client.SendAsync(new SmtpSendRequest(message), ct);
        await client.DisconnectAsync(true, ct);
    }
}
