package mpbench.protocol;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;

/** Finds the files of protocol/. The Docker build copies them to the same relative place. */
public final class ProtocolFiles {
    private static final String PROPERTY_DIR = "protocol.dir";
    private static final String DEFAULT_DIR = "../../protocol";

    private ProtocolFiles() {
    }

    public static Object readJson(String relativePath) throws IOException {
        Path dir = Path.of(System.getProperty(PROPERTY_DIR, DEFAULT_DIR));
        return MiniJson.parse(Files.readString(dir.resolve(relativePath)));
    }
}
