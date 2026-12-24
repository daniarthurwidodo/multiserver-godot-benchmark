using MpBench.Games;
using MpBench.Match;
using MpBench.Protocol;

namespace MpBench.App;

// What one new match needs from the server.
public sealed record GameParts(IPlayerOutput Output, Action OnDesync, uint MatchId);

public sealed record ScenarioSetup(Func<GameParts, IGame> BuildGame, int PlayersPerMatch);

public static class ScenarioSetups
{
    // A new scenario needs one line here and one file in Games.
    private static readonly Dictionary<Scenario, ScenarioSetup> BySetup = new()
    {
        [Scenario.Echo] = new ScenarioSetup(parts => new Echo(parts.Output), 1),
        [Scenario.Room] = new ScenarioSetup(parts => new Room(parts.Output), Constants.RoomSize),
        [Scenario.Fighting] = new ScenarioSetup(parts => new Fighting(parts.Output, parts.OnDesync, parts.MatchId), Constants.FightingPlayers),
    };

    public static bool TryGet(string name, out Scenario scenario, out ScenarioSetup setup)
    {
        setup = null!;
        return ScenarioNames.TryParse(name, out scenario) && BySetup.TryGetValue(scenario, out setup!);
    }
}
