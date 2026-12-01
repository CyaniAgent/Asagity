using Microsoft.EntityFrameworkCore;
using Microsoft.EntityFrameworkCore.Design;

namespace Verse.Data;

/// <summary>
/// Design-time context for `dotnet ef migrations add`, so tooling never boots
/// Verse.Api (which seeds accounts on startup). Defaults to the lite/SQLite
/// provider; migrations are portable because all timestamps use UtcText.
/// </summary>
public sealed class VerseDbContextFactory : IDesignTimeDbContextFactory<VerseDbContext>
{
    public VerseDbContext CreateDbContext(string[] args)
    {
        var options = new DbContextOptionsBuilder<VerseDbContext>()
            .UseSqlite("Data Source=asagity-design.db")
            .Options;
        return new VerseDbContext(options);
    }
}
