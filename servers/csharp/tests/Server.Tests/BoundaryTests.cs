using System.Text.RegularExpressions;

namespace MpBench.Tests;

// The module rules of the PRD (AC21). The table is the same as servers/go/boundary/boundary_test.go.
public class BoundaryTests
{
    private static readonly Dictionary<string, string[]> AllowedModules = new()
    {
        ["App"] = ["Transport", "Session", "Matchmaking", "Match", "Games"],
        ["Transport"] = [],
        ["Session"] = ["Transport"],
        ["Matchmaking"] = ["Session", "Match"],
        ["Match"] = [],
        ["Games"] = ["Match"],
    };

    // The shared base: every module can use it.
    private static readonly string[] SharedFolders = ["Protocol", "Metrics", "Logging"];

    private static readonly Regex ModuleReference = new(@"\bMpBench\.(App|Transport|Session|Matchmaking|Match|Games)\b");

    private static IEnumerable<string> SourceFolders() =>
        Directory.GetDirectories(RepoPaths.ServerSource)
            .Select(Path.GetFileName)
            .Where(name => name is not ("bin" or "obj"))
            .Select(name => name!);

    [Fact]
    public void EveryFolderIsAModuleOrSharedBase()
    {
        foreach (string folder in SourceFolders())
        {
            Assert.True(AllowedModules.ContainsKey(folder) || SharedFolders.Contains(folder), $"folder {folder} is not in the boundary table");
        }
    }

    [Fact]
    public void ModulesUseOnlyTheModulesInTheTable()
    {
        foreach (var (module, allowed) in AllowedModules)
        {
            foreach (string file in Directory.GetFiles(Path.Combine(RepoPaths.ServerSource, module), "*.cs", SearchOption.AllDirectories))
            {
                AssertReferences(module, allowed, file);
            }
        }
    }

    [Fact]
    public void SharedBaseUsesNoModule()
    {
        foreach (string folder in SharedFolders)
        {
            foreach (string file in Directory.GetFiles(Path.Combine(RepoPaths.ServerSource, folder), "*.cs", SearchOption.AllDirectories))
            {
                AssertReferences(folder, [], file);
            }
        }
    }

    [Fact]
    public void TheCheckFindsAForbiddenReference()
    {
        string source = "using MpBench.Games;\nnamespace MpBench.Session;";
        var found = ModuleReference.Matches(source).Cast<System.Text.RegularExpressions.Match>().Select(match => match.Groups[1].Value).ToArray();
        Assert.Equal(["Games", "Session"], found);
    }

    private static void AssertReferences(string module, string[] allowed, string file)
    {
        foreach (System.Text.RegularExpressions.Match match in ModuleReference.Matches(File.ReadAllText(file)))
        {
            string target = match.Groups[1].Value;
            Assert.True(target == module || allowed.Contains(target), $"{Path.GetFileName(file)}: module {module} must not use module {target}");
        }
    }
}
