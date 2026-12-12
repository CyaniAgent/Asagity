using Microsoft.Extensions.Configuration;
using Verse.Shared;
using Xunit;

namespace Verse.Tests;

/// <summary>Production must never fall back to a known or placeholder JWT secret.</summary>
public sealed class JwtSecretsTests
{
    private static IConfiguration Config(string secret) =>
        new ConfigurationBuilder().AddInMemoryCollection(
            new Dictionary<string, string?> { ["JWT_SECRET"] = secret }).Build();

    [Fact]
    public void ProductionRejectsHardcodedDefault() =>
        Assert.Throws<InvalidOperationException>(() =>
            JwtSecrets.Resolve(Config(JwtSecrets.DefaultSecret), "production"));

    [Fact]
    public void ProductionRejectsShortSecret() =>
        Assert.Throws<InvalidOperationException>(() =>
            JwtSecrets.Resolve(Config("too-short"), "production"));

    [Fact]
    public void ProductionRejectsUnresolvedPlaceholder() =>
        Assert.Throws<InvalidOperationException>(() =>
            JwtSecrets.Resolve(Config("REPLACE_ME_WITH_A_LONG_SECRET_VALUE_HERE"), "production"));

    [Fact]
    public void ProductionAcceptsStrongSecret()
    {
        const string secret = "a-strong-production-jwt-secret-32b";
        Assert.Equal(secret, JwtSecrets.Resolve(Config(secret), "production"));
    }

    [Fact]
    public void DevModeStillFallsBackToDefault() =>
        Assert.Equal(JwtSecrets.DefaultSecret,
            JwtSecrets.Resolve(Config(JwtSecrets.DefaultSecret), "lite"));

    [Fact]
    public void MissingModeIsTreatedAsProduction() =>
        Assert.Throws<InvalidOperationException>(() =>
            JwtSecrets.Resolve(Config(JwtSecrets.DefaultSecret), null));

    [Fact]
    public void DatabaselessModeStillFallsBackToDefault() =>
        Assert.Equal(JwtSecrets.DefaultSecret,
            JwtSecrets.Resolve(Config(JwtSecrets.DefaultSecret), "databaseless"));
}
