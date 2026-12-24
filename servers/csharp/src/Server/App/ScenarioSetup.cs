using MpBench.Games;
using MpBench.Match;
using MpBench.Protocol;

namespace MpBench.App;

public sealed record ScenarioSetup(Func<IPlayerOutput, IGame> BuildGame, int PlayersPerMatch);

public static class ScenarioSetups
{
    // A new scenario needs one line here and one file in Games.
    private static readonly Dictionary<Scenario, ScenarioSetup> BySetup = new()
    {
        [Scenario.Echo] = new ScenarioSetup(output => new Echo(output), 1),
        [Scenario.Room] = new ScenarioSetup(output => new Room(output), Constants.RoomSize),
    };

    public static bool TryGet(string name, out Scenario scenario, out ScenarioSetup setup)
    {
        setup = null!;
        return ScenarioNames.TryParse(name, out scenario) && BySetup.TryGetValue(scenario, out setup!);
    }
}
