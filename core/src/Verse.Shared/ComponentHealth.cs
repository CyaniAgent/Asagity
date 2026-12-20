using System.Text.Json.Serialization;

namespace Verse.Shared;

/// <summary>One probe result: ok|error|skipped. Skipped rows carry a reason and
/// do not count toward the component status.</summary>
public sealed record HealthCheck(
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("reason")] string? Reason = null)
{
    public const string Ok = "ok";
    public const string Error = "error";
    public const string Skipped = "skipped";

    public static HealthCheck OK() => new(Ok);
    public static HealthCheck Fail(string reason) => new(Error, reason);
    public static HealthCheck Skip(string reason) => new(Skipped, reason);
}

/// <summary>Wire contract shared by the engine, service and API probes.
/// maintenance=null means the capability is still 开发中 (not implemented).</summary>
public sealed record ComponentHealthReport(
    [property: JsonPropertyName("component")] string Component,
    [property: JsonPropertyName("mode")] string Mode,
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("maintenance")] bool? Maintenance,
    [property: JsonPropertyName("version")] string Version,
    [property: JsonPropertyName("checked_at")] string CheckedAt,
    [property: JsonPropertyName("checks")] IReadOnlyDictionary<string, HealthCheck> Checks)
{
    public const string Ok = "ok";
    public const string Degraded = "degraded";

    [JsonIgnore]
    public int HttpStatus => Status == Ok
        ? StatusCodes.Status200OK
        : StatusCodes.Status503ServiceUnavailable;
}
