package io.github.refinedchicken.tailcraft.client;

import io.github.refinedchicken.tailcraft.HelperEvent;
import io.github.refinedchicken.tailcraft.HelperProcess;

import net.minecraft.client.Minecraft;
import net.minecraft.client.gui.components.toasts.SystemToast;
import net.minecraft.client.server.IntegratedServer;
import net.minecraft.network.chat.ClickEvent;
import net.minecraft.network.chat.HoverEvent;
import net.minecraft.network.chat.Component;
import net.minecraft.ChatFormatting;

import java.time.Duration;
import java.util.List;

import static io.github.refinedchicken.tailcraft.Tailcraft.LOG;

/**
 * Shares a singleplayer world opened to LAN with a temporary Tailcraft address. A new address is
 * made every time, like vanilla's random LAN port, and it dies with the world.
 */
public final class LanHost {
    public static final LanHost INSTANCE = new LanHost();

    private static final Duration STARTUP_TIMEOUT = Duration.ofSeconds(30);

    /** Set by the Open to LAN screen's toggle; consumed by the next successful openToLan. */
    private boolean shareOnOpen;
    private volatile Session session;

    private LanHost() {}

    public synchronized void setShareOnOpen(boolean share) {
        shareOnOpen = share;
    }

    /** Called right after the integrated server is published to LAN on {@code port}. */
    public synchronized void onLanOpened(IntegratedServer server, int port) {
        if (!shareOnOpen) return;
        shareOnOpen = false;
        stop();
        Minecraft client = Minecraft.getInstance();
        HelperProcess process;
        try {
            process = HelperProcess.start(List.of("host", "--target", "127.0.0.1:" + port), event -> onEvent(client, event));
        } catch (Exception e) {
            showFailure(client, e.getMessage());
            return;
        }
        Session started = new Session(process, server);
        session = started;
        process.ready(STARTUP_TIMEOUT).whenComplete((event, error) -> {
            if (error != null) {
                synchronized (this) {
                    if (session == started) stop();
                }
                showFailure(client, rootMessage(error));
            } else {
                client.execute(() -> announce(client, event));
            }
        });
    }

    public void tick(Minecraft client) {
        if (session == null) return;
        tickSession(client);
    }

    private synchronized void tickSession(Minecraft client) {
        if (session == null) return;
        IntegratedServer server = client.getSingleplayerServer();
        if (!session.process.isAlive() || server != session.server || !server.isRunning()) stop();
    }

    public synchronized void stop() {
        if (session == null) return;
        Session stopped = session;
        session = null;
        stopped.process.closeAsync();
    }

    private void onEvent(Minecraft client, HelperEvent event) {
        if (!event.type().equals("error")) return;
        boolean wasRunning;
        synchronized (this) {
            wasRunning = session != null;
            stop();
        }
        if (wasRunning) showFailure(client, event.message());
    }

    private static void announce(Minecraft client, HelperEvent event) {
        String address = event.address();
        Component copy = Component.translatable("tailcraft.lan.copy").withStyle(style -> style
                .withColor(ChatFormatting.GREEN)
                .withClickEvent(new ClickEvent(ClickEvent.Action.COPY_TO_CLIPBOARD, address))
                .withHoverEvent(new HoverEvent(HoverEvent.Action.SHOW_TEXT, Component.translatable("tailcraft.lan.copy_hover"))));
        client.gui.getChat().addMessage(Component.translatable("tailcraft.lan.ready", copy));
    }

    private static void showFailure(Minecraft client, String reason) {
        LOG.warn("Tailcraft sharing failed: {}", reason);
        client.execute(() -> SystemToast.add(client.getToasts(), SystemToast.SystemToastId.PERIODIC_NOTIFICATION,
                Component.translatable("tailcraft.lan.failed"), Component.literal(String.valueOf(reason))));
    }

    private static String rootMessage(Throwable error) {
        Throwable cause = error;
        while (cause.getCause() != null) cause = cause.getCause();
        return cause.getMessage() == null ? cause.getClass().getSimpleName() : cause.getMessage();
    }

    private record Session(HelperProcess process, IntegratedServer server) {}
}
