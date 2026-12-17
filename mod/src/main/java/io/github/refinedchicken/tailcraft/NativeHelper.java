package io.github.refinedchicken.tailcraft;

import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import net.neoforged.fml.ModList;
import net.neoforged.fml.loading.FMLEnvironment;
import net.neoforged.fml.loading.FMLPaths;

import java.io.IOException;
import java.io.InputStream;
import java.nio.channels.FileChannel;
import java.nio.channels.FileLock;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.nio.file.StandardOpenOption;
import java.security.MessageDigest;
import java.util.HexFormat;
import java.util.concurrent.ConcurrentHashMap;

public final class NativeHelper {
    private static final ConcurrentHashMap<Path, VerifiedFile> VERIFIED = new ConcurrentHashMap<>();

    private NativeHelper() {}

    public static Path extract() throws IOException {
        String override = System.getenv("TAILCRAFT_HELPER");
        if (override != null && !override.isBlank()) {
            if (FMLEnvironment.production) {
                throw new IOException("TAILCRAFT_HELPER is only available in a development environment");
            }
            Path executable = Path.of(override).toAbsolutePath();
            if (!Files.isRegularFile(executable) || !Files.isExecutable(executable)) {
                throw new IOException("TAILCRAFT_HELPER is not an executable file: " + executable);
            }
            return executable;
        }
        Platform platform = Platform.current();
        String relative = platform.resourceDirectory() + "/" + platform.executableName();
        String resource = "/assets/tailcraft/native/" + relative;
        JsonObject sums = checksums();
        if (!sums.has(relative) || !sums.get(relative).isJsonPrimitive()) throw new IOException("Missing checksum for " + relative);
        String expected = sums.get(relative).getAsString();
        String version = ModList.get().getModContainerById(Tailcraft.MOD_ID).orElseThrow()
                .getModInfo().getVersion().toString();
        Path dir = FMLPaths.GAMEDIR.get().resolve(".tailcraft").resolve(version)
                .resolve(platform.resourceDirectory());
        Files.createDirectories(dir);
        Path destination = dir.resolve(platform.executableName());
        Path lockPath = dir.resolve("extract.lock");
        try (FileChannel channel = FileChannel.open(lockPath, StandardOpenOption.CREATE, StandardOpenOption.WRITE);
             FileLock ignored = channel.lock()) {
            if (Files.isRegularFile(destination)) {
                if (alreadyVerified(destination, expected)) return destination;
                if (sha256(destination).equalsIgnoreCase(expected)) {
                    rememberVerified(destination, expected);
                    return destination;
                }
            }
            Path temporary = Files.createTempFile(dir, "tailcraft-helper-", ".tmp");
            try {
                try (InputStream in = NativeHelper.class.getResourceAsStream(resource)) {
                    if (in == null) {
                        throw new IOException("This mod JAR does not contain a helper for " + platform.resourceDirectory());
                    }
                    Files.copy(in, temporary, StandardCopyOption.REPLACE_EXISTING);
                }
                if (!sha256(temporary).equalsIgnoreCase(expected)) {
                    throw new IOException("Packaged helper checksum mismatch for " + relative);
                }
                if (!platform.os().equals("windows") && !temporary.toFile().setExecutable(true, true)) {
                    throw new IOException("Could not make helper executable: " + temporary);
                }
                try {
                    Files.move(temporary, destination, StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING);
                } catch (AtomicMoveNotSupportedException e) {
                    Files.move(temporary, destination, StandardCopyOption.REPLACE_EXISTING);
                }
                rememberVerified(destination, expected);
                return destination;
            } finally {
                Files.deleteIfExists(temporary);
            }
        }
    }

    private static boolean alreadyVerified(Path path, String expected) throws IOException {
        VerifiedFile verified = VERIFIED.get(path);
        if (verified == null || !verified.sha256().equalsIgnoreCase(expected)) return false;
        return Files.size(path) == verified.size()
                && Files.getLastModifiedTime(path).toMillis() == verified.modifiedMillis();
    }

    private static void rememberVerified(Path path, String expected) throws IOException {
        VERIFIED.put(path, new VerifiedFile(expected, Files.size(path), Files.getLastModifiedTime(path).toMillis()));
    }

    private record VerifiedFile(String sha256, long size, long modifiedMillis) {}

    static JsonObject checksums() throws IOException {
        try (InputStream in = NativeHelper.class.getResourceAsStream("/assets/tailcraft/native/checksums.json")) {
            if (in == null) throw new IOException("Missing native checksums");
            return JsonParser.parseString(new String(in.readAllBytes(), java.nio.charset.StandardCharsets.UTF_8)).getAsJsonObject();
        }
    }

    static String sha256(Path path) throws IOException {
        try {
            MessageDigest digest = MessageDigest.getInstance("SHA-256");
            try (InputStream in = Files.newInputStream(path)) { in.transferTo(new java.security.DigestOutputStream(java.io.OutputStream.nullOutputStream(), digest)); }
            return HexFormat.of().formatHex(digest.digest());
        } catch (java.security.NoSuchAlgorithmException impossible) { throw new AssertionError(impossible); }
    }
}
