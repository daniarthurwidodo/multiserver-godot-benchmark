package mpbench.app;

import java.util.EnumMap;
import java.util.Map;
import java.util.function.Function;
import mpbench.games.Echo;
import mpbench.games.Room;
import mpbench.match.Game;
import mpbench.match.PlayerOutput;
import mpbench.protocol.Protocol;
import mpbench.protocol.Scenario;

/** How to build the game of a scenario. A new scenario needs one line here and one file in games. */
record ScenarioSetup(Function<PlayerOutput, Game> build, int playersPerMatch) {
    private static final int ECHO_PLAYERS_PER_MATCH = 1;
    private static final Map<Scenario, ScenarioSetup> SETUPS = new EnumMap<>(Scenario.class);

    static {
        SETUPS.put(Scenario.ECHO, new ScenarioSetup(Echo::new, ECHO_PLAYERS_PER_MATCH));
        SETUPS.put(Scenario.ROOM, new ScenarioSetup(Room::new, Protocol.ROOM_SIZE));
    }

    /** Returns null when the server does not run the scenario yet. */
    static ScenarioSetup of(Scenario scenario) {
        return SETUPS.get(scenario);
    }
}
