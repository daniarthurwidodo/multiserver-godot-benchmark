package mpbench.app;

/** The settings of the command line (SPEC section 6). */
public record Config(String lang, String scenario, String udp, String ws, String metrics, String logLevel) {
    public static final String DEFAULT_LANG = "java";
    public static final String DEFAULT_SCENARIO = "echo";
    public static final String DEFAULT_UDP = ":9000";
    public static final String DEFAULT_WS = ":9001";
    public static final String DEFAULT_METRICS = "server-metrics.jsonl";
    public static final String DEFAULT_LOG_LEVEL = "info";

    public static Config defaults() {
        return new Config(DEFAULT_LANG, DEFAULT_SCENARIO, DEFAULT_UDP, DEFAULT_WS, DEFAULT_METRICS, DEFAULT_LOG_LEVEL);
    }

    /** The value of the {@code service} field of each log line. */
    public String serviceName() {
        return lang + "-server";
    }
}
