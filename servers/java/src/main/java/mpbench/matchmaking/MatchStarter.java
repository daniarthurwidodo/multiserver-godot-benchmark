package mpbench.matchmaking;

import mpbench.match.Match;

/** Starts one new match. */
@FunctionalInterface
public interface MatchStarter {
    Match start();
}
