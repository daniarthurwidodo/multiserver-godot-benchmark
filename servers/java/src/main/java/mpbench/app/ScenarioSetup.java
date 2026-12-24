package mpbench.app;

import java.util.EnumMap;
import java.util.Map;
import java.util.function.Function;
import mpbench.games.DesyncCounter;
import mpbench.games.Echo;
import mpbench.games.Fighting;
import mpbench.games.Room;
import mpbench.match.Game;
import mpbench.match.PlayerOutput;
import mpbench.protocol.Protocol;
import mpbench.protocol.Scenario;

/** How to build the game of a scenario. A new scenario needs one line here and one file in games. */
record ScenarioSetup(Function<GameParts, Game> build, int playersPerMatch) {
    /** What one new match needs from the server. */
    record GameParts(PlayerOutput output, DesyncCounter desyncs, long matchId) {
    }

    private static final int ECHO_PLAYERS_PER_MATCH = 1;
    private static final Map<Scenario, ScenarioSetup> SETUPS = new EnumMap<>(Scenario.class);

    static {
        SETUPS.put(Scenario.ECHO, new ScenarioSetup(parts -> new Echo(parts.output()), ECHO_PLAYERS_PER_MATCH));
        SETUPS.put(Scenario.ROOM, new ScenarioSetup(parts -> new Room(parts.output()), Protocol.ROOM_SIZE));
        SETUPS.put(Scenario.FIGHTING, new ScenarioSetup(
                parts -> new Fighting(parts.output(), parts.desyncs(), parts.matchId()), Protocol.FIGHTING_PLAYERS));
    }

    /** Returns null when the server does not run the scenario yet. */
    static ScenarioSetup of(Scenario scenario) {
        return SETUPS.get(scenario);
    }
}
