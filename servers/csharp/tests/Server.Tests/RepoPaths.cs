namespace MpBench.Tests;

internal static class RepoPaths
{
    public static string Find(string relativePath)
    {
        var directory = new DirectoryInfo(AppContext.BaseDirectory);
        while (directory is not null)
        {
            string candidate = Path.Combine(directory.FullName, relativePath);
            if (File.Exists(candidate) || Directory.Exists(candidate)) return candidate;
            directory = directory.Parent;
        }
        throw new FileNotFoundException($"{relativePath} not found above {AppContext.BaseDirectory}");
    }

    public static string Vectors => Find(Path.Combine("protocol", "vectors", "packets.json"));

    public static string ConstantsJson => Find(Path.Combine("protocol", "constants.json"));

    public static string ServerSource => Find(Path.Combine("src", "Server"));
}
