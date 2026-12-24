package mpbench.protocol;

import java.util.Locale;

public enum Scenario {
    ECHO(1),
    ROOM(2),
    FIGHTING(3),
    RACING(4),
    BATTLE_ROYALE(5);

    private final int id;

    Scenario(int id) {
        this.id = id;
    }

    public int id() {
        return id;
    }

    public String label() {
        return name().toLowerCase(Locale.ROOT);
    }

    /** Maps a scenario name from the command line to the scenario, or null when the name is unknown. */
    public static Scenario fromName(String name) {
        for (Scenario scenario : values()) {
            if (scenario.label().equals(name)) {
                return scenario;
            }
        }
        return null;
    }
}
