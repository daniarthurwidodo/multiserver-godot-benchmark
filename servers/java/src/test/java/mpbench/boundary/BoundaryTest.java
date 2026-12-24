package mpbench.boundary;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;
import org.junit.jupiter.api.Test;

/** Checks the module rules of the PRD (AC21). The table is the table of servers/go/boundary. */
class BoundaryTest {
    private static final Path MAIN_ROOT = Path.of("src/main/java/mpbench");
    private static final Path TEST_ROOT = Path.of("src/test/java/mpbench");
    private static final Pattern IMPORT = Pattern.compile("^\\s*import\\s+(?:static\\s+)?mpbench\\.(\\w+)[.;]", Pattern.MULTILINE);
    private static final Pattern QUALIFIED_USE = Pattern.compile("(?<![\\w.])mpbench\\.(\\w+)\\.[A-Za-z]");

    /** Each module can use only the modules in its list, plus the shared base. */
    private static final Map<String, Set<String>> ALLOWED_MODULES = Map.of(
            "app", Set.of("transport", "session", "matchmaking", "match", "games"),
            "transport", Set.of(),
            "session", Set.of("transport"),
            "matchmaking", Set.of("session", "match"),
            "match", Set.of(),
            "games", Set.of("match"));

    private static final Set<String> SHARED_BASE = Set.of("protocol", "metrics", "applog");

    @Test
    void everyModuleUsesOnlyTheModulesTheTableAllows() throws IOException {
        List<String> violations = findViolations(MAIN_ROOT);
        violations.addAll(findViolations(TEST_ROOT));
        assertEquals(List.of(), violations);
    }

    @Test
    void everyPackageIsAModuleOrSharedBase() throws IOException {
        try (Stream<Path> entries = Files.list(MAIN_ROOT)) {
            for (Path entry : entries.filter(Files::isDirectory).toList()) {
                String name = entry.getFileName().toString();
                assertTrue(ALLOWED_MODULES.containsKey(name) || SHARED_BASE.contains(name),
                        "package " + name + " is not in the boundary table");
            }
        }
    }

    @Test
    void theCheckFindsAForbiddenImport() {
        assertEquals(List.of("games must not use transport"),
                violationsOf("games", "import mpbench.transport.Conn;\nimport mpbench.match.Game;\n"));
        assertEquals(List.of("match must not use session"),
                violationsOf("match", "class A { mpbench.session.Manager manager; }"));
        assertEquals(List.of(), violationsOf("session", "import mpbench.transport.Conn;\nimport mpbench.protocol.Packet;\n"));
    }

    private static List<String> findViolations(Path root) throws IOException {
        List<String> violations = new ArrayList<>();
        for (String module : ALLOWED_MODULES.keySet()) {
            Path folder = root.resolve(module);
            if (!Files.isDirectory(folder)) {
                continue;
            }
            try (Stream<Path> files = Files.walk(folder)) {
                for (Path file : files.filter(path -> path.toString().endsWith(".java")).toList()) {
                    violationsOf(module, Files.readString(file)).forEach(item -> violations.add(file + ": " + item));
                }
            }
        }
        return violations;
    }

    private static List<String> violationsOf(String module, String source) {
        List<String> violations = new ArrayList<>();
        for (Pattern pattern : List.of(IMPORT, QUALIFIED_USE)) {
            Matcher matcher = pattern.matcher(source);
            while (matcher.find()) {
                String target = matcher.group(1);
                String message = module + " must not use " + target;
                boolean isAllowed = target.equals(module) || SHARED_BASE.contains(target)
                        || ALLOWED_MODULES.get(module).contains(target);
                if (!isAllowed && !violations.contains(message)) {
                    violations.add(message);
                }
            }
        }
        return violations;
    }
}
