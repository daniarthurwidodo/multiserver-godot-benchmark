package mpbench.games;

/** Counts checksum and result mismatches. The metrics collector provides it. */
@FunctionalInterface
public interface DesyncCounter {
    void addDesync();
}
