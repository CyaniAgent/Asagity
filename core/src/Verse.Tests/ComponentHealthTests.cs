using Microsoft.EntityFrameworkCore;
using Microsoft.Extensions.Configuration;
using Verse.Api.Health;
using Verse.Data;
using Verse.Module.Instance;
using Verse.Shared;
using Xunit;

namespace Verse.Tests;

/// <summary>P2 acceptance: API liveness + .NET service readiness envelopes.</summary>
public sealed class ComponentHealthTests
{
    private sealed class FakeSurface(IReadOnlyCollection<string> routes) : IApiSurfaceProbe
    {
        public IReadOnlyCollection<string> RoutePatterns() => routes;
    }

    private static IConfiguration Config(params (string Key, string? Value)[] values) =>
        new ConfigurationBuilder()
            .AddInMemoryCollection(values.ToDictionary(v => v.Key, v => v.Value))
            .Build();

    private static IReadOnlyCollection<string> AllRoutes() => ServiceHealthOptions.Default
        .ModuleRoutePrefixes.Values.SelectMany(prefixes => prefixes.Select(p => $"{p}probe"))
        .ToArray();

    private static ServiceHealthService NewService(
        RuntimeMode mode, IConfiguration config, IReadOnlyCollection<string> routes,
        bool forceSqlite = false)
    {
        var options = new DbContextOptionsBuilder<VerseDbContext>();
        if (mode == RuntimeMode.Production && !forceSqlite)
        {
            options.UseNpgsql("Host=localhost;Database=asagity;Username=asagity;Password=x");
        }
        else
        {
            options.UseSqlite("Data Source=:memory:");
        }
        var db = new VerseDbContext(options.Options);
        return new ServiceHealthService(config, new DataOptions { Mode = mode }, db,
            new FakeSurface(routes), ServiceHealthOptions.Default);
    }

    [Fact]
    public void ApiHealthReportsApiComponentAndNullMaintenance()
    {
        var service = new InstanceService(null!, Config(("APP_VERSION", "v2026")),
            new DataOptions { Mode = RuntimeMode.Lite });

        var report = service.Health();

        Assert.Equal("api", report.Component);
        Assert.Equal("lite", report.Mode);
        Assert.Equal("v2026", report.Version);
        Assert.Equal(ComponentHealthReport.Ok, report.Status);
        Assert.Equal(200, report.HttpStatus);
        Assert.Null(report.Maintenance); // 开发中
        Assert.Equal(HealthCheck.Ok, report.Checks["process"].Status);
        Assert.Equal(HealthCheck.Ok, report.Checks["routing"].Status);
    }

    [Fact]
    public void ServiceHealthPassesWhenAllModulesAndDevEnvironmentAreReady()
    {
        var report = NewService(RuntimeMode.Lite, Config(), AllRoutes()).Check();

        Assert.Equal("service", report.Component);
        Assert.Equal("lite", report.Mode);
        Assert.Equal(ComponentHealthReport.Ok, report.Status);
        Assert.Equal(200, report.HttpStatus);
        Assert.Null(report.Maintenance);
        Assert.Equal(HealthCheck.Ok, report.Checks["modules"].Status);
        Assert.Equal(HealthCheck.Ok, report.Checks["database_provider"].Status);
        Assert.Equal(HealthCheck.Ok, report.Checks["environment"].Status);
        Assert.Equal(HealthCheck.Skipped, report.Checks["background_services"].Status);
    }

    [Fact]
    public void ServiceHealthDegradesWhenAModuleIsMissing()
    {
        var routes = AllRoutes().Where(r => !r.StartsWith("/api/auth", StringComparison.Ordinal)).ToArray();

        var report = NewService(RuntimeMode.Lite, Config(), routes).Check();

        Assert.Equal(ComponentHealthReport.Degraded, report.Status);
        Assert.Equal(503, report.HttpStatus);
        Assert.Equal(HealthCheck.Error, report.Checks["modules"].Status);
        Assert.Contains("auth", report.Checks["modules"].Reason, StringComparison.Ordinal);
    }

    [Fact]
    public void ServiceHealthRequiresProductionEnvironmentConfig()
    {
        var strongSecret = new string('x', 40);
        var good = Config(
            ("JWT_SECRET", strongSecret),
            ("CORS_ALLOWED_ORIGINS", "https://example.com"),
            ("WS_ALLOWED_ORIGINS", "https://example.com"));

        Assert.Equal(ComponentHealthReport.Ok,
            NewService(RuntimeMode.Production, good, AllRoutes()).Check().Status);

        var bad = Config(
            ("JWT_SECRET", strongSecret),
            ("CORS_ALLOWED_ORIGINS", "https://example.com"));
        var report = NewService(RuntimeMode.Production, bad, AllRoutes()).Check();

        Assert.Equal(ComponentHealthReport.Degraded, report.Status);
        Assert.Equal(503, report.HttpStatus);
        Assert.Contains("WS_ALLOWED_ORIGINS", report.Checks["environment"].Reason, StringComparison.Ordinal);
    }

    [Fact]
    public void ServiceHealthDetectsProviderMismatchInProduction()
    {
        // SQLite DbContext injected while mode says PostgreSQL → honest failure.
        var config = Config(
            ("JWT_SECRET", new string('x', 40)),
            ("CORS_ALLOWED_ORIGINS", "https://example.com"),
            ("WS_ALLOWED_ORIGINS", "https://example.com"));

        var report = NewService(RuntimeMode.Production, config, AllRoutes(), forceSqlite: true).Check();

        Assert.Equal(ComponentHealthReport.Degraded, report.Status);
        Assert.Equal(HealthCheck.Error, report.Checks["database_provider"].Status);
        Assert.Contains("Npgsql", report.Checks["database_provider"].Reason, StringComparison.Ordinal);
    }
}
