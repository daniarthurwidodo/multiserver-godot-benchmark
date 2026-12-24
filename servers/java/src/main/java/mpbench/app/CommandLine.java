package mpbench.app;

import java.util.HashMap;
import java.util.Map;

/** Reads the flags {@code -name value}, {@code --name value} and {@code -name=value}. */
final class CommandLine {
    private static final String FLAG_LANG = "lang";
    private static final String FLAG_SCENARIO = "scenario";
    private static final String FLAG_UDP = "udp";
    private static final String FLAG_WS = "ws";
    private static final String FLAG_METRICS = "metrics";
    private static final String FLAG_LOG_LEVEL = "log-level";

    private CommandLine() {
    }

    /** Throws IllegalArgumentException for an unknown flag or a flag without a value. */
    static Config parse(String[] args) {
        Config defaults = Config.defaults();
        Map<String, String> values = new HashMap<>(Map.of(
                FLAG_LANG, defaults.lang(),
                FLAG_SCENARIO, defaults.scenario(),
                FLAG_UDP, defaults.udp(),
                FLAG_WS, defaults.ws(),
                FLAG_METRICS, defaults.metrics(),
                FLAG_LOG_LEVEL, defaults.logLevel()));
        for (int index = 0; index < args.length; index++) {
            String[] flag = splitFlag(args[index]);
            if (!values.containsKey(flag[0])) {
                throw new IllegalArgumentException("unknown flag: " + args[index]);
            }
            if (flag[1] == null) {
                index++;
                if (index >= args.length) {
                    throw new IllegalArgumentException("flag needs a value: " + args[index - 1]);
                }
                flag[1] = args[index];
            }
            values.put(flag[0], flag[1]);
        }
        return new Config(values.get(FLAG_LANG), values.get(FLAG_SCENARIO), values.get(FLAG_UDP),
                values.get(FLAG_WS), values.get(FLAG_METRICS), values.get(FLAG_LOG_LEVEL));
    }

    /** Returns the flag name and its value, or null as the value when the next argument holds it. */
    private static String[] splitFlag(String argument) {
        String name = argument.startsWith("--") ? argument.substring(2) : argument.startsWith("-") ? argument.substring(1) : argument;
        int equals = name.indexOf('=');
        if (equals < 0) {
            return new String[] {name, null};
        }
        return new String[] {name.substring(0, equals), name.substring(equals + 1)};
    }
}
