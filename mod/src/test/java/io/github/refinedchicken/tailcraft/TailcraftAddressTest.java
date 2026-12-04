package io.github.refinedchicken.tailcraft;

import org.junit.jupiter.api.Test;
import java.util.Base64;
import static org.junit.jupiter.api.Assertions.*;

class TailcraftAddressTest {
    /** A real address produced by tailcraft-helper (throwaway key). */
    static final String REAL = "tcpGFwWCBzTJ9SkvyjxZegO0oxpSqSs1oFK280E81M9cIJyj07J2FrWCDdk_rJb4LULuZLn3QV3BUBujUsensmCFcX9TJTGCQ3GGFxWCDWUybtANWPlp7ChCee5em8rVBKGwjC0YibXz7_3YKsUWFpGQEt";

    /** Constructs a candidate with a chosen encoded length and CBOR header. */
    private static String sized(int bytes, int first) {
        byte[] raw = new byte[bytes];
        raw[0] = (byte) first;
        for (int i = 1; i < bytes; i++) raw[i] = (byte) ((i * 37 + 11) & 0xFF);
        return "tc" + Base64.getUrlEncoder().withoutPadding().encodeToString(raw);
    }

    /** 80 characters (58 bytes): the shortest string the length floor admits. */
    private static final String MIN_LENGTH = sized(58, 0xA0);
    /** 1024 characters (766 bytes): the longest string the length ceiling admits. */
    private static final String MAX_LENGTH = sized(766, 0xA0);

    @Test void acceptsRealAddress() { assertTrue(TailcraftAddress.isAddress(REAL)); }
    @Test void acceptsSurroundingWhitespace() { assertTrue(TailcraftAddress.isAddress("  " + REAL + "\n")); }

    @Test void acceptsAddressesAtTheLengthBoundaries() {
        assertTrue(TailcraftAddress.isAddress(MIN_LENGTH));
        assertTrue(TailcraftAddress.isAddress(MAX_LENGTH));
    }

    @Test void rejectsDecodableAddressesOutsideTheLengthBoundaries() {
        // 79 characters cannot decode as base64url after removing the two-character prefix.
        assertFalse(TailcraftAddress.isAddress(sized(57, 0xA0))); // 78 characters
        assertFalse(TailcraftAddress.isAddress(MAX_LENGTH + "A")); // 1025 characters
    }

    @Test void rejectsANonMapCborHeader() {
        assertFalse(TailcraftAddress.isAddress(sized(58, 0xF6)));
    }

    @Test void rejectsARightLengthAddressWithoutThePrefix() {
        // Only the prefix guard can reject this: the length, the character set, the decode and
        // the CBOR header all pass.
        String wrongPrefix = "zz" + MIN_LENGTH.substring(2);
        assertFalse(TailcraftAddress.isAddress(wrongPrefix));
    }

    @Test void rejectsBase64Padding() {
        // The JDK decoder accepts '=' padding, so the character filter is what keeps a padded
        // address out; without it the result would differ from the unpadded one.
        String padded = MIN_LENGTH + "==";
        assertFalse(TailcraftAddress.isAddress(padded));
    }

    @Test void leavesHostnameAndPortInputsForNormalDns() {
        assertFalse(TailcraftAddress.isAddress("tcraft.net"));
        assertFalse(TailcraftAddress.isAddress(REAL + ".example.com"));
        assertFalse(TailcraftAddress.isAddress(REAL + ":25565"));
    }

    @Test void rejectsMissingInput() { assertFalse(TailcraftAddress.isAddress(null)); }
}
