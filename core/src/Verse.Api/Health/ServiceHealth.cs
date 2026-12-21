using Microsoft.AspNetCore.Routing;
using Verse.Data;
using Verse.Shared;

namespace Verse.Api.Health;

/// <summary>Live view of mapped routes, used to verify module assembly.</summary>
public interface IApiSurfaceProbe
{
    IReadOnlyCollection<string> RoutePatterns();
}

/// <summary>Default probe backed by ASP.NET Core's EndpointDataSource.</summary>
public sealed class EndpointDataSourceProbe(EndpointDataSource endpoints) : IApiSurfaceProbe
{
    public IReadOnlyCollection<string> RoutePatterns() => endpoints.Endpoints
        .OfType<RouteEndpoint>()
        .Select(e => e.RoutePattern.RawText)
        .Where(p => !string.IsNullOrEmpty(p))
        .Select(p => p!)
        .ToList();
}

/// <summary>Route prefixes that证明 each .NET module is really registered.</summary>
public sealed record ServiceHealthOptions(
    IReadOnlyDictionary<string, string[]> ModuleRoutePrefixes,
    IReadOnlyCollection<string> RequiredProductionConfig)
{
    public static ServiceHealthOptions Default { get; } = new(
        new Dictionary<string, string[]>
        {
            ["asset"] = ["/api/asset"],
            ["auth"] = ["/api/auth"],
            ["drive"] = ["/api/drive"],
            ["follow"] = ["/api/follow", "/api/users/"],
            ["instance"] = ["/api/meta", "/api/system", "/api/admin"],
            ["music"] = ["/api/music"],
            ["note"] = ["/api/notes", "/api/timeline", "/api/search"],
            ["shell"] = ["/api/shell"],
            ["user"] = ["/api/users"],
        },
        ["CORS_ALLOWED_ORIGINS", "WS_ALLOWED_ORIGINS"]);
}

public interface IServiceHealthService
{
    ComponentHealthReport Check();
}

/// <summary>
/// Readiness of the .NET service side (modules + app environment). PG/Valkey
/// connectivity belongs to the Engine probe and is deliberately not repeated.
/// </summary>
public sealed class ServiceHealthService(
    IConfiguration config,
    DataOptions dataOptions,
    VerseDbContext db,
    IApiSurfaceProbe surface,
    ServiceHealthOptions options) : IServiceHealthService
{
    public ComponentHealthReport Check()
    {
        var checks = new Dictionary<string, HealthCheck>
        {
            ["modules"] = CheckModules(),
            ["database_provider"] = CheckProvider(),
            ["environment"] = CheckEnvironment(),
            // Cleanup method exists but is not scheduled yet — never fabricate a pass.
            ["background_services"] = HealthCheck.Skip("cleanup job is not scheduled yet"),
        };

        var status = checks.Values.Any(c => c.Status == HealthCheck.Error)
            ? ComponentHealthReport.Degraded
            : ComponentHealthReport.Ok;

        return new ComponentHealthReport(
            "service", dataOptions.Mode.ToString().ToLowerInvariant(), status, null,
            config["APP_VERSION"] ?? "dev", DateTime.UtcNow.ToString("O"), checks);
    }

    private HealthCheck CheckModules()
    {
        var routes = surface.RoutePatterns();
        var missing = options.ModuleRoutePrefixes
            .Where(module => !routes.Any(route => module.Value.Any(prefix =>
                route.StartsWith(prefix, StringComparison.OrdinalIgnoreCase))))
            .Select(module => module.Key)
            .ToList();

        return missing.Count == 0
            ? HealthCheck.OK()
            : HealthCheck.Fail($"missing modules: {string.Join(", ", missing)}");
    }

    private HealthCheck CheckProvider()
    {
        var expected = dataOptions.Mode is RuntimeMode.Production or RuntimeMode.Dev
            ? "Npgsql.EntityFrameworkCore.PostgreSQL"
            : "Microsoft.EntityFrameworkCore.Sqlite";
        var actual = db.Database.ProviderName;
        return string.Equals(actual, expected, StringComparison.Ordinal)
            ? HealthCheck.OK()
            : HealthCheck.Fail($"provider={actual ?? "none"}, expected={expected}");
    }

    private HealthCheck CheckEnvironment()
    {
        if (dataOptions.Mode != RuntimeMode.Production)
        {
            return new HealthCheck(HealthCheck.Ok, "dev defaults are allowed in lite/dev mode");
        }

        var missing = options.RequiredProductionConfig
            .Where(key => string.IsNullOrWhiteSpace(config[key]))
            .ToList();
        try
        {
            _ = JwtSecrets.Resolve(config, dataOptions.Mode.ToString().ToLowerInvariant());
        }
        catch (Exception ex)
        {
            missing.Add($"JWT_SECRET: {ex.Message}");
        }

        return missing.Count == 0
            ? HealthCheck.OK()
            : HealthCheck.Fail($"missing: {string.Join(", ", missing)}");
    }
}
