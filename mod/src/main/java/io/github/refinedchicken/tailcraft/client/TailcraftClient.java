package io.github.refinedchicken.tailcraft.client;

import io.github.refinedchicken.tailcraft.Tailcraft;
import net.minecraft.client.Minecraft;
import net.neoforged.api.distmarker.Dist;
import net.neoforged.fml.common.Mod;
import net.neoforged.neoforge.common.NeoForge;
import net.neoforged.neoforge.client.event.ClientTickEvent;
import net.neoforged.neoforge.client.event.ClientPlayerNetworkEvent;

/** Physical-client entrypoint; no client classes load in dedicated-server processes. */
@Mod(value = Tailcraft.MOD_ID, dist = Dist.CLIENT)
public final class TailcraftClient {
    public TailcraftClient() {
        NeoForge.EVENT_BUS.addListener(ClientTickEvent.Post.class, this::onClientTick);
        NeoForge.EVENT_BUS.addListener(ClientPlayerNetworkEvent.LoggingOut.class, event -> LanHost.INSTANCE.stop());
        Runtime.getRuntime().addShutdownHook(new Thread(() -> {
            LanHost.INSTANCE.stop();
            ClientTunnels.INSTANCE.close();
        }, "tailcraft-client-shutdown"));
    }

    private void onClientTick(ClientTickEvent.Post event) {
        Minecraft client = Minecraft.getInstance();
        LanHost.INSTANCE.tick(client);
        ClientTunnels.INSTANCE.tick(client);
    }
}
