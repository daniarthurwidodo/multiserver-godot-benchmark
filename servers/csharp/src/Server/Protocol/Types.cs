namespace MpBench.Protocol;

public enum MessageType : byte
{
    Join = 1,
    Welcome = 2,
    Input = 3,
    Snapshot = 4,
    Event = 5,
    Ping = 6,
    Result = 7,
}

public enum EventKind : byte
{
    MatchStart = 1,
    Checksum = 2,
    Desync = 3,
    Ack = 4,
}

public enum Scenario : byte
{
    Echo = 1,
    Room = 2,
    Fighting = 3,
    Racing = 4,
    BattleRoyale = 5,
}

public static class ScenarioNames
{
    private static readonly Dictionary<string, Scenario> ByName = new()
    {
        ["echo"] = Scenario.Echo,
        ["room"] = Scenario.Room,
        ["fighting"] = Scenario.Fighting,
        ["racing"] = Scenario.Racing,
        ["battle_royale"] = Scenario.BattleRoyale,
    };

    public static bool TryParse(string name, out Scenario scenario) => ByName.TryGetValue(name, out scenario);
}
