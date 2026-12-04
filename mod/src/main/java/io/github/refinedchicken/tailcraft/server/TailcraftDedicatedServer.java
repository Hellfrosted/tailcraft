package io.github.refinedchicken.tailcraft.server;

import io.github.refinedchicken.tailcraft.Tailcraft;
import net.neoforged.api.distmarker.Dist;
import net.neoforged.fml.common.Mod;
import net.neoforged.fml.loading.FMLPaths;

/** Starts permanent Tailcraft hosting only on a physical dedicated server. */
@Mod(value = Tailcraft.MOD_ID, dist = Dist.DEDICATED_SERVER)
public final class TailcraftDedicatedServer {
    public TailcraftDedicatedServer() {
        TailcraftServer.register(FMLPaths.CONFIGDIR.get());
    }
}
